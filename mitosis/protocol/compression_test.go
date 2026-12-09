package protocol

import (
	"bytes"
	"compress/flate"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
)

func TestWriteCompressedRatioAndRoundTrip(t *testing.T) {
	type sessionItem struct {
		ID      string `json:"id"`
		Title   string `json:"title"`
		CWD     string `json:"cwd"`
		State   string `json:"state"`
		Updated string `json:"updated_at"`
		Model   string `json:"model"`
	}
	items := make([]sessionItem, 32)
	for i := range items {
		items[i] = sessionItem{
			ID:      fmt.Sprintf("sess_%04d_abcdef123456", i),
			Title:   fmt.Sprintf("Investigate high-RTT transport compression issue #%d", i),
			CWD:     "/home/ordalie/orb-main/mitosis/protocol",
			State:   "idle",
			Updated: "2026-04-01T12:00:00Z",
			Model:   "claude-sonnet-4-5",
		}
	}
	payload, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      NewID(),
		"result":  map[string]any{"sessions": items},
	})
	if err != nil {
		t.Fatal(err)
	}

	var wire bytes.Buffer
	if err := WriteCompressed(&wire, payload); err != nil {
		t.Fatal(err)
	}
	rawWireLen := 4 + len(payload)
	compWireLen := wire.Len()
	reduction := 100.0 * float64(rawWireLen-compWireLen) / float64(rawWireLen)
	t.Logf("host.sessions payload: raw=%d bytes, compressed=%d bytes (%.1f%% reduction)", rawWireLen, compWireLen, reduction)
	if reduction < 60.0 {
		t.Fatalf("expected >=60%% wire byte reduction, got %.1f%% (raw=%d, comp=%d)", reduction, rawWireLen, compWireLen)
	}
	// Top bit must be set on the wire header.
	hdr := binary.BigEndian.Uint32(wire.Bytes()[:4])
	if hdr&compressedFlag == 0 {
		t.Fatalf("expected compressed flag set in header, got 0x%08x", hdr)
	}

	got, err := Read(&wire)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("round-trip mismatch: got %d bytes, want %d bytes", len(got), len(payload))
	}
}

func TestWriteCompressedSkipsSmallPayload(t *testing.T) {
	payload := []byte(`{"jsonrpc":"2.0","id":"1","method":"mitosis.ping","params":{}}`)
	var wire bytes.Buffer
	if err := WriteCompressed(&wire, payload); err != nil {
		t.Fatal(err)
	}
	hdr := binary.BigEndian.Uint32(wire.Bytes()[:4])
	if hdr&compressedFlag != 0 {
		t.Fatalf("expected small payload to remain uncompressed, got header 0x%08x", hdr)
	}
	got, err := Read(&wire)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("mismatch: got %q, want %q", got, payload)
	}
}

func TestReadRejectsZipBomb(t *testing.T) {
	// Construct a highly compressible JSON object that inflates to > MaxFrame (1 MiB).
	bomb := []byte(`{"data":"` + strings.Repeat("A", MaxFrame+1024) + `"}`)
	var comp bytes.Buffer
	fw, err := flate.NewWriter(&comp, flate.BestCompression)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(bomb); err != nil {
		t.Fatal(err)
	}
	if err := fw.Close(); err != nil {
		t.Fatal(err)
	}
	if comp.Len() >= MaxFrame {
		t.Fatalf("test setup error: compressed bomb should be small, got %d", comp.Len())
	}

	var wire bytes.Buffer
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(comp.Len())|compressedFlag)
	wire.Write(hdr[:])
	wire.Write(comp.Bytes())

	if _, err := Read(&wire); err == nil {
		t.Fatal("expected Read to reject zip-bomb exceeding MaxFrame")
	}
}

func TestConnCompressedInteropsWithUncompressed(t *testing.T) {
	c1, c2 := net.Pipe()
	defer func() {
		_ = c1.Close()
		_ = c2.Close()
	}()

	large := strings.Repeat("orb-mitosis-payload-", 100)
	srv := NewConn(c2, func(_ context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
		if method == "echo" {
			return params, nil
		}
		return nil, io.EOF
	})
	defer func() { _ = srv.Close() }()
	// srv stays uncompressed (v1 style), cli uses compression (v2 style).
	cli := NewConn(c1, nil)
	cli.SetCompressed(true)
	defer func() { _ = cli.Close() }()

	var out map[string]string
	if err := cli.Call(t.Context(), "echo", map[string]string{"text": large}, &out); err != nil {
		t.Fatal(err)
	}
	if out["text"] != large {
		t.Fatalf("echo mismatch: got len=%d, want len=%d", len(out["text"]), len(large))
	}
}
