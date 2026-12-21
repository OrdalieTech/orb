package daemon

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/internal/document"
	"github.com/OrdalieTech/orb/mitosis"
	"github.com/OrdalieTech/orb/platforms/native"
)

// host.spend answers what the week's conversations here cost by provider, read once and kept.
func TestHostSpendSaysTheWeeksCostByProvider(t *testing.T) {
	root := t.TempDir()
	agentDir := filepath.Join(root, "agent")
	t.Setenv(config.EnvAgentDir, agentDir)
	t.Setenv("ORB_STATE_HOME", filepath.Join(root, "state"))
	t.Setenv("ORB_MITOSIS_HOME", filepath.Join(root, "mitosis"))
	t.Setenv("ORB_OFFLINE", "1")
	cwd, _ := json.Marshal(root)
	at := time.Now().Add(-time.Hour)
	jsonl := filepath.Join(root, "s.jsonl")
	if err := os.WriteFile(jsonl, []byte(fmt.Sprintf(`{"type":"session","version":3,"id":"11111111-2222-4333-8444-555555555555","timestamp":%q,"cwd":%s}
{"type":"message","id":"a1b2c3d4","parentId":null,"timestamp":%q,"message":{"role":"assistant","content":[{"type":"text","text":"ok"}],"api":"google-generative-ai","provider":"google","model":"gemini-4-neon","usage":{"input":1,"output":1,"cacheRead":0,"cacheWrite":0,"totalTokens":2,"cost":{"input":0,"output":0,"cacheRead":0,"cacheWrite":0,"total":3.5}},"stopReason":"stop","timestamp":%d}}
`, at.UTC().Format(time.RFC3339Nano), cwd, at.UTC().Format(time.RFC3339Nano), at.UnixMilli())), 0600); err != nil {
		t.Fatal(err)
	}
	state, err := native.Open(t.Context(), agentDir, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = state.Close() }()
	b, err := mitosis.Open(&document.Memory{}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	if _, err := state.Sessions().OpenPath(t.Context(), jsonl); err != nil {
		t.Fatal("import:", err)
	}
	s := New(t.Context(), state, "personal", "dev", b, nil, "")
	p := mitosis.Principal{PeerID: "orb:ed25519:x", Subject: mitosis.Subject{Kind: "controller"}}
	read := func() (out struct {
		Since, At int64
		Providers map[string]float64
	}) {
		t.Helper()
		raw, err := s.host(t.Context(), p, "host.spend", mitosis.JSON(struct{}{}))
		if err == nil {
			err = json.Unmarshal(raw, &out)
		}
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	first := read()
	if first.Providers["google"] != 3.5 || len(first.Providers) != 1 || first.At-first.Since != (7*24*time.Hour).Milliseconds() {
		t.Fatalf("host.spend: %+v", first)
	}
	if again := read(); again.At != first.At {
		t.Fatalf("read again within ten minutes: %+v, then %+v", first, again)
	}
}
