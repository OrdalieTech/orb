package mitosis

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/OrdalieTech/orb/internal/document"
	"github.com/OrdalieTech/orb/mitosis/protocol"
)

type countingConn struct {
	net.Conn
	written atomic.Int64
	read    atomic.Int64
}

func (c *countingConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	c.written.Add(int64(n))
	return n, err
}

func (c *countingConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.read.Add(int64(n))
	return n, err
}

func TestALPNVersion2CompressionAndV1Interop(t *testing.T) {
	srv, err := Open(&document.Memory{}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srv.Close() }()
	cli, err := Open(&document.Memory{}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cli.Close() }()

	if err := srv.SavePeer(cli.PeerID(), "tc-cli"); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.Admin(t.Context(), "grant", JSON(FullGrant(cli.PeerID()))); err != nil {
		t.Fatal(err)
	}

	// Build a realistic host.read payload (~16 KiB JSON).
	type msg struct {
		Role    string `json:"role"`
		Content string `json:"content"`
		At      string `json:"at"`
	}
	msgs := make([]msg, 40)
	for i := range msgs {
		msgs[i] = msg{
			Role:    "assistant",
			Content: fmt.Sprintf("Turn %d: inspected mitosis/transport.go and verified ALPN orb-mitosis/2 flate frame compression.", i),
			At:      "2026-04-01T12:00:00Z",
		}
	}
	rawResp := JSON(map[string]any{"session_id": "sess-1", "messages": msgs})
	srv.SetHost(func(_ context.Context, _ Principal, method string, _ json.RawMessage) (json.RawMessage, error) {
		if method == "host.read" {
			return rawResp, nil
		}
		return nil, Fail("not_found")
	})

	// 1. Both peers support orb-mitosis/2 -> negotiated compressed connection.
	p1, p2 := net.Pipe()
	c1 := &countingConn{Conn: p1}
	c2 := &countingConn{Conn: p2}
	srvDone := make(chan *protocol.Conn, 1)
	go func() {
		sc, _, err := srv.Connect(t.Context(), c2, "", true)
		if err != nil {
			t.Errorf("srv.Connect: %v", err)
			srvDone <- nil
			return
		}
		srvDone <- sc
	}()
	cc, _, err := cli.Connect(t.Context(), c1, srv.PeerID(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cc.Close() }()
	sc := <-srvDone
	if sc == nil {
		t.Fatal("server connect failed")
	}
	defer func() { _ = sc.Close() }()

	if !cc.Compressed() || !sc.Compressed() {
		t.Fatalf("expected orb-mitosis/2 compression enabled on both sides (cli=%v, srv=%v)", cc.Compressed(), sc.Compressed())
	}

	beforeBytes := c1.read.Load()
	var got json.RawMessage
	if err := cc.Call(t.Context(), "host.read", map[string]string{"session_id": "sess-1"}, &got); err != nil {
		t.Fatal(err)
	}
	wireBytes := c1.read.Load() - beforeBytes
	reduction := 100.0 * float64(len(rawResp)-int(wireBytes)) / float64(len(rawResp))
	t.Logf("TLS+orb-mitosis/2 host.read: raw_json=%d bytes, tls_wire=%d bytes (%.1f%% reduction)", len(rawResp), wireBytes, reduction)
	if reduction < 60.0 {
		t.Fatalf("expected >=60%% wire reduction over TLS, got %.1f%% (raw=%d, wire=%d)", reduction, len(rawResp), wireBytes)
	}
	if !strings.Contains(string(got), "orb-mitosis/2") {
		t.Fatalf("unexpected host.read response: %s", string(got))
	}

	// 2. Interop with an orb-mitosis/1-only peer (no orb-mitosis/2 in NextProtos).
	v1p1, v1p2 := net.Pipe()
	v1SrvDone := make(chan *protocol.Conn, 1)
	go func() {
		sc1, _, err := srv.Connect(t.Context(), v1p2, "", true)
		if err != nil {
			t.Errorf("srv.Connect v1: %v", err)
			v1SrvDone <- nil
			return
		}
		v1SrvDone <- sc1
	}()
	v1Cfg, err := cli.TLSConfig(srv.PeerID(), false)
	if err != nil {
		t.Fatal(err)
	}
	v1Cfg.NextProtos = []string{protocol.Version} // force v1-only peer
	v1Cli, _, err := connectPeer(t.Context(), v1p1, v1Cfg, false, cli.Hello(), cli.Handle)
	if err != nil {
		t.Fatalf("v1 interop connect failed: %v", err)
	}
	defer func() { _ = v1Cli.Close() }()
	sc1 := <-v1SrvDone
	if sc1 == nil {
		t.Fatal("server v1 connect failed")
	}
	defer func() { _ = sc1.Close() }()
	if v1Cli.Compressed() || sc1.Compressed() {
		t.Fatalf("expected compression disabled for orb-mitosis/1 peer (cli=%v, srv=%v)", v1Cli.Compressed(), sc1.Compressed())
	}
	var gotV1 json.RawMessage
	if err := v1Cli.Call(t.Context(), "host.read", map[string]string{"session_id": "sess-1"}, &gotV1); err != nil {
		t.Fatalf("v1 interop call failed: %v", err)
	}
	if !strings.Contains(string(gotV1), "orb-mitosis/2") {
		t.Fatalf("unexpected v1 host.read response")
	}
}

type mockRuntimeEndpoint struct {
	session atomic.Value // string
	calls   atomic.Int64
}

func (m *mockRuntimeEndpoint) Invoke(_ context.Context, method string, _ json.RawMessage) (json.RawMessage, error) {
	if method == "instances.describe" {
		m.calls.Add(1)
		sess, _ := m.session.Load().(string)
		return JSON(map[string]any{
			"target": map[string]string{
				"session_id":       sess,
				"session_revision": "1",
			},
			"methods": []string{"turn.start"},
		}), nil
	}
	return nil, Fail("not_found")
}

func (m *mockRuntimeEndpoint) Close() error { return nil }

func TestHolderCacheHitAndMoveFallback(t *testing.T) {
	b, err := Open(&document.Memory{}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()

	const numRuntimes = 5
	eps := make([]*mockRuntimeEndpoint, numRuntimes)
	b.mu.Lock()
	for i := range numRuntimes {
		ep := &mockRuntimeEndpoint{}
		ep.session.Store(fmt.Sprintf("sess-%d", i))
		eps[i] = ep
		b.active[fmt.Sprintf("inst-%d", i)] = registration{
			generation: "gen-1",
			endpoint:   ep,
		}
	}
	b.mu.Unlock()

	totalCalls := func() int64 {
		var n int64
		for _, ep := range eps {
			n += ep.calls.Load()
		}
		return n
	}

	// First lookup populates the cache (scans runtimes until inst-4).
	h, err := b.holder(t.Context(), "sess-4", nil)
	if err != nil || h.id != "inst-4" {
		t.Fatalf("first holder lookup: got (%q, %v), want inst-4", h.id, err)
	}

	// Second lookup must hit the O(1) cache: exactly 1 IPC call!
	before := totalCalls()
	h, err = b.holder(t.Context(), "sess-4", nil)
	if err != nil || h.id != "inst-4" {
		t.Fatalf("cached holder lookup: got (%q, %v), want inst-4", h.id, err)
	}
	if delta := totalCalls() - before; delta != 1 {
		t.Fatalf("expected 1 IPC call on cache hit, got %d", delta)
	}

	// Move sess-4 from inst-4 to inst-1: holder must detect stale cache and fall back to scan.
	eps[4].session.Store("sess-other")
	eps[1].session.Store("sess-4")
	h, err = b.holder(t.Context(), "sess-4", nil)
	if err != nil || h.id != "inst-1" {
		t.Fatalf("moved holder lookup: got (%q, %v), want inst-1", h.id, err)
	}

	// Subsequent lookup after move hits the updated cache in 1 IPC call.
	before = totalCalls()
	h, err = b.holder(t.Context(), "sess-4", nil)
	if err != nil || h.id != "inst-1" {
		t.Fatalf("re-cached holder lookup: got (%q, %v), want inst-1", h.id, err)
	}
	if delta := totalCalls() - before; delta != 1 {
		t.Fatalf("expected 1 IPC call after cache update, got %d", delta)
	}
}
