package buzz

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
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
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	digest := hex.EncodeToString(hash.Sum(nil))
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
	tags = append(tags, []string{"imeta", "url " + blob.URL, "m " + blob.MIME, "x " + digest, "size " + strconv.FormatInt(size, 10), "name " + name})
	_, err = a.publish(ctx, 9, tags, name+"\n"+blob.URL)
	return err
}
