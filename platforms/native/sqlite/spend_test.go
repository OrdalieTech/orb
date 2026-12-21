package sqlite

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Spend sums what the assistant's messages of the last days cost, by provider: older messages,
// user messages, free ones and, for a peer, conversations kept on this machine are left out.
func TestSpendSumsRecentAssistantCostByProvider(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "state", "orb.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	r := db.Sessions("personal")
	now := time.Now()
	journal := func(id string, messages ...string) string {
		lines := []string{fmt.Sprintf(`{"type":"session","version":3,"id":%q,"timestamp":%q,"cwd":"/project"}`, id, now.Add(-30*24*time.Hour).UTC().Format(time.RFC3339Nano))}
		parent := "null"
		for i, m := range messages {
			at := now.Add(-time.Duration(len(messages)-i) * time.Hour)
			lines = append(lines, fmt.Sprintf(`{"type":"message","id":"%s-%d","parentId":%s,"timestamp":%q,"message":%s}`, id, i, parent, at.UTC().Format(time.RFC3339Nano), m))
			parent = fmt.Sprintf("%q", fmt.Sprintf("%s-%d", id, i))
		}
		return strings.Join(lines, "\n") + "\n"
	}
	assistant := func(provider string, cost float64, at time.Time) string {
		return fmt.Sprintf(`{"role":"assistant","content":[{"type":"text","text":"ok"}],"api":"x","provider":%q,"model":"m","usage":{"input":1,"output":1,"cacheRead":0,"cacheWrite":0,"totalTokens":2,"cost":{"input":0,"output":0,"cacheRead":0,"cacheWrite":0,"total":%v}},"stopReason":"stop","timestamp":%d}`, provider, cost, at.UnixMilli())
	}
	user := `{"role":"user","content":"hi","timestamp":1}`
	for _, j := range []string{
		journal("a", user, assistant("google", 1.25, now.Add(-2*time.Hour)), user, assistant("google", 0.5, now.Add(-time.Hour)), assistant("anthropic", 2, now.Add(-time.Hour))),
		journal("b", user, assistant("google", 9, now.Add(-10*24*time.Hour)), assistant("openai-codex", 0, now.Add(-time.Hour))),
		journal("private", user, assistant("google", 4, now.Add(-time.Hour))),
	} {
		if _, err := r.Import(ctx, []byte(j)); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.SetSessionLocalOnly(ctx, "private", true); err != nil {
		t.Fatal(err)
	}
	near := func(got map[string]float64, provider string, want float64) {
		t.Helper()
		if math.Abs(got[provider]-want) > 1e-9 {
			t.Fatalf("%s: %v, want %v (all %v)", provider, got[provider], want, got)
		}
	}
	week := now.Add(-7 * 24 * time.Hour)
	own, err := r.Spend(ctx, week, false)
	if err != nil {
		t.Fatal(err)
	}
	near(own, "google", 5.75)
	near(own, "anthropic", 2)
	if _, free := own["openai-codex"]; free || len(own) != 2 {
		t.Fatalf("spend: %v", own)
	}
	peer, err := r.Spend(ctx, week, true)
	if err != nil {
		t.Fatal(err)
	}
	near(peer, "google", 1.75)
}
