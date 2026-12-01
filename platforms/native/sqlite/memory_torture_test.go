package sqlite

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/plugins/memory"
	agentmemory "github.com/OrdalieTech/orb/plugins/memory/agent"
)

const (
	tortureEnvDB    = "ORB_MEMORY_TORTURE_DB"
	tortureEnvRole  = "ORB_MEMORY_TORTURE_ROLE"
	tortureEnvTurns = "ORB_MEMORY_TORTURE_TURNS"
	tortureEnvSleep = "ORB_MEMORY_TORTURE_SLEEP_MS"
	tortureEnvMark  = "ORB_MEMORY_TORTURE_MARK"
)

// TestMemoryTortureProcess is the child half of the multi-process memory tests: it is a no-op
// unless a parent test re-executes the test binary with the torture environment set.
func TestMemoryTortureProcess(t *testing.T) {
	path := os.Getenv(tortureEnvDB)
	if path == "" {
		t.Skip("child process only")
	}
	role := os.Getenv(tortureEnvRole)
	turns, _ := strconv.Atoi(os.Getenv(tortureEnvTurns))
	sleepMS, _ := strconv.Atoi(os.Getenv(tortureEnvSleep))
	mark := os.Getenv(tortureEnvMark)
	ctx := context.Background()
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("%s: Open: %v", role, err)
	}
	defer func() { _ = db.Close() }()
	store := db.Memory("personal")
	shared := memory.Shared{Store: store}

	var inflightMu sync.Mutex
	summarize := func(ctx context.Context, _, prompt string) (string, error) {
		// A cross-process critical section: the lease must keep two compactors from
		// summarizing at once on one database.
		inflightMu.Lock()
		defer inflightMu.Unlock()
		f, err := os.OpenFile(mark, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			fmt.Printf("OVERLAP %s\n", role)
		} else {
			_ = f.Close()
		}
		fmt.Printf("SUMMARIZING %s\n", role)
		time.Sleep(time.Duration(sleepMS) * time.Millisecond)
		if err == nil {
			_ = os.Remove(mark)
		}
		return fmt.Sprintf("%s summary of %d bytes", role, len(prompt)), nil
	}
	rt, err := agentmemory.New(store,
		agentmemory.WithPeer(role),
		agentmemory.WithSession(role+"-s0"),
		agentmemory.WithViewBytes(memory.MinViewBytes),
		agentmemory.WithSummarizer(summarize),
		agentmemory.WithCompactorOptions(memory.CompactorOptions{Owner: role, MaxCallsPerMin: 10000, MaxCallsPerDay: 100000, MaxInputTokPerDay: 1 << 30}),
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Load(ctx); err != nil {
		t.Fatalf("%s: Load: %v", role, err)
	}
	rt.StartCompactor(ctx)
	defer rt.Close()
	for i := range turns {
		rt.SetSession(fmt.Sprintf("%s-s%d", role, i/6))
		err := rt.RecordTurn(ctx, []ai.Message{
			&ai.UserMessage{Content: ai.NewUserText(fmt.Sprintf("%s turn %d مرحبا 日本語 🚀 %s", role, i, strings.Repeat("x", 120)))},
			&ai.AssistantMessage{Content: []ai.AssistantContentBlock{&ai.TextContent{Text: fmt.Sprintf("%s reply %d", role, i)}}},
		})
		if err != nil {
			t.Fatalf("%s: RecordTurn %d: %v", role, i, err)
		}
		if _, err := rt.Changes(ctx); err != nil {
			t.Fatalf("%s: Changes %d: %v", role, i, err)
		}
		switch i % 5 {
		case 1:
			// A peer whose clock runs hours ahead or behind shares a turn, a node and a profile fact.
			skew := time.Duration((i%3)-1) * 3 * time.Hour
			ts := time.Now().UTC().Add(skew)
			key := fmt.Sprintf("e/%013d-%08x-%s", ts.UnixMilli(), i, role)
			turn, _ := json.Marshal(memory.Turn{ID: key, Session: "skew", Peer: role, User: fmt.Sprintf("%s skewed %d", role, i), TS: ts})
			nodeKey := fmt.Sprintf("s/01/%013d-%08x-%s", ts.UnixMilli(), i, role)
			node, _ := json.Marshal(memory.SummaryNode{ID: nodeKey, Level: 1, Children: []string{key}, FirstTS: ts, LastTS: ts, Text: "peer node", TS: ts})
			prof, _ := json.Marshal(memory.ProfileEntry{ID: role + "-fact", Content: fmt.Sprintf("fact %d", i), TS: ts})
			if _, err := shared.MergeShared(ctx, []map[string]json.RawMessage{{key: turn, nodeKey: node, "p/" + role + "-fact": prof}}, false, nil); err != nil {
				t.Fatalf("%s: MergeShared %d: %v", role, i, err)
			}
		case 3:
			if _, err := rt.CompactNow(ctx); err != nil && !strings.Contains(err.Error(), "memory: compactor") {
				t.Fatalf("%s: CompactNow %d: %v", role, i, err)
			}
		case 4:
			if err := rt.Load(ctx); err != nil {
				t.Fatalf("%s: Load %d: %v", role, i, err)
			}
		}
	}
	fmt.Printf("DONE %s\n", role)
}

type tortureChild struct {
	cmd  *exec.Cmd
	out  *bufio.Scanner
	done chan error
	logs strings.Builder
	mu   sync.Mutex
}

func startTortureChild(t *testing.T, dbPath, role, mark string, turns, sleepMS int, lines chan<- string) *tortureChild {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestMemoryTortureProcess$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(),
		tortureEnvDB+"="+dbPath,
		tortureEnvRole+"="+role,
		tortureEnvTurns+"="+strconv.Itoa(turns),
		tortureEnvSleep+"="+strconv.Itoa(sleepMS),
		tortureEnvMark+"="+mark,
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	c := &tortureChild{cmd: cmd, out: bufio.NewScanner(stdout), done: make(chan error, 1)}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			<-c.done
		}
	})
	go func() {
		for c.out.Scan() {
			line := c.out.Text()
			c.mu.Lock()
			c.logs.WriteString(line + "\n")
			c.mu.Unlock()
			if lines != nil {
				select {
				case lines <- line:
				default:
				}
			}
		}
		_, _ = io.Copy(io.Discard, stdout)
		c.done <- cmd.Wait()
	}()
	return c
}

func (c *tortureChild) output() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.logs.String()
}

// checkMemoryIntegrity verifies every record of a memory namespace decodes under its key, every
// summary's children exist, and the bounded view stays within its byte budget.
func checkMemoryIntegrity(t *testing.T, ctx context.Context, db *DB, store memory.Store) (turns, nodes, duplicateCover int) {
	t.Helper()
	var check string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&check); err != nil || check != "ok" {
		t.Fatalf("integrity_check = %q, %v", check, err)
	}
	all, err := store.Scan(ctx, memory.ScanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	keys := make(map[string]bool, len(all))
	for _, r := range all {
		keys[r.Key] = true
	}
	byKey := make(map[string]memory.SummaryNode)
	for _, r := range all {
		switch {
		case strings.HasPrefix(r.Key, memory.PrefixTurn):
			var tu memory.Turn
			if err := json.Unmarshal(r.Value, &tu); err != nil || tu.ID != r.Key {
				t.Fatalf("corrupt turn %s: %v %s", r.Key, err, r.Value)
			}
			turns++
		case strings.HasPrefix(r.Key, memory.PrefixNode):
			var n memory.SummaryNode
			if err := json.Unmarshal(r.Value, &n); err != nil || n.ID != r.Key || n.Text == "" || len(n.Text) > memory.NodeBytes {
				t.Fatalf("corrupt node %s: %v %s", r.Key, err, r.Value)
			}
			for _, c := range n.Children {
				if !keys[c] {
					t.Fatalf("node %s child %s missing", r.Key, c)
				}
			}
			byKey[r.Key] = n
			nodes++
		case strings.HasPrefix(r.Key, memory.PrefixProfile):
			var p memory.ProfileEntry
			if err := json.Unmarshal(r.Value, &p); err != nil || memory.PrefixProfile+p.ID != r.Key {
				t.Fatalf("corrupt profile %s: %v %s", r.Key, err, r.Value)
			}
		}
	}
	// Within the tree the view holds, every record is summarized once. Summaries a process
	// stored and then lost the view to another process's write stay outside it.
	raw, err := store.Get(ctx, memory.KeyView)
	if err != nil {
		t.Fatal(err)
	}
	var state memory.ViewState
	if raw != nil {
		if err := json.Unmarshal(raw, &state); err != nil {
			t.Fatalf("corrupt view: %v", err)
		}
	}
	cover := map[string]int{}
	var walk func(ref string, depth int)
	walk = func(ref string, depth int) {
		n, ok := byKey[ref]
		if !ok || depth > 16 {
			return
		}
		for _, c := range n.Children {
			cover[c]++
			walk(c, depth+1)
		}
	}
	for _, it := range state.Items {
		cover[it.Ref]++
		walk(it.Ref, 0)
	}
	for c, n := range cover {
		if n > 1 {
			t.Logf("%s is in the view %d times", c, n)
			duplicateCover++
		}
	}
	if orphans := nodes - len(reachable(cover, byKey)); orphans > 0 {
		t.Logf("%d summaries are outside the view", orphans)
	}
	for _, budget := range []int{memory.MinViewBytes, memory.DefaultViewBytes} {
		v, err := memory.BuildView(ctx, store, budget)
		if err != nil {
			t.Fatal(err)
		}
		if v.Bytes > v.HighBytes || len(v.Render()) != v.Bytes {
			t.Fatalf("view %d bytes over budget %d", v.Bytes, v.HighBytes)
		}
	}
	return turns, nodes, duplicateCover
}

func reachable(cover map[string]int, nodes map[string]memory.SummaryNode) map[string]bool {
	out := map[string]bool{}
	for ref := range cover {
		if _, ok := nodes[ref]; ok {
			out[ref] = true
		}
	}
	return out
}

func TestMemoryTwoProcessesCompactOneDatabase(t *testing.T) {
	if testing.Short() {
		t.Skip("spawns processes")
	}
	ctx := context.Background()
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(root, "state", "orb.db")
	db, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	mark := filepath.Join(root, "inflight")
	const turns = 60
	a := startTortureChild(t, dbPath, "alpha", mark, turns, 15, nil)
	b := startTortureChild(t, dbPath, "beta", mark, turns, 15, nil)
	for _, c := range []*tortureChild{a, b} {
		select {
		case err := <-c.done:
			if err != nil {
				t.Fatalf("child failed: %v\n%s", err, c.output())
			}
		case <-time.After(3 * time.Minute):
			t.Fatalf("child hung\n%s", c.output())
		}
	}
	overlaps := strings.Count(a.output(), "OVERLAP") + strings.Count(b.output(), "OVERLAP")
	store := db.Memory("personal")
	gotTurns, nodes, dup := checkMemoryIntegrity(t, ctx, db, store)
	t.Logf("turns=%d nodes=%d duplicate-covered=%d overlapping-summaries=%d", gotTurns, nodes, dup, overlaps)
	// Every recorded turn survives plus the merged skewed peer turns.
	if want := 2*turns + 2*(turns/5); gotTurns != want {
		t.Fatalf("turns = %d, want %d", gotTurns, want)
	}
	if overlaps != 0 {
		t.Fatalf("%d summaries ran while another process held the compactor lease\n%s\n%s", overlaps, a.output(), b.output())
	}
	if dup != 0 {
		t.Fatalf("%d records are in the view twice", dup)
	}
}

func TestMemoryKilledMidCompactionReopens(t *testing.T) {
	if testing.Short() {
		t.Skip("spawns processes")
	}
	ctx := context.Background()
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(root, "state", "orb.db")
	lines := make(chan string, 64)
	c := startTortureChild(t, dbPath, "victim", filepath.Join(root, "inflight"), 400, 300, lines)
	deadline := time.After(2 * time.Minute)
	summaries := 0
	for summaries < 2 {
		select {
		case line := <-lines:
			if strings.HasPrefix(line, "SUMMARIZING") {
				summaries++
			}
		case err := <-c.done:
			t.Fatalf("child exited before compaction: %v\n%s", err, c.output())
		case <-deadline:
			t.Fatalf("child never compacted\n%s", c.output())
		}
	}
	if err := c.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	// Windows ends a killed process with exit status 1 rather than a signal.
	if err := <-c.done; err == nil || runtime.GOOS != "windows" && !strings.Contains(err.Error(), "killed") {
		t.Fatalf("child wait = %v", err)
	}
	db, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("reopen after kill -9: %v", err)
	}
	defer func() { _ = db.Close() }()
	store := db.Memory("personal")
	turns, nodes, _ := checkMemoryIntegrity(t, ctx, db, store)
	if turns == 0 {
		t.Fatal("no turns survived")
	}
	// The dead compactor's lease expires on its own; a fresh compactor then makes progress.
	raw, err := store.Get(ctx, memory.KeyLease)
	if err != nil {
		t.Fatal(err)
	}
	if raw != nil {
		var lease memory.Lease
		if err := json.Unmarshal(raw, &lease); err != nil || lease.Owner != "victim" || time.Until(lease.ExpiresAt) > memory.LeaseTTL {
			t.Fatalf("stale lease = %s, %v", raw, err)
		}
	}
	t.Logf("after kill -9: turns=%d nodes=%d lease=%s", turns, nodes, raw)
	if err := store.Delete(ctx, memory.KeyLease); err != nil {
		t.Fatal(err)
	}
	comp := memory.NewCompactor(store, func(context.Context, string, string) (string, error) { return "after restart", nil }, memory.CompactorOptions{Owner: "survivor"})
	if _, err := comp.CompactForce(ctx, memory.MinViewBytes, 4); err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("compaction after restart: %v", err)
	}
	checkMemoryIntegrity(t, ctx, db, store)
}
