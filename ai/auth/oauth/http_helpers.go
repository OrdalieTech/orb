package oauth

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const formContentType = "application/x-www-form-urlencoded"

func defaultClient(client *http.Client) *http.Client {
	if client != nil {
		return client
	}
	return defaultHTTPClient
}

func defaultNow(now func() time.Time) func() time.Time {
	if now != nil {
		return now
	}
	return time.Now
}

func defaultRandom(random io.Reader) io.Reader {
	if random != nil {
		return random
	}
	return rand.Reader
}

// send makes one request with header and reads the whole response body.
func send(ctx context.Context, client *http.Client, method, endpoint string, body []byte, header http.Header) (*http.Response, []byte, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return nil, nil, err
	}
	request.Header = header
	response, err := client.Do(request)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = response.Body.Close() }()
	contents, err := io.ReadAll(response.Body)
	return response, contents, err
}

// acceptJSON is the header of a request that sends contentType and wants JSON.
func acceptJSON(contentType string) http.Header {
	return http.Header{"Accept": {"application/json"}, "Content-Type": {contentType}}
}

func orderedForm(pairs ...string) []byte {
	items := make([]string, 0, len(pairs)/2)
	for index := 0; index < len(pairs); index += 2 {
		items = append(items, url.QueryEscape(pairs[index])+"="+url.QueryEscape(pairs[index+1]))
	}
	return []byte(strings.Join(items, "&"))
}

func appendOrderedQuery(endpoint string, pairs ...string) string {
	separator := "?"
	if strings.Contains(endpoint, "?") {
		separator = "&"
	}
	return endpoint + separator + string(orderedForm(pairs...))
}

func parseJSONNumberOrString(raw json.RawMessage) (float64, bool) {
	var number float64
	if json.Unmarshal(raw, &number) == nil && !mathInvalid(number) {
		return number, true
	}
	var text string
	if json.Unmarshal(raw, &text) != nil {
		return 0, false
	}
	number, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	return number, err == nil && !mathInvalid(number)
}

func mathInvalid(value float64) bool {
	return math.IsNaN(value) || math.IsInf(value, 0)
}

func cancelledLoginError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return errors.New(deviceCodeCancelMessage)
	}
	return err
}

func responseBodySuffix(body []byte) string {
	if len(body) == 0 {
		return ""
	}
	return ": " + string(body)
}

func responseBodyOrStatus(body []byte, status int) string {
	if len(body) > 0 {
		return string(body)
	}
	return http.StatusText(status)
}

func normalizeJSONForError(body []byte) string {
	var value any
	if json.Unmarshal(body, &value) != nil {
		return string(body)
	}
	normalized, err := json.Marshal(value)
	if err != nil {
		return string(body)
	}
	return string(normalized)
}
