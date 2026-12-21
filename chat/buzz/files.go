package buzz

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/OrdalieTech/orb/chat"
)

var _ chat.FileSender = (*Adapter)(nil)

const maxFileBytes = 100 << 20

// SendFile uses Blossom and a signed message directly, without a CLI or exposing
// the agent's key to its tools. A temporary file bounds memory for large media.
func (a *Adapter) SendFile(ctx context.Context, key chat.ConversationKey, name string, size int64, content io.Reader) error {
	name = filepath.Base(name)
	if key.ChatID == "" || name == "." || strings.ContainsAny(name, "\r\n") || size < 0 || size > maxFileBytes {
		return fmt.Errorf("buzz: a channel, file name and size between 0 and %d bytes are required", maxFileBytes)
	}
	file, err := os.CreateTemp("", "orb-buzz-upload-*")
	if err != nil {
		return err
	}
	defer func() { _ = file.Close(); _ = os.Remove(file.Name()) }()
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(file, hash), io.LimitReader(content, size+1))
	if err != nil {
		return err
	}
	if n != size {
		return fmt.Errorf("buzz: file has %d bytes, expected %d", n, size)
	}
	var prefix [512]byte
	read, _ := file.ReadAt(prefix[:], 0)
	mime := http.DetectContentType(prefix[:read])
	if strings.HasPrefix(mime, "text/") {
		mime = "application/octet-stream"
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	// The relay refuses images that carry metadata ("media contains metadata or a non-canonical
	// metadata channel"): screenshots and exports do, so they go up without it, pixels unchanged.
	if mime == "image/png" || mime == "image/jpeg" {
		raw, err := os.ReadFile(file.Name())
		if err != nil {
			return err
		}
		if clean, ok := withoutMetadata(raw); ok && len(clean) < len(raw) {
			if err = file.Truncate(0); err == nil {
				_, err = file.WriteAt(clean, 0)
			}
			if err != nil {
				return err
			}
			sum := sha256.Sum256(clean)
			size, digest = int64(len(clean)), hex.EncodeToString(sum[:])
		}
	}
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	auth := a.key.event(24242, [][]string{{"t", "upload"}, {"x", digest}, {"expiration", strconv.FormatInt(time.Now().Unix()+600, 10)}, {"server", a.host}}, "Upload file")
	header, _ := json.Marshal(auth)
	request, err := http.NewRequestWithContext(ctx, http.MethodPut, a.base+"/upload", file)
	if err != nil {
		return err
	}
	request.ContentLength = size
	request.Header.Set("Authorization", "Nostr "+base64.RawURLEncoding.EncodeToString(header))
	request.Header.Set("Content-Type", mime)
	request.Header.Set("X-SHA-256", digest)
	response, err := a.do(request)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	var blob struct {
		URL    string `json:"url"`
		SHA256 string `json:"sha256"`
		Size   int64  `json:"size"`
		MIME   string `json:"type"`
	}
	if err = json.NewDecoder(io.LimitReader(response.Body, 16<<10)).Decode(&blob); err != nil {
		return fmt.Errorf("buzz: upload descriptor: %w", err)
	}
	if blob.SHA256 != digest || blob.Size != size || !strings.HasPrefix(blob.URL, a.media+digest) {
		return fmt.Errorf("buzz: upload descriptor does not match the file or relay")
	}
	if blob.MIME == "" {
		blob.MIME = mime
	}
	tags := [][]string{{"h", key.ChatID}}
	if key.ThreadID != "" {
		tags = append(tags, []string{"e", key.ThreadID, "", "reply"})
	}
	tags = append(tags, []string{"imeta", "url " + blob.URL, "m " + blob.MIME, "x " + digest, "size " + strconv.FormatInt(size, 10), "filename " + name})
	_, err = a.publish(ctx, 9, tags, name+"\n"+blob.URL)
	return err
}

// withoutMetadata is a PNG or JPEG with only what draws it: a PNG keeps IHDR, PLTE, tRNS, IDAT
// and IEND, a JPEG drops its APP1 to APP15 segments (EXIF, XMP, ICC) and comments, keeping the
// JFIF header the relay takes. Nothing is decoded, so the pixels are the same bytes. False when
// the data is not a well-formed image of either kind.
func withoutMetadata(b []byte) ([]byte, bool) {
	if bytes.HasPrefix(b, pngSignature) {
		out := append([]byte{}, pngSignature...)
		for p := len(pngSignature); p+12 <= len(b); {
			n := int(binary.BigEndian.Uint32(b[p:]))
			if n > len(b)-p-12 {
				return nil, false
			}
			kind := string(b[p+4 : p+8])
			switch kind {
			case "IHDR", "PLTE", "tRNS", "IDAT", "IEND":
				out = append(out, b[p:p+12+n]...)
			}
			p += 12 + n
			if kind == "IEND" {
				return out, true
			}
		}
		return nil, false
	}
	if len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		return nil, false
	}
	out := []byte{0xFF, 0xD8}
	for p := 2; p+2 <= len(b); {
		if b[p] != 0xFF {
			return nil, false
		}
		marker := b[p+1]
		switch {
		case marker == 0xFF: // fill byte
			p++
			continue
		case marker == 0x01 || marker >= 0xD0 && marker <= 0xD7: // standalone
			out = append(out, b[p:p+2]...)
			p += 2
			continue
		case marker == 0xD9:
			return append(out, 0xFF, 0xD9), true
		}
		if p+4 > len(b) {
			return nil, false
		}
		n := int(binary.BigEndian.Uint16(b[p+2:]))
		if n < 2 || p+2+n > len(b) {
			return nil, false
		}
		segment := b[p : p+2+n]
		if marker == 0xDA { // start of scan: the entropy-coded data follows to the end as it is
			return append(append(out, segment...), b[p+2+n:]...), true
		}
		if (marker < 0xE1 || marker > 0xEF) && marker != 0xFE {
			out = append(out, segment...)
		}
		p += 2 + n
	}
	return nil, false
}

var pngSignature = []byte("\x89PNG\r\n\x1a\n")
