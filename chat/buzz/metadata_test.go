package buzz

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/OrdalieTech/orb/chat"
)

func picture() image.Image {
	m := image.NewNRGBA(image.Rect(0, 0, 8, 6))
	for x := range 8 {
		for y := range 6 {
			m.Set(x, y, color.NRGBA{uint8(x * 30), uint8(y * 40), 90, 255})
		}
	}
	return m
}

func pngChunk(kind string, data []byte) []byte {
	out := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
	out = append(append(out, kind...), data...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(append([]byte(kind), data...)))
}

// Images go up to Buzz without metadata (the relay refuses it), drawing exactly the same.
func TestImagesLoseTheirMetadataNotTheirPixels(t *testing.T) {
	var p bytes.Buffer
	if err := png.Encode(&p, picture()); err != nil {
		t.Fatal(err)
	}
	// After IHDR (8 + 25 bytes), as screenshot tools write them: text, density, a colour profile.
	raw := p.Bytes()
	tagged := append(append(append(append([]byte{}, raw[:33]...), pngChunk("tEXt", []byte("Software\x00Chromium"))...), pngChunk("pHYs", make([]byte, 9))...), raw[33:]...)
	clean, ok := withoutMetadata(tagged)
	if !ok || bytes.Contains(clean, []byte("tEXt")) || bytes.Contains(clean, []byte("pHYs")) || !bytes.Equal(clean, raw) {
		t.Fatalf("png kept its metadata or lost its picture: ok=%v %d bytes from %d", ok, len(clean), len(tagged))
	}

	var j bytes.Buffer
	if err := jpeg.Encode(&j, picture(), &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	jfif := []byte{0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0, 1, 1, 0, 0, 1, 0, 1, 0, 0}
	exif := append([]byte{0xFF, 0xE1, 0x00, 0x0A}, "Exif\x00\x00ab"...)
	comment := append([]byte{0xFF, 0xFE, 0x00, 0x06}, "Lavc"...)
	body := j.Bytes()[2:]
	tagged = append(append(append(append([]byte{0xFF, 0xD8}, jfif...), exif...), comment...), body...)
	clean, ok = withoutMetadata(tagged)
	if !ok || bytes.Contains(clean, []byte("Exif")) || bytes.Contains(clean, []byte("Lavc")) || !bytes.Contains(clean, []byte("JFIF")) {
		t.Fatalf("jpeg: ok=%v, exif or comment kept, or JFIF lost", ok)
	}
	before, _ := jpeg.Decode(bytes.NewReader(tagged))
	after, err := jpeg.Decode(bytes.NewReader(clean))
	if err != nil {
		t.Fatal(err)
	}
	for x := range 8 {
		for y := range 6 {
			if before.At(x, y) != after.At(x, y) {
				t.Fatalf("pixel %d,%d changed", x, y)
			}
		}
	}

	// Anything else is left alone.
	if _, ok := withoutMetadata([]byte("name,total\n")); ok {
		t.Fatal("a CSV passed as an image")
	}
	if _, ok := withoutMetadata(tagged[:40]); ok {
		t.Fatal("a cut JPEG passed")
	}
}

// A screenshot sent with send_file reaches the relay clean, its hash and size those of what is sent.
func TestSendFileUploadsAScreenshotWithoutItsMetadata(t *testing.T) {
	var p bytes.Buffer
	_ = png.Encode(&p, picture())
	raw := p.Bytes()
	shot := append(append(append([]byte{}, raw[:33]...), pngChunk("tEXt", []byte("Software\x00Chromium"))...), raw[33:]...)
	r := newRelay(t)
	var server *httptest.Server
	var got []byte
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/upload" {
			r.ServeHTTP(w, request)
			return
		}
		got, _ = io.ReadAll(request.Body)
		sum := sha256.Sum256(got)
		hash := hex.EncodeToString(sum[:])
		if request.Header.Get("X-SHA-256") != hash || request.ContentLength != int64(len(got)) {
			http.Error(w, "hash or length", http.StatusBadRequest)
			return
		}
		if bytes.Contains(got, []byte("tEXt")) {
			http.Error(w, "media contains metadata or a non-canonical metadata channel", http.StatusUnprocessableEntity)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"url": server.URL + "/media/" + hash, "sha256": hash, "size": len(got), "type": "image/png"})
	}))
	defer server.Close()
	a, err := New(Options{Key: strings.Repeat("0", 63) + "3", Relay: server.URL, AuthTag: authTag})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SendFile(context.Background(), chat.ConversationKey{ChatID: channel}, "1-haut-desktop.png", int64(len(shot)), bytes.NewReader(shot)); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, raw) {
		t.Fatalf("uploaded %d bytes, want the %d of the picture alone", len(got), len(raw))
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.published) != 1 || !slices.ContainsFunc(r.published[0].Tags, func(tag []string) bool {
		return len(tag) > 1 && tag[0] == "imeta" && slices.Contains(tag, "size "+strconv.Itoa(len(raw))) && slices.Contains(tag, "filename 1-haut-desktop.png")
	}) {
		t.Fatalf("published %+v", r.published)
	}
	// The relay refuses a message whose imeta has any other field (buzz-relay handlers/imeta.rs).
	allowed := []string{"url", "m", "x", "size", "dim", "blurhash", "alt", "thumb", "fallback", "duration", "bitrate", "image", "filename"}
	for _, tag := range r.published[0].Tags {
		if len(tag) == 0 || tag[0] != "imeta" {
			continue
		}
		for _, field := range tag[1:] {
			if key, _, _ := strings.Cut(field, " "); !slices.Contains(allowed, key) {
				t.Fatalf("imeta field %q: the relay answers \"disallowed imeta key\"", key)
			}
		}
	}
}
