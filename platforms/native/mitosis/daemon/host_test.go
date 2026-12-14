package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/config"
	attach "github.com/OrdalieTech/orb/agent/mitosis"
	"github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/ai/providers/faux"
	"github.com/OrdalieTech/orb/engine/harness"
	"github.com/OrdalieTech/orb/internal/document"
	"github.com/OrdalieTech/orb/mitosis"
	"github.com/OrdalieTech/orb/mitosis/protocol"
	"github.com/OrdalieTech/orb/platforms/native"
	"github.com/OrdalieTech/orb/platforms/native/sqlite"
)

func TestHostListsAndReadsThisMachinesThreadsAndLaunchesOnlyIntoFolders(t *testing.T) {
	root := t.TempDir()
	agentDir := filepath.Join(root, "agent")
	t.Setenv(config.EnvAgentDir, agentDir)
	t.Setenv("ORB_STATE_HOME", filepath.Join(root, "state"))
	t.Setenv("ORB_MITOSIS_HOME", filepath.Join(root, "mitosis"))
	t.Setenv("ORB_OFFLINE", "1")
	jsonl := filepath.Join(root, "s.jsonl")
	cwd, _ := json.Marshal(root) // a Windows path has backslashes to escape
	if err := os.WriteFile(jsonl, []byte(`{"type":"session","version":3,"id":"11111111-2222-4333-8444-555555555555","timestamp":"2026-09-27T10:00:00.000Z","cwd":`+string(cwd)+`}
{"type":"message","id":"a1b2c3d4","parentId":null,"timestamp":"2026-09-27T10:00:01.000Z","message":{"role":"user","content":"`+strings.Repeat("long ", 60)+`","timestamp":1790503201000}}
`), 0600); err != nil {
		t.Fatal(err)
	}
	state, err := native.Open(t.Context(), agentDir, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = state.Close() }() // Windows cannot remove the temp dir around an open database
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

	raw, err := s.host(t.Context(), p, "host.sessions", mitosis.JSON(struct{}{}))
	var page struct {
		Items []struct {
			ID    string `json:"session_id"`
			CWD   string `json:"cwd"`
			First string `json:"first"`
		} `json:"items"`
	}
	if err != nil || json.Unmarshal(raw, &page) != nil || len(page.Items) != 1 || page.Items[0].CWD != root || len([]rune(page.Items[0].First)) != 160 {
		t.Fatalf("sessions: %s %v", raw, err)
	}
	raw, err = s.host(t.Context(), p, "host.read", mitosis.JSON(map[string]any{"session_id": page.Items[0].ID, "tail": 1}))
	var read struct {
		Messages []json.RawMessage
		From     int
	}
	if err != nil || json.Unmarshal(raw, &read) != nil || len(read.Messages) != 1 || read.From < 0 {
		t.Fatalf("read: %s %v", raw, err)
	}
	for _, bad := range []string{"relative/dir", filepath.Join(root, "missing"), jsonl} {
		if _, err := s.host(t.Context(), p, "host.launch", mitosis.JSON(map[string]string{"cwd": bad})); err == nil {
			t.Fatalf("launched into %q", bad)
		}
	}
	if _, err := s.host(t.Context(), p, "host.launch", mitosis.JSON(map[string]string{"session_id": "unknown"})); mitosis.Code(err) != "not_found" {
		t.Fatalf("unknown thread: %v", err)
	}
	// A thread open in another Orb here (a terminal one) is busy, not an Orb that dies unseen.
	lock, err := state.OwnerLock("11111111-2222-4333-8444-555555555555")
	if err != nil || lock.Lock() != nil {
		t.Fatal("lock:", err)
	}
	if _, err := s.host(t.Context(), p, "host.launch", mitosis.JSON(map[string]string{"session_id": "11111111-2222-4333-8444-555555555555"})); mitosis.Code(err) != "busy" {
		t.Fatalf("launched a thread open elsewhere: %v", err)
	}
	// With neither folder nor thread, the agent's default conversation: the thread written in last.
	if _, err := s.host(t.Context(), p, "host.launch", mitosis.JSON(struct{}{})); mitosis.Code(err) != "busy" {
		t.Fatalf("the default conversation: %v", err)
	}
	_ = lock.Close()
	// At the cap an Orb between turns gives way; Orbs all in a turn refuse the next.
	for i := range maxLaunched {
		l := &launched{input: io.NopCloser(nil)}
		l.turn.Store(true)
		s.launched[string(rune('a'+i))] = l
	}
	if _, err := s.host(t.Context(), p, "host.launch", mitosis.JSON(map[string]string{"cwd": root})); mitosis.Code(err) != "resource_exhausted" {
		t.Fatalf("launch past the cap: %v", err)
	}
	raw, err = s.host(t.Context(), p, "host.update", mitosis.JSON(struct{}{}))
	if err != nil || !strings.Contains(string(raw), "development build") {
		t.Fatalf("a development build updated itself: %s %v", raw, err)
	}
	if got, err := launchFolder("~"); err != nil || !filepath.IsAbs(got) {
		t.Fatalf("~ = %q %v", got, err)
	}

	for _, d := range []string{"b/.git", "A", ".hidden", "c"} {
		if err := os.MkdirAll(filepath.Join(root, "pick", d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "pick", "c", ".git"), []byte("gitdir: elsewhere\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "pick", "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	raw, err = s.host(t.Context(), p, "host.dirs", mitosis.JSON(map[string]string{"path": filepath.Join(root, "pick")}))
	var dirs struct {
		Path, Parent string
		Dirs         []struct {
			Name string
			Git  bool
		}
	}
	if err != nil || json.Unmarshal(raw, &dirs) != nil || dirs.Path != filepath.Join(root, "pick") || dirs.Parent != root ||
		fmt.Sprint(dirs.Dirs) != "[{A false} {b true} {c true}]" {
		t.Fatalf("dirs: %s %v", raw, err)
	}
	if raw, err = s.host(t.Context(), p, "host.dirs", mitosis.JSON(struct{}{})); err != nil || !strings.Contains(string(raw), `"dirs":[`) {
		t.Fatalf("home dirs: %s %v", raw, err)
	}
	if _, err := s.host(t.Context(), p, "host.dirs", mitosis.JSON(map[string]string{"path": "relative"})); err == nil {
		t.Fatal("listed a relative folder")
	}

	// A cited file comes in pieces, into a folder of its own; a piece names no other file.
	t.Setenv("TMPDIR", root)
	var put struct{ Path string }
	for _, piece := range []string{"hello ", "world"} {
		raw, err = s.host(t.Context(), p, "host.attach", mitosis.JSON(map[string]any{"name": "../shot.png", "path": put.Path, "data": []byte(piece)}))
		if err != nil || json.Unmarshal(raw, &put) != nil {
			t.Fatalf("attach: %s %v", raw, err)
		}
	}
	if got, _ := os.ReadFile(put.Path); string(got) != "hello world" || filepath.Base(put.Path) != "shot.png" {
		t.Fatalf("attached %q at %s", got, put.Path)
	}
	if _, err := s.host(t.Context(), p, "host.attach", mitosis.JSON(map[string]any{"path": filepath.Join(root, "pick", "file"), "data": []byte("x")})); err == nil {
		t.Fatal("appended to a file outside the attachments")
	}
}

// An app opening a thread a terminal Orb holds off Mitosis joins that Orb: asked, it comes on
// Mitosis, and host.launch answers the thread it holds instead of busy.
func TestAThreadHeldOffMitosisJoinsItsHolder(t *testing.T) {
	root, err := os.MkdirTemp(map[bool]string{true: "", false: "/tmp"}[runtime.GOOS == "windows"], "orb-join-")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(root) }()
	agentDir := filepath.Join(root, "agent")
	t.Setenv(config.EnvAgentDir, agentDir)
	ctx := t.Context()
	daemonState, err := native.Open(ctx, agentDir, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = daemonState.Close() }()
	holderState, err := native.Open(ctx, agentDir, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holderState.Close() }()
	stored, err := holderState.Sessions().Create(ctx, harness.SessionCreateOptions{CWD: root})
	if err != nil {
		t.Fatal(err)
	}
	manager, err := session.FromHarnessStorage(stored.Storage(), session.WithHarnessRepo(holderState.Sessions()))
	if err != nil {
		t.Fatal(err)
	}
	if err = holderState.BindSession(manager); err != nil {
		t.Fatal(err)
	}
	provider := faux.New(faux.Options{})
	holder, err := agent.NewAgentSessionRuntime(ctx, agent.AgentSessionOptions{CWD: root, AgentDir: agentDir, SessionManager: manager, Model: provider.GetModel(), StreamFn: provider.StreamSimple})
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Dispose(ctx)
	b, err := mitosis.Open(&document.Memory{}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	s := New(ctx, daemonState, "personal", "dev", b, nil, "")
	launch := func() (json.RawMessage, error) {
		return s.host(ctx, b.Principal(), "host.launch", mitosis.JSON(map[string]string{"session_id": stored.Metadata().ID}))
	}
	if _, err = launch(); mitosis.Code(err) != "busy" {
		t.Fatalf("a holder that does not answer: %v", err)
	}
	stop, err := holderState.ServeHeld(ctx, stored.Metadata().ID, func(ctx context.Context, method string, _ json.RawMessage) (json.RawMessage, error) {
		if method != "mitosis" {
			return nil, mitosis.Fail("not_found")
		}
		enrolled, token, err := b.Enroll("terminal")
		if err != nil {
			return nil, err
		}
		a, err := attach.Attach(ctx, holder, attach.Options{InstanceID: enrolled.ID, Store: &document.Memory{}, Authorize: b.Authorize})
		if err != nil {
			return nil, err
		}
		t.Cleanup(func() { _ = a.Close() })
		generation, err := b.Attach(enrolled.ID, token, protocol.NewID(), mitosis.NewLocal(a.Invoke))
		if err == nil {
			err = a.SetGeneration(generation)
		}
		return mitosis.JSON(struct{}{}), err
	})
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	raw, err := launch()
	var joined struct {
		SessionID string `json:"session_id"`
	}
	if err != nil || json.Unmarshal(raw, &joined) != nil || joined.SessionID != stored.Metadata().ID {
		t.Fatalf("launch = %s %v, want the holder's thread %q", raw, err, stored.Metadata().ID)
	}
	if len(s.launched) != 0 {
		t.Fatal("a second Orb was started on the held thread")
	}
}

type closeFlag struct{ closed atomic.Bool }

func (c *closeFlag) Close() error { c.closed.Store(true); return nil }

func TestALaunchedOrbEndsWhenQuietOutsideATurn(t *testing.T) {
	events, write := io.Pipe()
	input := &closeFlag{}
	go idle(events, &launched{input: input}, 200*time.Millisecond)
	_, _ = write.Write([]byte(`{"type":"agent_start"}` + "\n"))
	time.Sleep(500 * time.Millisecond)
	if input.closed.Load() {
		t.Fatal("ended during a turn")
	}
	_, _ = write.Write([]byte(`{"type":"agent_end"}` + "\n"))
	for deadline := time.Now().Add(2 * time.Second); !input.closed.Load(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("a quiet Orb was kept")
		}
	}
	_ = write.Close()
}

func TestHostLoginRelaysSignInToThePeer(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stand-in")
	}
	script := filepath.Join(t.TempDir(), "orb")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"+
		"echo '{\"type\":\"auth_url\",\"url\":\"https://claude.ai/oauth/authorize\"}'\n"+
		"echo '{\"type\":\"prompt\",\"kind\":\"manual_code\",\"message\":\"Paste the code\"}'\n"+
		"read code\necho \"{\\\"type\\\":\\\"done\\\",\\\"code\\\":\\\"$code\\\"}\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A sign-in ends the launched Orbs between turns, so they reopen with the new credential.
	quiet, working := &closeFlag{}, &closeFlag{}
	busy := &launched{input: working}
	busy.turn.Store(true)
	s := &Service{loginExecutable: func() (string, error) { return script, nil }, logins: map[string]*hostLogin{}, launched: map[string]*launched{"quiet": {input: quiet}, "busy": busy}, ctx: t.Context()}
	call := func(method string, params any) map[string]json.RawMessage {
		t.Helper()
		raw, err := s.login(t.Context(), method, mitosis.JSON(params))
		if err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		var result map[string]json.RawMessage
		_ = json.Unmarshal(raw, &result)
		return result
	}
	var id string
	_ = json.Unmarshal(call("host.login.start", map[string]string{"provider": "anthropic", "method": "oauth"})["login_id"], &id)
	var events []json.RawMessage
	cursor := 0
	for len(events) < 2 {
		page := call("host.login.poll", map[string]any{"login_id": id, "cursor": cursor})
		var batch []json.RawMessage
		_ = json.Unmarshal(page["events"], &batch)
		_ = json.Unmarshal(page["cursor"], &cursor)
		events = append(events, batch...)
	}
	call("host.login.answer", map[string]string{"login_id": id, "value": "the-code"})
	for {
		page := call("host.login.poll", map[string]any{"login_id": id, "cursor": cursor})
		var batch []json.RawMessage
		_ = json.Unmarshal(page["events"], &batch)
		_ = json.Unmarshal(page["cursor"], &cursor)
		events = append(events, batch...)
		if string(page["done"]) == "true" {
			break
		}
	}
	if len(events) != 3 || !strings.Contains(string(events[2]), `"code":"the-code"`) {
		t.Fatalf("events = %s", events)
	}
	if !quiet.closed.Load() || working.closed.Load() {
		t.Fatalf("after sign-in: quiet ended %v, working ended %v", quiet.closed.Load(), working.closed.Load())
	}
	if _, err := s.login(t.Context(), "host.login.poll", mitosis.JSON(map[string]any{"login_id": id})); mitosis.Code(err) != "not_found" {
		t.Fatalf("finished sign-in still polled: %v", err)
	}
	if _, err := s.login(t.Context(), "host.login.start", mitosis.JSON(map[string]string{"provider": "anthropic", "method": "browser"})); mitosis.Code(err) != "invalid_params" {
		t.Fatalf("unknown method: %v", err)
	}
}

// A peer changes the machine's plugins as `orb plugins` does there, hears what orb refused, and
// the Orbs this Mitosis started end to reopen with the change: at once between turns, after theirs.
func TestAPluginChangeReachesTheOrbsThisMitosisStarted(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stand-in")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "orb")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho \"$@\" >> "+filepath.Join(dir, "calls")+"\n"+
		"case \"$*\" in\n"+
		"'plugins list --json') echo '{\"name\":\"permissions\",\"on\":false}' ;;\n"+
		"*nope*) echo 'Error: permissions.mode is one of auto, enforce, log' >&2; exit 1 ;;\n"+
		"esac\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	events, write := io.Pipe()
	defer func() { _ = write.Close() }()
	quiet, working := &closeFlag{}, &closeFlag{}
	busy := &launched{input: working}
	go idle(events, busy, time.Hour)
	_, _ = write.Write([]byte(`{"type":"agent_start"}` + "\n"))
	for !busy.turn.Load() {
		time.Sleep(10 * time.Millisecond)
	}
	s := &Service{loginExecutable: func() (string, error) { return script, nil }, launched: map[string]*launched{"quiet": {input: quiet}, "busy": busy}, ctx: t.Context()}
	call := func(method string, params any) string {
		t.Helper()
		raw, err := s.cli(t.Context(), method, mitosis.JSON(params))
		if err != nil {
			t.Fatalf("%s %v: %v", method, params, err)
		}
		return string(raw)
	}
	if got := call("host.plugins", struct{}{}); got != `{"plugins":[{"name":"permissions","on":false}]}` {
		t.Fatalf("plugins = %s", got)
	}
	call("host.plugins.set", map[string]any{"name": "permissions", "on": true})
	call("host.plugins.set", map[string]any{"name": "permissions", "key": "mode", "value": "enforce"})
	if got := call("host.plugins.set", map[string]any{"name": "permissions", "key": "mode", "value": "nope"}); got != `{"error":"permissions.mode is one of auto, enforce, log"}` {
		t.Fatalf("refused choice = %s", got)
	}
	if _, err := s.cli(t.Context(), "host.plugins.set", mitosis.JSON(map[string]any{"name": "--all", "on": true})); mitosis.Code(err) != "invalid_params" {
		t.Fatalf("a flag for a name: %v", err)
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "calls"))
	if string(calls) != "plugins list --json\nplugins enable permissions\nplugins set permissions mode \"enforce\"\nplugins set permissions mode \"nope\"\n" {
		t.Fatalf("calls:\n%s", calls)
	}
	if !quiet.closed.Load() || working.closed.Load() {
		t.Fatalf("after the change: quiet ended %v, working ended %v", quiet.closed.Load(), working.closed.Load())
	}
	_, _ = write.Write([]byte(`{"type":"agent_end"}` + "\n"))
	for deadline := time.Now().Add(2 * time.Second); !working.closed.Load(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("an Orb that was busy kept running after its turn")
		}
	}
}

func TestADefaultModelTakesItsLevelAlong(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stand-in")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "orb")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho \"$@\" >> "+filepath.Join(dir, "calls")+"\necho '{\"type\":\"done\"}'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := &Service{loginExecutable: func() (string, error) { return script, nil }, ctx: t.Context()}
	for _, params := range []map[string]string{{"provider": "anthropic", "id": "claude-opus-4-5"}, {"provider": "anthropic", "id": "claude-opus-4-5", "level": "high"}} {
		if _, err := s.cli(t.Context(), "host.models.use", mitosis.JSON(params)); err != nil {
			t.Fatalf("%v: %v", params, err)
		}
	}
	if _, err := s.cli(t.Context(), "host.models.use", mitosis.JSON(map[string]string{"provider": "anthropic", "id": "claude-opus-4-5", "level": "--all"})); mitosis.Code(err) != "invalid_params" {
		t.Fatalf("a flag for a level: %v", err)
	}
	if calls, _ := os.ReadFile(filepath.Join(dir, "calls")); string(calls) != "models use anthropic claude-opus-4-5\nmodels use anthropic claude-opus-4-5 high\n" {
		t.Fatalf("calls:\n%s", calls)
	}
}

// An Orb updated in place brings Mitosis along: once its binary is another file that runs,
// Mitosis restarts into it, but only with no turn running for a peer.
func TestMitosisFollowsItsBinaryBetweenTurns(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Mitosis cannot exec on Windows")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "orb")
	install := func(script string) {
		staged := filepath.Join(dir, "staged")
		if err := os.WriteFile(staged, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(staged, exe); err != nil {
			t.Fatal(err)
		}
	}
	install("echo old")
	busy := &launched{}
	busy.turn.Store(true)
	restarted := make(chan string, 1)
	s := &Service{launched: map[string]*launched{"busy": busy}, restart: func(path string) { restarted <- path }, ctx: t.Context()}
	go s.follow(exe, 5*time.Millisecond)
	time.Sleep(20 * time.Millisecond) // follow has read the binary it started from
	install("echo new")
	select {
	case <-restarted:
		t.Fatal("restarted during a turn")
	case <-time.After(100 * time.Millisecond):
	}
	install("exit 1")
	busy.turn.Store(false)
	select {
	case <-restarted:
		t.Fatal("restarted into a binary that does not run")
	case <-time.After(100 * time.Millisecond):
	}
	install("echo new")
	select {
	case path := <-restarted:
		if path != exe {
			t.Fatalf("restarted into %q", path)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Mitosis kept running the old binary")
	}
}

// A peer allowed on the machine gets its shell in a folder: what it types runs there, the output
// comes back by offset until the shell ends, and a closed terminal is gone.
func TestHostTerminalRunsAShellInTheFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no pseudo-terminals on Windows")
	}
	t.Setenv("SHELL", "/bin/sh")
	dir := t.TempDir()
	s := &Service{terminals: map[string]*hostTerminal{}, ctx: t.Context()}
	call := func(method string, params any, result any) {
		t.Helper()
		raw, err := s.terminal(t.Context(), method, mitosis.JSON(params))
		if err != nil || result != nil && json.Unmarshal(raw, result) != nil {
			t.Fatalf("%s: %s %v", method, raw, err)
		}
	}
	var opened struct {
		ID string `json:"terminal_id"`
	}
	call("host.terminal.open", map[string]any{"cwd": dir, "cols": 80, "rows": 24}, &opened)
	call("host.terminal.write", map[string]any{"terminal_id": opened.ID, "data": []byte("pwd; exit\n")}, nil)
	var out []byte
	var r struct {
		Data   []byte `json:"data"`
		Offset int64  `json:"offset"`
		Done   bool   `json:"done"`
	}
	for deadline := time.Now().Add(10 * time.Second); !r.Done && time.Now().Before(deadline); {
		r.Data = nil
		call("host.terminal.read", map[string]any{"terminal_id": opened.ID, "offset": r.Offset}, &r)
		out = append(out, r.Data...)
	}
	if !r.Done || !bytes.Contains(out, []byte(filepath.Base(dir))) {
		t.Fatalf("shell output %q, done %v", out, r.Done)
	}
	call("host.terminal.close", map[string]any{"terminal_id": opened.ID}, nil)
	if _, err := s.terminal(t.Context(), "host.terminal.read", mitosis.JSON(map[string]any{"terminal_id": opened.ID})); mitosis.Code(err) != "not_found" {
		t.Fatalf("a closed terminal still answers: %v", err)
	}
}

func TestHostSessionArchiveAndLocalOnlyVisibility(t *testing.T) {
	root := t.TempDir()
	agentDir := filepath.Join(root, "agent")
	t.Setenv(config.EnvAgentDir, agentDir)
	t.Setenv("ORB_STATE_HOME", filepath.Join(root, "state"))
	t.Setenv("ORB_MITOSIS_HOME", filepath.Join(root, "mitosis"))
	t.Setenv("ORB_OFFLINE", "1")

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

	cwdJSON, _ := json.Marshal(root)
	importSession := func(id, text string) {
		t.Helper()
		p := filepath.Join(root, id+".jsonl")
		data := fmt.Sprintf(
			"{\"type\":\"session\",\"version\":3,\"id\":%q,\"timestamp\":\"2026-09-27T10:00:00.000Z\",\"cwd\":%s}\n"+
				"{\"type\":\"message\",\"id\":\"m1\",\"parentId\":null,\"timestamp\":\"2026-09-27T10:00:01.000Z\",\"message\":{\"role\":\"user\",\"content\":%q,\"timestamp\":1790503201000}}\n",
			id, string(cwdJSON), text,
		)
		if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := state.Sessions().OpenPath(t.Context(), p); err != nil {
			t.Fatal("import:", err)
		}
	}

	const (
		idNormal  = "11111111-1111-4111-8111-111111111111"
		idPrivate = "22222222-2222-4222-8222-222222222222"
	)
	importSession(idNormal, "normal session")
	importSession(idPrivate, "private session")
	if err := state.Sessions().SetSessionLocalOnly(t.Context(), idPrivate, true); err != nil {
		t.Fatal(err)
	}

	s := New(t.Context(), state, "personal", "dev", b, nil, "")
	remotePeer := mitosis.Principal{PeerID: "orb:ed25519:remote", Subject: mitosis.Subject{Kind: "controller"}}
	localPeer := mitosis.Principal{PeerID: b.PeerID(), Subject: mitosis.Subject{Kind: "controller"}}

	attachFakeRuntime(t, b, "open-normal", &fakeWakeEndpoint{sessionID: idNormal})
	idleClosed := &closeFlag{}
	busyClosed := &closeFlag{}
	busyLaunch := &launched{session: idNormal, alias: "launch-busy", input: busyClosed}
	busyLaunch.turn.Store(true)
	idleLaunch := &launched{session: idNormal, alias: "launch-idle", input: idleClosed}
	s.mu.Lock()
	s.launched[idleLaunch.alias] = idleLaunch
	s.launched[busyLaunch.alias] = busyLaunch
	s.mu.Unlock()

	listIDs := func(p mitosis.Principal, params any) []string {
		t.Helper()
		raw, err := s.host(t.Context(), p, "host.sessions", mitosis.JSON(params))
		if err != nil {
			t.Fatalf("host.sessions: %v", err)
		}
		var page struct {
			Items []struct {
				ID string `json:"session_id"`
			} `json:"items"`
		}
		if err := json.Unmarshal(raw, &page); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		ids := make([]string, 0, len(page.Items))
		for _, it := range page.Items {
			ids = append(ids, it.ID)
		}
		return ids
	}
	describedIDs := func() []string {
		t.Helper()
		raw, err := b.Handle(t.Context(), b.PeerID(), "agent.describe", mitosis.JSON(struct{}{}))
		if err != nil {
			t.Fatalf("agent.describe: %v", err)
		}
		var out struct {
			Items []mitosis.Conversation `json:"items"`
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("unmarshal agent.describe: %v", err)
		}
		ids := make([]string, 0, len(out.Items))
		for _, c := range out.Items {
			ids = append(ids, c.SessionID)
		}
		return ids
	}

	// Remote peer cannot see local_only session; local owner can see both; open idNormal is described.
	if got := listIDs(remotePeer, struct{}{}); len(got) != 1 || got[0] != idNormal {
		t.Fatalf("remote peer sessions = %v, want [%s]", got, idNormal)
	}
	if got := listIDs(localPeer, struct{}{}); len(got) != 2 {
		t.Fatalf("local peer sessions = %v, want 2 sessions", got)
	}
	if got := describedIDs(); len(got) != 1 || got[0] != idNormal {
		t.Fatalf("agent.describe before archive = %v, want [%s]", got, idNormal)
	}

	// Unknown ID returns not_found; missing ID returns invalid_params.
	if _, err := s.host(t.Context(), localPeer, "host.session.archive", mitosis.JSON(map[string]any{})); mitosis.Code(err) != "invalid_params" {
		t.Fatalf("missing id: got %v, want invalid_params", err)
	}
	if _, err := s.host(t.Context(), localPeer, "host.session.archive", mitosis.JSON(map[string]any{"id": "nonexistent"})); mitosis.Code(err) != "not_found" {
		t.Fatalf("unknown id: got %v, want not_found", err)
	}

	// Archive idNormal (default archived=true).
	raw, err := s.host(t.Context(), localPeer, "host.session.archive", mitosis.JSON(map[string]any{"session_id": idNormal}))
	if err != nil {
		t.Fatalf("archive: %v", err)
	}
	var archRes struct {
		ID       string `json:"id"`
		Archived bool   `json:"archived"`
	}
	if err := json.Unmarshal(raw, &archRes); err != nil || archRes.ID != idNormal || !archRes.Archived {
		t.Fatalf("archive response = %s (%v)", raw, err)
	}

	// Archiving hides idNormal from host.sessions and agent.describe, closes idle launched Orbs, and marks busy ones stale.
	if got := listIDs(remotePeer, struct{}{}); len(got) != 0 {
		t.Fatalf("remote active after archive = %v, want []", got)
	}
	if got := listIDs(remotePeer, map[string]any{"archived": true}); len(got) != 1 || got[0] != idNormal {
		t.Fatalf("remote archived = %v, want [%s]", got, idNormal)
	}
	if got := describedIDs(); len(got) != 0 {
		t.Fatalf("agent.describe after archive = %v, want []", got)
	}
	if !idleLaunch.stale.Load() || !idleClosed.closed.Load() {
		t.Fatalf("idle launched: stale=%v closed=%v, want true/true", idleLaunch.stale.Load(), idleClosed.closed.Load())
	}
	if !busyLaunch.stale.Load() || busyClosed.closed.Load() {
		t.Fatalf("busy launched: stale=%v closed=%v, want true/false", busyLaunch.stale.Load(), busyClosed.closed.Load())
	}

	// Unarchive idNormal (archived=false) restores it in host.sessions and agent.describe.
	raw, err = s.host(t.Context(), localPeer, "host.session.archive", mitosis.JSON(map[string]any{"id": idNormal, "archived": false}))
	if err != nil {
		t.Fatalf("unarchive: %v", err)
	}
	if err := json.Unmarshal(raw, &archRes); err != nil || archRes.ID != idNormal || archRes.Archived {
		t.Fatalf("unarchive response = %s (%v)", raw, err)
	}
	if got := listIDs(remotePeer, struct{}{}); len(got) != 1 || got[0] != idNormal {
		t.Fatalf("remote active after unarchive = %v, want [%s]", got, idNormal)
	}
	if got := listIDs(remotePeer, map[string]any{"archived": true}); len(got) != 0 {
		t.Fatalf("remote archived after unarchive = %v, want []", got)
	}
	if got := describedIDs(); len(got) != 1 || got[0] != idNormal {
		t.Fatalf("agent.describe after unarchive = %v, want [%s]", got, idNormal)
	}
}

// A local-only thread stays off every call a peer makes, not only its listing: read, archive and
// launch answer not_found, and a peer's default conversation is the last thread it may see.
func TestHostKeepsLocalOnlyThreadsFromPeers(t *testing.T) {
	root := t.TempDir()
	agentDir := filepath.Join(root, "agent")
	t.Setenv(config.EnvAgentDir, agentDir)
	t.Setenv("ORB_STATE_HOME", filepath.Join(root, "state"))
	t.Setenv("ORB_MITOSIS_HOME", filepath.Join(root, "mitosis"))
	t.Setenv("ORB_OFFLINE", "1")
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
	cwd, _ := json.Marshal(root)
	const shared, private = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
	for i, id := range []string{shared, private} { // the private thread is the one written in last
		path := filepath.Join(root, id+".jsonl")
		data := fmt.Sprintf("{\"type\":\"session\",\"version\":3,\"id\":%q,\"timestamp\":\"2026-09-2%dT10:00:00.000Z\",\"cwd\":%s}\n"+
			"{\"type\":\"message\",\"id\":\"m1\",\"parentId\":null,\"timestamp\":\"2026-09-2%dT10:00:01.000Z\",\"message\":{\"role\":\"user\",\"content\":\"hi\",\"timestamp\":1790503201000}}\n", id, 7+i, string(cwd), 7+i)
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := state.Sessions().OpenPath(t.Context(), path); err != nil {
			t.Fatal("import:", err)
		}
	}
	if err := state.Sessions().SetSessionLocalOnly(t.Context(), private, true); err != nil {
		t.Fatal(err)
	}
	s := New(t.Context(), state, "personal", "dev", b, nil, "")
	peer := mitosis.Principal{PeerID: "orb:ed25519:remote", Subject: mitosis.Subject{Kind: "controller"}}
	for _, call := range []struct{ method, param string }{{"host.read", "session_id"}, {"host.session.archive", "session_id"}, {"host.session.archive", "id"}, {"host.launch", "session_id"}} {
		if _, err := s.host(t.Context(), peer, call.method, mitosis.JSON(map[string]string{call.param: private})); mitosis.Code(err) != "not_found" {
			t.Fatalf("%s by a peer of a local-only thread: %v, want not_found", call.method, err)
		}
	}
	if archived, err := state.Sessions().MatchSessions(t.Context(), sqlite.SessionFilter{IDs: []string{private}}); err != nil || len(archived) != 1 || archived[0].Archived {
		t.Fatalf("a peer archived a local-only thread: %+v %v", archived, err)
	}
	if raw, err := s.host(t.Context(), b.Principal(), "host.read", mitosis.JSON(map[string]string{"session_id": private})); err != nil || !strings.Contains(string(raw), `"hi"`) {
		t.Fatalf("the owner reading its own local-only thread: %s %v", raw, err)
	}
	// Held elsewhere, the peer's default conversation answers busy instead of opening the private one.
	lock, err := state.OwnerLock(shared)
	if err != nil || lock.Lock() != nil {
		t.Fatal("lock:", err)
	}
	defer func() { _ = lock.Close() }()
	if _, err := s.host(t.Context(), peer, "host.launch", mitosis.JSON(struct{}{})); mitosis.Code(err) != "busy" {
		t.Fatalf("a peer's default conversation: %v, want the shared thread (busy)", err)
	}
}

func TestHostMCPManagement(t *testing.T) {
	root := t.TempDir()
	agentDir := filepath.Join(root, "agent")
	t.Setenv(config.EnvAgentDir, agentDir)
	t.Setenv("ORB_STATE_HOME", filepath.Join(root, "state"))
	t.Setenv("ORB_MITOSIS_HOME", filepath.Join(root, "mitosis"))
	t.Setenv("ORB_OFFLINE", "1")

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
	s := New(t.Context(), state, "personal", "dev", b, nil, "")
	p := mitosis.Principal{PeerID: "orb:ed25519:x", Subject: mitosis.Subject{Kind: "controller"}}

	// 1. Add remote HTTPS OAuth server.
	raw, err := s.host(t.Context(), p, "host.mcp.add", mitosis.JSON(map[string]any{
		"name":        "sentry",
		"url":         "https://mcp.sentry.dev/mcp",
		"description": "Sentry issues",
	}))
	if err != nil {
		t.Fatalf("add sentry: %v", err)
	}
	var added mcpServerInfo
	if err := json.Unmarshal(raw, &added); err != nil || added.Name != "sentry" || !added.OAuth || !added.Synced || !added.Enabled {
		t.Fatalf("add sentry response: %s (%v)", raw, err)
	}

	// 2. Add remote HTTPS server with bearer token + custom secret header.
	const secretToken = "super-secret-bearer-token-value"
	const secretAPIKey = "super-secret-x-api-key-value"
	raw, err = s.host(t.Context(), p, "host.mcp.add", mitosis.JSON(map[string]any{
		"name":    "docs",
		"url":     "https://docs.example.com/mcp",
		"token":   secretToken,
		"headers": map[string]string{"X-Api-Key": secretAPIKey},
	}))
	if err != nil {
		t.Fatalf("add docs: %v", err)
	}
	if strings.Contains(string(raw), secretToken) || strings.Contains(string(raw), secretAPIKey) {
		t.Fatalf("add response leaked secret header values: %s", raw)
	}

	// 3. Add local stdio server.
	raw, err = s.host(t.Context(), p, "host.mcp.add", mitosis.JSON(map[string]any{
		"name":    "localfs",
		"command": "npx",
		"args":    []string{"-y", "@modelcontextprotocol/server-filesystem", "."},
	}))
	if err != nil {
		t.Fatalf("add localfs: %v", err)
	}
	var addedStdio mcpServerInfo
	if err := json.Unmarshal(raw, &addedStdio); err != nil || addedStdio.Transport != "stdio" || addedStdio.OAuth || addedStdio.Synced {
		t.Fatalf("add localfs response: %s (%v)", raw, err)
	}

	// 4. List servers and verify secret header values are NEVER returned.
	raw, err = s.host(t.Context(), p, "host.mcp.list", mitosis.JSON(struct{}{}))
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if strings.Contains(string(raw), secretToken) || strings.Contains(string(raw), secretAPIKey) {
		t.Fatalf("host.mcp.list leaked secret header values: %s", raw)
	}
	var listRes struct {
		Servers []mcpServerInfo `json:"servers"`
		Errors  []string        `json:"errors"`
	}
	if err := json.Unmarshal(raw, &listRes); err != nil || len(listRes.Servers) != 3 || len(listRes.Errors) != 0 {
		t.Fatalf("list response: %s (%v)", raw, err)
	}
	var docsInfo mcpServerInfo
	for _, srv := range listRes.Servers {
		if srv.Name == "docs" {
			docsInfo = srv
		}
	}
	if len(docsInfo.Headers) != 2 || docsInfo.Headers[0] != "Authorization" || docsInfo.Headers[1] != "X-Api-Key" {
		t.Fatalf("docs headers = %v, want [Authorization X-Api-Key]", docsInfo.Headers)
	}

	// 5. Toggle server off and back on.
	if _, err := s.host(t.Context(), p, "host.mcp.toggle", mitosis.JSON(map[string]any{"name": "sentry", "enabled": false})); err != nil {
		t.Fatalf("toggle off: %v", err)
	}
	raw, err = s.host(t.Context(), p, "host.mcp.list", mitosis.JSON(struct{}{}))
	if err != nil || json.Unmarshal(raw, &listRes) != nil {
		t.Fatalf("list after toggle: %s (%v)", raw, err)
	}
	for _, srv := range listRes.Servers {
		if srv.Name == "sentry" && srv.Enabled {
			t.Fatalf("expected sentry disabled after toggle")
		}
	}
	if _, err := s.host(t.Context(), p, "host.mcp.toggle", mitosis.JSON(map[string]any{"name": "sentry", "enabled": true})); err != nil {
		t.Fatalf("toggle on: %v", err)
	}

	// 6. Logout server (even with no credentials stored, succeeds cleanly).
	if _, err := s.host(t.Context(), p, "host.mcp.logout", mitosis.JSON(map[string]any{"name": "sentry"})); err != nil {
		t.Fatalf("logout: %v", err)
	}

	// 7. Remove server.
	if _, err := s.host(t.Context(), p, "host.mcp.remove", mitosis.JSON(map[string]any{"name": "docs"})); err != nil {
		t.Fatalf("remove docs: %v", err)
	}
	raw, err = s.host(t.Context(), p, "host.mcp.list", mitosis.JSON(struct{}{}))
	if err != nil || json.Unmarshal(raw, &listRes) != nil || len(listRes.Servers) != 2 {
		t.Fatalf("list after remove: %s (%v)", raw, err)
	}
}

// A password in a server's URL stays on its machine, as its header values do: a peer listing the
// servers reads it as xxxxx, in url and target alike.
func TestHostMCPListHidesAPasswordInTheURL(t *testing.T) {
	root := t.TempDir()
	agentDir := filepath.Join(root, "agent")
	t.Setenv(config.EnvAgentDir, agentDir)
	t.Setenv("ORB_STATE_HOME", filepath.Join(root, "state"))
	t.Setenv("ORB_MITOSIS_HOME", filepath.Join(root, "mitosis"))
	t.Setenv("ORB_OFFLINE", "1")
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
	if err := os.MkdirAll(agentDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agentDir, "mcp.json"), []byte(`{"mcpServers":{"basic":{"url":"https://user:s3cret@mcp.example.com/mcp"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s := New(t.Context(), state, "personal", "dev", b, nil, "")
	p := mitosis.Principal{PeerID: "orb:ed25519:x", Subject: mitosis.Subject{Kind: "controller"}}
	raw, err := s.host(t.Context(), p, "host.mcp.list", mitosis.JSON(struct{}{}))
	var list struct {
		Servers []mcpServerInfo `json:"servers"`
	}
	if err != nil || json.Unmarshal(raw, &list) != nil || len(list.Servers) != 1 {
		t.Fatalf("list: %s %v", raw, err)
	}
	const want = "https://user:xxxxx@mcp.example.com/mcp"
	if got := list.Servers[0]; strings.Contains(string(raw), "s3cret") || got.URL != want || got.Target != want {
		t.Fatalf("listed %s", raw)
	}
}

func TestHostSessionsDigestShortCircuit(t *testing.T) {
	root := t.TempDir()
	agentDir := filepath.Join(root, "agent")
	t.Setenv(config.EnvAgentDir, agentDir)
	t.Setenv("ORB_STATE_HOME", filepath.Join(root, "state"))
	t.Setenv("ORB_MITOSIS_HOME", filepath.Join(root, "mitosis"))
	t.Setenv("ORB_OFFLINE", "1")
	cwd, _ := json.Marshal(root)
	jsonl1 := filepath.Join(root, "s1.jsonl")
	if err := os.WriteFile(jsonl1, []byte(`{"type":"session","version":3,"id":"11111111-2222-4333-8444-555555555551","timestamp":"2026-09-27T10:00:00.000Z","cwd":`+string(cwd)+`}
{"type":"message","id":"a1b2c3d4","parentId":null,"timestamp":"2026-09-27T10:00:01.000Z","message":{"role":"user","content":"first session","timestamp":1790503201000}}
`), 0600); err != nil {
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
	if _, err := state.Sessions().OpenPath(t.Context(), jsonl1); err != nil {
		t.Fatal("import 1:", err)
	}
	s := New(t.Context(), state, "personal", "dev", b, nil, "")
	p := mitosis.Principal{PeerID: "orb:ed25519:x", Subject: mitosis.Subject{Kind: "controller"}}

	// First call: no digest -> full list + digest.
	raw1, err := s.host(t.Context(), p, "host.sessions", mitosis.JSON(struct{}{}))
	if err != nil {
		t.Fatalf("first host.sessions: %v", err)
	}
	var page1 struct {
		Digest    string            `json:"digest"`
		Unchanged bool              `json:"unchanged"`
		Items     []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(raw1, &page1); err != nil || page1.Digest == "" || page1.Unchanged || len(page1.Items) != 1 {
		t.Fatalf("unexpected first response: %s (%v)", raw1, err)
	}

	// Second call: same digest -> unchanged: true, tiny payload.
	raw2, err := s.host(t.Context(), p, "host.sessions", mitosis.JSON(map[string]string{"digest": page1.Digest}))
	if err != nil {
		t.Fatalf("second host.sessions: %v", err)
	}
	var page2 struct {
		Digest    string            `json:"digest"`
		Unchanged bool              `json:"unchanged"`
		Items     []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(raw2, &page2); err != nil || !page2.Unchanged || page2.Digest != page1.Digest || len(page2.Items) != 0 {
		t.Fatalf("expected unchanged short-circuit, got: %s (%v)", raw2, err)
	}
	t.Logf("host.sessions digest short-circuit: full=%dB -> unchanged=%dB", len(raw1), len(raw2))

	// Add a second session -> digest changes, full list returned.
	jsonl2 := filepath.Join(root, "s2.jsonl")
	if err := os.WriteFile(jsonl2, []byte(`{"type":"session","version":3,"id":"11111111-2222-4333-8444-555555555552","timestamp":"2026-09-27T10:05:00.000Z","cwd":`+string(cwd)+`}
{"type":"message","id":"b1b2c3d4","parentId":null,"timestamp":"2026-09-27T10:05:01.000Z","message":{"role":"user","content":"second session","timestamp":1790503501000}}
`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := state.Sessions().OpenPath(t.Context(), jsonl2); err != nil {
		t.Fatal("import 2:", err)
	}
	raw3, err := s.host(t.Context(), p, "host.sessions", mitosis.JSON(map[string]string{"digest": page1.Digest}))
	if err != nil {
		t.Fatalf("third host.sessions: %v", err)
	}
	var page3 struct {
		Digest    string            `json:"digest"`
		Unchanged bool              `json:"unchanged"`
		Items     []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(raw3, &page3); err != nil || page3.Unchanged || page3.Digest == "" || page3.Digest == page1.Digest || len(page3.Items) != 2 {
		t.Fatalf("expected updated full list after new session, got: %s (%v)", raw3, err)
	}
}
