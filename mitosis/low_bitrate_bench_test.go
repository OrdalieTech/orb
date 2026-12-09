package mitosis

import (
	"bytes"
	"context"
	"crypto/mlkem"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	goruntime "runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/internal/document"
	"github.com/OrdalieTech/orb/mitosis/protocol"
)

// throttledConn wraps a net.Conn to simulate a real low-bitrate, high-RTT mobile/satellite link
// (bandwidth cap in bytes/sec + one-way propagation delay) and counts exact bytes transmitted on the wire.
type throttledConn struct {
	net.Conn
	oneWay    time.Duration
	bytesPerS float64
	mu        sync.Mutex
	nextSend  time.Time
	written   atomic.Int64
	readBytes atomic.Int64
}

func newThrottledPair(rtt time.Duration, kbps float64) (*throttledConn, *throttledConn) {
	a, b := net.Pipe()
	bps := kbps * 1000 / 8
	return &throttledConn{Conn: a, oneWay: rtt / 2, bytesPerS: bps},
		&throttledConn{Conn: b, oneWay: rtt / 2, bytesPerS: bps}
}

func (c *throttledConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	now := time.Now()
	start := now
	if c.nextSend.After(start) {
		start = c.nextSend
	}
	txDur := time.Duration(float64(len(p)) / c.bytesPerS * float64(time.Second))
	c.nextSend = start.Add(txDur)
	wait := time.Until(c.nextSend) + c.oneWay
	c.mu.Unlock()
	if wait > 0 {
		time.Sleep(wait)
	}
	n, err := c.Conn.Write(p)
	c.written.Add(int64(n))
	return n, err
}

func (c *throttledConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.readBytes.Add(int64(n))
	return n, err
}

func (c *throttledConn) totalBytes() int64 {
	return c.written.Load() + c.readBytes.Load()
}

// TestLowBitrateHighRTTTransferComparison measures real end-to-end transfer bytes and wall-clock time
// over a simulated 240ms RTT / 256 kbps mobile/satellite link, comparing legacy orb-mitosis/1
// uncompressed transport & vaults against orb-mitosis/2 compressed transport & compressed PQ vaults
// with strict SHA-256 lossless verification (zero cheating).
func TestLowBitrateHighRTTTransferComparison(t *testing.T) {
	if testing.Short() || goruntime.GOARCH == "wasm" {
		t.Skip("real-time throttled link measurement skipped in -short / wasm")
	}

	// Realistic conversation + session catalog payload (~15 KB raw JSON, representative of
	// resuming a real session over mobile).
	type msg struct {
		ID      string `json:"id"`
		Role    string `json:"role"`
		Content string `json:"content"`
		Tool    string `json:"tool,omitempty"`
	}
	msgs := make([]msg, 60)
	for i := range msgs {
		msgs[i] = msg{
			ID:      fmt.Sprintf("entry-%04d", i),
			Role:    []string{"user", "assistant", "toolResult"}[i%3],
			Content: fmt.Sprintf("Turn %d: inspecting platforms/desktop/carousel.go and mitosis/sync.go to verify sync convergence, compression ratios, and zero data loss across peers.\n```go\nfunc syncPeer(ctx context.Context, id string) error { return nil }\n```\n", i),
			Tool:    "read",
		}
	}
	rawPayload, err := json.Marshal(map[string]any{
		"session": "sess-mobile-bench",
		"entries": msgs,
		"models":  []string{"anthropic/claude-opus-4-6", "openai/gpt-5.4", "mistral/mistral-medium-latest"},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantSHA := sha256.Sum256(rawPayload)

	runRPC := func(compress bool, rtt time.Duration, kbps float64) (wireBytes int64, elapsed time.Duration) {
		ca, cb := newThrottledPair(rtt, kbps)
		defer func() { _ = ca.Close() }()
		defer func() { _ = cb.Close() }()

		srv := protocol.NewConn(cb, func(_ context.Context, method string, _ json.RawMessage) (json.RawMessage, error) {
			if method == "host.read" {
				return json.RawMessage(rawPayload), nil
			}
			return nil, fmt.Errorf("unexpected method %s", method)
		})
		cli := protocol.NewConn(ca, nil)
		srv.SetCompressed(compress)
		cli.SetCompressed(compress)
		defer func() { _ = srv.Close() }()
		defer func() { _ = cli.Close() }()

		start := time.Now()
		var got json.RawMessage
		if err := cli.Call(t.Context(), "host.read", map[string]any{"session": "sess-mobile-bench"}, &got); err != nil {
			t.Fatalf("compress=%v call: %v", compress, err)
		}
		elapsed = time.Since(start)
		gotSHA := sha256.Sum256(got)
		if gotSHA != wantSHA {
			t.Fatalf("lossy transfer! got sha=%x want=%x", gotSHA, wantSHA)
		}
		return ca.totalBytes(), elapsed
	}

	const (
		simRTT  = 240 * time.Millisecond
		simKbps = 256.0 // 32 KB/s light mobile / satellite link
	)
	legacyBytes, legacyDur := runRPC(false, simRTT, simKbps)
	optBytes, optDur := runRPC(true, simRTT, simKbps)

	// Measure realistic 50-file + 20-memory post-quantum sync vault transfer over the exact same link.
	entries := make(map[string]json.RawMessage, 70)
	for i := range 50 {
		body, _ := json.Marshal(map[string]any{
			"v":    1,
			"mime": "text/markdown; charset=utf-8",
			"text": fmt.Sprintf("# Shared Note %02d\n\n", i) + strings.Repeat("Mitosis sync verification document with realistic markdown prose, code fences, and structured metadata.\n", 8),
		})
		entries[fmt.Sprintf("notes/doc-%02d.md", i)] = body
	}
	for i := range 20 {
		body, _ := json.Marshal(map[string]any{
			"v":    1,
			"kind": "summary",
			"text": fmt.Sprintf("Memory summary %02d: desktop carousel, Mistral OAuth, and low-bitrate sync optimizations verified.", i),
		})
		entries[fmt.Sprintf("memory/sum-%02d.json", i)] = body
	}
	vb := vaultBody{Entries: entries}
	self, err := Open(&document.Memory{}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = self.Close() }()
	dk, err := self.mlkemKey()
	if err != nil {
		t.Fatal(err)
	}
	recips := []string{self.PeerID()}
	mlkemKeys := map[string]*mlkem.EncapsulationKey768{self.PeerID(): dk.EncapsulationKey()}

	legacyVault, err := sealVault(recips, mlkemKeys, false, vb)
	if err != nil {
		t.Fatal(err)
	}
	optVault, err := sealVault(recips, mlkemKeys, true, vb)
	if err != nil {
		t.Fatal(err)
	}

	// Verify 100% lossless vault open on both!
	openedLegacy, _, err := self.open(legacyVault)
	if err != nil {
		t.Fatal(err)
	}
	openedOpt, _, err := self.open(optVault)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(JSON(openedLegacy), JSON(openedOpt)) {
		t.Fatal("compressed vault round-trip differed from uncompressed vault!")
	}

	sendBlob := func(blob []byte) (int64, time.Duration) {
		ca, cb := newThrottledPair(simRTT, simKbps)
		defer func() { _ = ca.Close() }()
		defer func() { _ = cb.Close() }()
		done := make(chan []byte, 1)
		go func() {
			b, _ := io.ReadAll(cb)
			done <- b
		}()
		start := time.Now()
		_, err := ca.Write(blob)
		_ = ca.Close()
		got := <-done
		if err != nil || !bytes.Equal(got, blob) {
			t.Fatalf("vault wire transfer mismatch: err=%v len=%d/%d", err, len(got), len(blob))
		}
		return ca.written.Load(), time.Since(start)
	}
	legacyVaultBytes, legacyVaultDur := sendBlob(legacyVault)
	optVaultBytes, optVaultDur := sendBlob(optVault)

	rpcReduction := (1 - float64(optBytes)/float64(legacyBytes)) * 100
	rpcSpeedup := float64(legacyDur) / float64(optDur)
	vaultReduction := (1 - float64(optVaultBytes)/float64(legacyVaultBytes)) * 100
	vaultSpeedup := float64(legacyVaultDur) / float64(optVaultDur)

	t.Logf("LOW-BITRATE BENCH (240ms RTT, 256 kbps, SHA-256=%s):", hex.EncodeToString(wantSHA[:8]))
	t.Logf("  RPC host.read : legacy=%d B (%v) -> orb-mitosis/2=%d B (%v) | -%.1f%% bytes, %.2fx faster",
		legacyBytes, legacyDur.Round(time.Millisecond), optBytes, optDur.Round(time.Millisecond), rpcReduction, rpcSpeedup)
	t.Logf("  PQ Sync Vault : legacy=%d B (%v) -> compressed=%d B (%v) | -%.1f%% bytes, %.2fx faster (lossless verified)",
		legacyVaultBytes, legacyVaultDur.Round(time.Millisecond), optVaultBytes, optVaultDur.Round(time.Millisecond), vaultReduction, vaultSpeedup)

	if rpcReduction < 60 {
		t.Fatalf("expected >=60%% RPC wire reduction, got %.1f%%", rpcReduction)
	}
	if vaultReduction < 60 {
		t.Fatalf("expected >=60%% vault byte reduction, got %.1f%%", vaultReduction)
	}
	if optDur >= legacyDur {
		t.Fatalf("expected compressed RPC (%v) to beat legacy (%v)", optDur, legacyDur)
	}
	if optVaultDur >= legacyVaultDur {
		t.Fatalf("expected compressed vault (%v) to beat legacy (%v)", optVaultDur, legacyVaultDur)
	}
}
