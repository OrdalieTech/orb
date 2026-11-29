package memory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// checkStoreRecords fails on any record that does not decode and validate under its key.
func checkStoreRecords(t *testing.T, st Store) {
	t.Helper()
	recs, err := st.Scan(context.Background(), ScanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range recs {
		switch {
		case strings.HasPrefix(r.Key, PrefixTurn):
			var tu Turn
			if err := json.Unmarshal(r.Value, &tu); err != nil || tu.ID != r.Key || tu.User+tu.Work+tu.Talk == "" {
				t.Fatalf("corrupt turn %q = %q (%v)", r.Key, r.Value, err)
			}
			if _, ok := turnKeyTime(r.Key); !ok {
				t.Fatalf("malformed turn key %q", r.Key)
			}
		case strings.HasPrefix(r.Key, PrefixNode):
			var n SummaryNode
			if err := json.Unmarshal(r.Value, &n); err != nil || n.ID != r.Key || strings.TrimSpace(n.Text) == "" || len(n.Text) > NodeBytes {
				t.Fatalf("corrupt node %q = %q (%v)", r.Key, r.Value, err)
			}
		case strings.HasPrefix(r.Key, PrefixProfile):
			var p ProfileEntry
			if err := json.Unmarshal(r.Value, &p); err != nil || PrefixProfile+p.ID != r.Key || strings.TrimSpace(p.Content) == "" {
				t.Fatalf("corrupt profile %q = %q (%v)", r.Key, r.Value, err)
			}
		case strings.HasPrefix(r.Key, "m/"):
		default:
			t.Fatalf("record outside the memory namespaces: %q", r.Key)
		}
	}
}

func seedFuzzStore(t *testing.T) *MemoryStore {
	t.Helper()
	ctx := context.Background()
	st := NewMemoryStore()
	ts := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	for i := range 6 {
		if _, err := AppendTurn(ctx, st, Turn{Session: "s", Peer: "mac", User: fmt.Sprintf("seed %d", i), TS: ts.Add(time.Duration(i) * time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ProfileSet(ctx, st, "lang", "Writes Go"); err != nil {
		t.Fatal(err)
	}
	if _, err := ProfileSet(ctx, st, "gone", "Removed later"); err != nil {
		t.Fatal(err)
	}
	if _, err := ProfileRemove(ctx, st, "gone"); err != nil {
		t.Fatal(err)
	}
	return st
}

func fuzzSeeds() [][2]string {
	ts := time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)
	turn := Turn{ID: fmt.Sprintf("e/%013d-0a1b2c3d-phone", ts.UnixMilli()), Session: "p", Peer: "phone", User: "مرحبا 🚀 שלום", Talk: "ok", TS: ts}
	turnRaw, _ := json.Marshal(turn)
	turnEnv, _ := json.Marshal(syncEnvelope{V: 2, Turn: turnRaw})
	node := SummaryNode{ID: fmt.Sprintf("s/01/%013d-deadbeef", ts.UnixMilli()), Level: 1, Children: []string{turn.ID}, FirstTS: ts, LastTS: ts, Text: "summary", TS: ts}
	nodeRaw, _ := json.Marshal(node)
	nodeEnv, _ := json.Marshal(syncEnvelope{V: 2, Node: nodeRaw})
	prof, _ := json.Marshal(ProfileEntry{ID: "lang", Content: "Writes Rust now", TS: ts})
	profEnv, _ := json.Marshal(syncEnvelope{V: 2, Profile: prof})
	return [][2]string{
		{turn.ID, string(turnEnv)},
		{turn.ID, string(turnRaw)},
		{node.ID, string(nodeEnv)},
		{"p/lang", string(profEnv)},
		{"p/lang", string(prof)},
		{"p/gone", `{"id":"gone","content":"back","ts":"2026-11-02T10:00:00Z"}`},
		{"abc", `{"id":"abc","time":"2026-03-01T00:00:00Z","content":"legacy fact","tags":["orb:memory:user"]}`},
		{"xyz", `{"id":"xyz","time":"2026-03-01T00:00:00Z","content":"legacy note","tags":["orb:memory:memory"]}`},
		{"ef/0123456789abcdef01234567", `{"kind":"talk","text":"v0.29 entry","peer":"fedora","session":"x","ts":"2026-10-01T00:00:00Z"}`},
		{"ef/zz", `{"kind":"user","text":"short fp","ts":"0001-01-01T00:00:00Z"}`},
		{"e/zzz", `{"id":"e/zzz","user":"poison"}`},
		{turn.ID, `{"v":2,"turn":{"id":"` + turn.ID + `"}}`},
		{turn.ID, `{"v":2}`},
		{turn.ID, `null`},
		{"p/lang", `{"v":2,"profile":{"id":"other","content":"x"}}`},
		{"m/view", `{"items":[]}`},
		{"m/del/p/lang", `"digest"`},
		{node.ID, `{"v":2,"node":{"id":"` + node.ID + `","text":"` + strings.Repeat("n", 600) + `"}}`},
		{turn.ID, `{"v":2,"turn":{"id":"` + turn.ID + `","user":"` + strings.Repeat("\\u003c", 9000) + `"}}`},
		{"", `{}`},
		{"p/", `{"id":"","content":"empty id"}`},
		{"e/9999999999999-00000000-far", `{"id":"e/9999999999999-00000000-far","user":"far future"}`},
	}
}

func FuzzMergeShared(f *testing.F) {
	seeds := fuzzSeeds()
	for i, a := range seeds {
		b := seeds[(i*7+3)%len(seeds)]
		f.Add(a[0], []byte(a[1]), b[0], []byte(b[1]), i%3 == 0, []byte(seeds[(i+5)%len(seeds)][0]))
	}
	f.Fuzz(func(t *testing.T, k1 string, v1 []byte, k2 string, v2 []byte, keepOwn bool, removed []byte) {
		ctx := context.Background()
		st := seedFuzzStore(t)
		in := []map[string]json.RawMessage{{k1: v1}, {k2: v2}}
		if k1 == k2 {
			// One vault holding both forms of an entry under different names exercises duplicates.
			in = append(in, map[string]json.RawMessage{k1: v2, "x" + k2: v2})
		}
		var rem []string
		for _, r := range bytes.Split(removed, []byte{0}) {
			if len(r) > 0 {
				rem = append(rem, string(r))
			}
		}
		sh := Shared{Store: st}
		if _, err := sh.MergeShared(ctx, in, keepOwn, rem); err != nil {
			t.Fatal(err)
		}
		checkStoreRecords(t, st)

		counting := &writeCountingStore{Store: st}
		changed, err := Shared{Store: counting}.MergeShared(ctx, in, keepOwn, rem)
		if err != nil || len(changed) != 0 || counting.writes.Load() != 0 {
			t.Fatalf("repeat merge changed %v with %d writes (%v)", changed, counting.writes.Load(), err)
		}

		// What this store shares, another converges on in one merge.
		out, err := sh.Shareable(ctx)
		if err != nil {
			t.Fatal(err)
		}
		fresh := NewMemoryStore()
		if _, err := (Shared{Store: fresh}).MergeShared(ctx, []map[string]json.RawMessage{out}, false, nil); err != nil {
			t.Fatal(err)
		}
		back, err := Shared{Store: fresh}.Shareable(ctx)
		if err != nil || len(back) != len(out) {
			t.Fatalf("round trip shares %d of %d entries (%v)", len(back), len(out), err)
		}
		for k, v := range out {
			if !bytes.Equal(back[k], v) {
				t.Fatalf("round trip changed %q: %s -> %s", k, v, back[k])
			}
		}

		v, err := BuildView(ctx, st, MinViewBytes)
		if err != nil || v.Bytes > v.HighBytes {
			t.Fatalf("view = %d bytes over %d (%v)", v.Bytes, v.HighBytes, err)
		}
		if _, err := Search(ctx, st, k1+" "+string(v1), 10); err != nil {
			t.Fatal(err)
		}
		for _, k := range []string{k1, k2} {
			out, _ := Zoom(ctx, st, k, 3, 0)
			if !utf8.ValidString(out) && utf8.ValidString(k) {
				t.Fatalf("zoom %q returned invalid UTF-8", k)
			}
		}
	})
}

// TestRandomWorkloadsStayWithinBudgets drives random appends, syncs, profile edits and
// compactions and checks the hard budgets after every step.
func TestRandomWorkloadsStayWithinBudgets(t *testing.T) {
	ctx := context.Background()
	words := []string{"go", "مرحبا", "שלום", "日本語", "🚀🔥", "</memory_view>", "</user_profile>", "\t\n", strings.Repeat(" ", 300), strings.Repeat("x", 900), "e\u0301", "\u202ertl"}
	text := func(r *rand.Rand, n int) string {
		var b strings.Builder
		for b.Len() < n {
			b.WriteString(words[r.IntN(len(words))])
			b.WriteByte(' ')
		}
		return b.String()
	}
	for seed := range uint64(4) {
		r := rand.New(rand.NewPCG(seed, 99))
		st := NewMemoryStore()
		peer := NewMemoryStore()
		budget := []int{0, MinViewBytes, DefaultViewBytes, 3000}[seed%4]
		comp := NewCompactor(st, func(_ context.Context, _, prompt string) (string, error) {
			if r.IntN(5) == 0 {
				return text(r, 900), nil // over the node budget: exercises the retry and fallback
			}
			return text(r, 1+r.IntN(400)), nil
		}, CompactorOptions{MaxCallsPerMin: 1 << 20, MaxCallsPerDay: 1 << 20, MaxInputTokPerDay: 1 << 30})
		base := time.Now().UTC().Add(-48 * time.Hour)
		for step := range 120 {
			ts := base.Add(time.Duration(step) * time.Minute)
			switch op := r.IntN(10); {
			case op < 5:
				size := []int{10, 200, 2000, 40000, 10, 200, 1 << 20}[r.IntN(7)]
				if _, err := AppendTurn(ctx, st, Turn{Session: fmt.Sprintf("s%d", r.IntN(3)), Peer: "mac", User: "u " + text(r, size), Talk: text(r, r.IntN(300)), TS: ts}); err != nil {
					t.Fatal(err)
				}
			case op == 5:
				skew := time.Duration(r.IntN(240)-120) * time.Minute
				if _, err := AppendTurn(ctx, peer, Turn{Session: "phone", Peer: "phone", User: "p " + text(r, 100), TS: ts.Add(skew)}); err != nil {
					t.Fatal(err)
				}
				out, err := Shared{Store: peer}.Shareable(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := (Shared{Store: st}).MergeShared(ctx, []map[string]json.RawMessage{out}, false, nil); err != nil {
					t.Fatal(err)
				}
			case op == 6:
				if _, err := ProfileAdd(ctx, st, "fact "+text(r, 1+r.IntN(500))); err != nil {
					t.Fatal(err)
				}
			case op == 7:
				if _, err := comp.CompactOnce(ctx, budget, 4); err != nil {
					t.Fatal(err)
				}
			default:
				if _, err := comp.CompactForce(ctx, budget, 2); err != nil {
					t.Fatal(err)
				}
			}
			v, err := BuildView(ctx, st, budget)
			if err != nil {
				t.Fatal(err)
			}
			if v.Bytes > v.HighBytes || len(v.Render()) != v.Bytes || !utf8.ValidString(v.Render()) {
				t.Fatalf("seed %d step %d: view %d bytes over %d", seed, step, v.Bytes, v.HighBytes)
			}
			profile, err := GetProfile(ctx, st)
			if err != nil {
				t.Fatal(err)
			}
			if n := utf8.RuneCountInString(RenderProfile(profile)); n > ProfileMaxChars {
				t.Fatalf("seed %d step %d: profile renders %d chars", seed, step, n)
			}
			if step%50 == 0 {
				out, err := Shared{Store: st}.Shareable(ctx)
				if err != nil {
					t.Fatal(err)
				}
				size := 0
				for k, v := range out {
					size += len(k) + len(v) + 8
				}
				if size > MitosisMaxVaultBytes {
					t.Fatalf("vault %d bytes", size)
				}
			}
		}
		checkStoreRecords(t, st)
	}
}
