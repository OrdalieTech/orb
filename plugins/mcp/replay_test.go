package mcp

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

// Each POST that can be sent again carries its own Idempotency-Key, so Go's transport resends it
// when the kept-alive connection it went out on proves dead before any reply; other requests,
// and one whose body cannot be read again, go out as they are.
func TestPostsMayBeResentOnADeadConnection(t *testing.T) {
	var keys []string
	seen := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		keys = append(keys, request.Header.Get("Idempotency-Key"))
		return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
	})
	send := func(method string, body io.Reader) {
		request, _ := http.NewRequest(method, "http://127.0.0.1:1", body)
		if _, err := (replayable{base: seen}).RoundTrip(request); err != nil {
			t.Fatal(err)
		}
	}
	send(http.MethodPost, strings.NewReader("{}"))
	send(http.MethodPost, strings.NewReader("{}"))
	send(http.MethodGet, nil)
	send(http.MethodPost, io.NopCloser(strings.NewReader("{}")))
	if keys[0] == "" || keys[1] == "" || keys[0] == keys[1] || keys[2] != "" || keys[3] != "" {
		t.Fatalf("keys = %q, want two distinct keys on the rewindable POSTs and none after", keys)
	}
}
