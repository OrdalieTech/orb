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
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/chat"
)

func TestSendFileUploadsAndPublishesAsAgent(t *testing.T) {
	for _, root := range []string{"", strings.Repeat("1", 64)} {
		t.Run(fmt.Sprint(len(root)), func(t *testing.T) {
			body := "name,total\nDemo,12\n"
			digest := sha256.Sum256([]byte(body))
			hash := hex.EncodeToString(digest[:])
			r := newRelay(t)
			var server *httptest.Server
			server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
				if request.URL.Path != "/upload" {
					r.ServeHTTP(w, request)
					return
				}
				data, _ := io.ReadAll(request.Body)
				raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(request.Header.Get("Authorization"), "Nostr "))
				var auth event
				_ = json.Unmarshal(raw, &auth)
				expires, _ := strconv.ParseInt(auth.tag("expiration"), 10, 64)
				if err != nil || !valid(auth) || auth.PubKey != agentKey.public || auth.Kind != 24242 || auth.tag("t") != "upload" || auth.tag("x") != hash || auth.tag("server") != request.Host || expires <= time.Now().Unix() || request.Header.Get("x-auth-tag") != authTag || request.Method != http.MethodPut || string(data) != body || request.Header.Get("X-SHA-256") != hash {
					t.Errorf("invalid native upload: auth=%+v method=%s body=%q", auth, request.Method, data)
					http.Error(w, "bad upload", http.StatusUnauthorized)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"url": server.URL + "/media/" + hash, "sha256": hash, "size": len(body), "type": "application/octet-stream"})
			}))
			defer server.Close()
			a, err := New(Options{Key: strings.Repeat("0", 63) + "3", Relay: server.URL, AuthTag: authTag})
			if err != nil {
				t.Fatal(err)
			}
			var sender chat.FileSender = a
			if err := sender.SendFile(context.Background(), chat.ConversationKey{ChatID: channel, ThreadID: root}, "report.csv", int64(len(body)), strings.NewReader(body)); err != nil {
				t.Fatal(err)
			}
			r.mu.Lock()
			defer r.mu.Unlock()
			if len(r.published) != 1 {
				t.Fatalf("published %d messages", len(r.published))
			}
			e := r.published[0]
			if !valid(e) || e.PubKey != agentKey.public || e.Kind != 9 || e.tag("h") != channel || !strings.Contains(e.Content, "report.csv") || !slices.ContainsFunc(e.Tags, func(tag []string) bool {
				return len(tag) > 1 && tag[0] == "imeta" && slices.Contains(tag, "x "+hash) && slices.Contains(tag, "size "+strconv.Itoa(len(body)))
			}) {
				t.Fatalf("bad file event: %+v", e)
			}
			if got, parent := thread(e); got != root || parent != root {
				t.Fatalf("file thread=(%s,%s), want root %s", got, parent, root)
			}
		})
	}
}

func TestSendFileRejectsInvalidLengthAndDescriptor(t *testing.T) {
	for _, size := range []int64{-1, 101 << 20, 4} {
		r := newRelay(t)
		a := r.adapter(t, Options{})
		if err := a.SendFile(context.Background(), chat.ConversationKey{ChatID: channel}, "x.bin", size, strings.NewReader("abc")); err == nil {
			t.Fatalf("size %d accepted", size)
		}
		if len(r.published) != 0 {
			t.Fatal("an invalid upload published a message")
		}
	}
	r := newRelay(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/upload" {
			_ = json.NewEncoder(w).Encode(map[string]any{"url": "https://elsewhere.invalid/file", "sha256": strings.Repeat("0", 64), "size": 3})
			return
		}
		r.ServeHTTP(w, request)
	}))
	defer server.Close()
	a, err := New(Options{Key: strings.Repeat("0", 63) + "3", Relay: server.URL, AuthTag: authTag})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SendFile(context.Background(), chat.ConversationKey{ChatID: channel}, "x.bin", 3, strings.NewReader("abc")); err == nil || len(r.published) != 0 {
		t.Fatalf("bad descriptor accepted: %v", err)
	}
}
