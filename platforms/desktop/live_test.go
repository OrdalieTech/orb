package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/extensions"
	attach "github.com/OrdalieTech/orb/agent/mitosis"
	"github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/agent/tools"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/ai/providers/faux"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/internal/document"
	"github.com/OrdalieTech/orb/mitosis"
	"github.com/OrdalieTech/orb/mitosis/protocol"
	"github.com/OrdalieTech/orb/mitosis/view"
	"github.com/OrdalieTech/orb/plugins/activity"
	"github.com/OrdalieTech/orb/plugins/jobs"
	"github.com/OrdalieTech/orb/plugins/questions"
	"github.com/egoist/mygo/ui"
)

// waitingUI is the UI an Orb that a Mitosis started has: it shows nothing and answers no dialog, so
// a question waits for the app's reply.
type waitingUI struct{ extensions.NoopUI }

func (waitingUI) Select(ctx context.Context, _ string, _ []string, _ *extensions.DialogOptions) (string, bool, error) {
	<-ctx.Done()
	return "", false, ctx.Err()
}

func (waitingUI) Input(ctx context.Context, _ string, _ *string, _ *extensions.DialogOptions) (string, bool, error) {
	<-ctx.Done()
	return "", false, ctx.Err()
}

// liveLine is one line the view emitted (or, as app, one the desktop sent it), ms after the
// conversation began: what the web app replays.
type liveLine struct {
	At   int64           `json:"at"`
	View json.RawMessage `json:"view,omitempty"`
	App  json.RawMessage `json:"app,omitempty"`
}

// live is the desktop app attached to a real view in process, as `orb app` attaches it: a Mitosis
// in memory, one Orb on a faux model with the activity, jobs and questions plugins, the view over
// that Mitosis, and the desktop's Orb reading the view's lines and writing its intents.
type live struct {
	t        *testing.T
	a        *app
	o        *Orb
	view     *view.App
	provider *faux.Provider
	session  string
	cwd      string
	tt       *ui.Tester
	began    time.Time
	last     time.Time // the tester's clock follows the wall's: what the view stamps
	mu       sync.Mutex
	lines    []liveLine
	peers    *mitosis.Peers
	b        *mitosis.Mitosis
	ctx      context.Context
	w, h     float32
	opts     ui.TesterOptions
}

// newLive starts the stack, the faux model streaming at speed tokens a second (0 at once).
func newLive(t *testing.T, w, h float32, speed float64, opts ui.TesterOptions) *live {
	t.Helper()
	for _, name := range []string{"ORB_AGENT_DIR", "ORB_MITOSIS_HOME", "ORB_STATE_HOME"} {
		t.Setenv(name, t.TempDir())
	}
	t.Setenv("ORB_SKIP_VERSION_CHECK", "1")
	t.Setenv("TMPDIR", t.TempDir()) // the jobs plugin's logs and scripts go with the test
	ctx := t.Context()
	l := &live{t: t, cwd: t.TempDir(), began: time.Now()}
	b, err := mitosis.Open(&document.Memory{}, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	peers := mitosis.NewPeers(ctx, b)
	l.b = b
	l.provider, l.session = startOrb(t, ctx, b, l.cwd, speed)
	l.peers, l.ctx, l.w, l.h, l.opts = peers, ctx, w, h, opts
	l.attachApp()
	return l
}

// startOrb starts one Orb in cwd on a faux model with the activity, jobs and questions plugins,
// attached to the Mitosis b as `orb` attaches it, and says its model and its session.
func startOrb(t *testing.T, ctx context.Context, b *mitosis.Mitosis, cwd string, speed float64) (*faux.Provider, string) {
	t.Helper()
	manager, _ := session.InMemory(cwd)
	provider := faux.New(faux.Options{TokensPerSecond: speed})
	options := agent.AgentSessionOptions{CWD: cwd, AgentDir: t.TempDir(), SessionManager: manager, Model: provider.GetModel(), StreamFn: provider.StreamSimple}
	bash := func(cwd string) (engine.AgentTool, error) { return tools.NewBashTool(cwd, nil), nil }
	loader, err := agent.NewDefaultResourceLoader(agent.DefaultResourceLoaderOptions{CWD: cwd, AgentDir: options.AgentDir, NoContextFiles: true, NoThemes: true,
		ExtensionFactories: []extensions.Factory{activity.Extension(nil), jobs.Extension(bash), questions.Extension(questions.Draw{})}})
	if err != nil {
		t.Fatal(err)
	}
	if err := loader.Reload(ctx, nil); err != nil {
		t.Fatal(err)
	}
	options.ResourceLoader = loader
	// As the RPC server starts an Orb: the UI bound before the extensions start, so session_start
	// finds it (the activity plugin publishes only to a UI).
	options.DeferExtensionStart = true
	host, err := agent.NewAgentSessionRuntime(ctx, options)
	if err != nil {
		t.Fatal(err)
	}
	host.Session().BindExtensionUI(waitingUI{}, extensions.ModeRPC)
	if err := host.Session().BindExtensions(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { host.Dispose(context.Background()) })
	enrolled, token, err := b.Enroll("")
	if err != nil {
		t.Fatal(err)
	}
	at, err := attach.Attach(ctx, host, attach.Options{InstanceID: enrolled.ID, Store: &document.Memory{}, Authorize: b.Authorize})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = at.Close() })
	generation, err := b.Attach(enrolled.ID, token, protocol.NewID(), mitosis.NewLocal(at.Invoke))
	if err != nil {
		t.Fatal(err)
	}
	_ = at.SetGeneration(generation)
	return provider, host.Session().Manager().GetSessionID()
}

// pairDevice is another device named name, paired with this one and connected over a pipe, its
// Mitosis in memory as this one's: what it runs shows as that device's.
func (l *live) pairDevice(name string) *mitosis.Mitosis {
	t := l.t
	t.Helper()
	d, err := mitosis.Open(&document.Memory{}, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	d.SetName(name)
	if err := d.AddGrant(mitosis.FullGrant(l.b.PeerID())); err != nil {
		t.Fatal(err)
	}
	_ = l.b.SavePeer(d.PeerID(), "pipe")
	_ = d.SavePeer(l.b.PeerID(), "pipe")
	near, far := net.Pipe()
	served := make(chan error, 1)
	go func() { _, _, err := d.Connect(l.ctx, far, "", true); served <- err }()
	if _, _, err := l.b.Connect(l.ctx, near, d.PeerID(), false); err != nil {
		t.Fatalf("connect %s: %v", name, err)
	}
	if err := <-served; err != nil {
		t.Fatalf("connect %s: %v", name, err)
	}
	return d
}

// attachApp starts a view over the Mitosis and a desktop app over that view, as `orb app` and
// the window do; called again, it is the app opened anew on the same Orbs.
func (l *live) attachApp() {
	t := l.t
	o := testOrb(State{}, Home{}, nil)
	l.o = o
	l.view = view.New(l.ctx, view.Options{
		Call: func(ctx context.Context, method string, params, result any) error {
			raw, err := l.peers.Admin(ctx, method, mitosis.JSON(params))
			if err != nil || result == nil {
				return err
			}
			return json.Unmarshal(raw, result)
		},
		Name: device,
		Emit: func(m any) {
			line := mitosis.JSON(m)
			l.record(liveLine{View: line})
			o.heard(append(line, '\n'))
		},
	})
	// The desktop writes its intents to the view as to `orb app`'s standard input.
	r, wpipe, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = wpipe.Close() })
	app := l.view
	go func() {
		defer r.Close()
		lines := bufio.NewReaderSize(r, 64<<10)
		for {
			line, err := lines.ReadBytes('\n')
			if len(line) > 0 {
				l.record(liveLine{App: json.RawMessage(strings.TrimSpace(string(line)))})
				app.Do(line)
			}
			if err != nil {
				return
			}
		}
	}()
	l.o.in = wpipe
	l.a = testApp(t, l.o)
	l.a.navMode, l.a.onboardDismissed = "sidebar", true
	opts := l.opts
	opts.Now = time.Now()
	l.last = opts.Now
	l.tt = ui.NewTesterWith(l.a.view, l.w, l.h, opts)
	l.o.send("hello", "budget", 4)
	l.o.send("visible", "on", true)
}

func (l *live) record(line liveLine) {
	l.mu.Lock()
	defer l.mu.Unlock()
	line.At = time.Since(l.began).Milliseconds()
	l.lines = append(l.lines, line)
}

// frame draws the app once, what the view sent applied, the tester's clock where the wall's is.
func (l *live) frame() {
	drain(l.o)
	now := time.Now()
	if d := now.Sub(l.last); d > 0 {
		l.tt.Advance(d)
		l.last = now
	}
	l.tt.Frame()
}

// until draws the app until ok holds, as the wall's time goes.
func (l *live) until(what string, ok func() bool) {
	l.t.Helper()
	for end := time.Now().Add(30 * time.Second); !ok(); {
		if time.Now().After(end) {
			l.t.Fatalf("never %s: %q", what, l.tt.Texts())
		}
		l.frame()
		time.Sleep(15 * time.Millisecond)
	}
	l.frame()
}

// settle draws the app for d of wall time.
func (l *live) settle(d time.Duration) {
	for end := time.Now().Add(d); time.Now().Before(end); {
		l.frame()
		time.Sleep(15 * time.Millisecond)
	}
}

// open opens the Orb's conversation as Home's row would, and waits until it shows.
func (l *live) open() string { return l.openSession(l.session) }

// entry is the Home entry of session, as the view last listed it.
func (l *live) entry(session string) (Entry, bool) {
	for _, e := range l.o.home.Entries {
		if strings.Contains(e.Key, session) {
			return e, true
		}
	}
	return Entry{}, false
}

// openSession opens a session's conversation as Home's row would, and waits until it shows.
func (l *live) openSession(session string) string {
	l.t.Helper()
	l.until("the Orb on Home", func() bool { _, ok := l.entry(session); return ok })
	e, _ := l.entry(session)
	l.a.open(e.Key)
	l.until("the conversation open", func() bool {
		e, _ := l.entry(session)
		t := l.o.tab(l.a.tab)
		return e.Tab != "" && l.a.tab == e.Tab && t != nil && t.Loaded
	})
	return l.a.tab
}

// save writes what the view emitted to dir/name.jsonl.
func (l *live) save(dir, name string) {
	if dir == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		l.t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name+".jsonl"))
	if err != nil {
		l.t.Fatal(err)
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	for _, line := range l.lines {
		_ = enc.Encode(line)
	}
}

// say types text into the composer and sends it with mods (0 sends or steers, cmd queues).
func (l *live) say(text string, mods ui.Modifiers) {
	l.t.Helper()
	for _, hint := range []string{"Message, or / for commands", "Steer the run, or ⌘⏎ to queue for its end"} {
		if l.tt.Focus(hint) == nil {
			l.tt.Type(text)
			l.tt.Key(mods, ui.KeyEnter)
			l.frame()
			return
		}
	}
	l.t.Fatalf("no composer to type %q in: %q", text, l.tt.Texts())
}

// openSteps opens the step list of the work line whose sentence starts with lead.
func (l *live) openSteps(lead string) {
	l.t.Helper()
	for _, txt := range l.tt.Texts() {
		if strings.HasPrefix(txt, lead) {
			if r, ok := l.tt.Find(txt); ok {
				l.tt.ClickCount(ui.Point{X: r.X + 20, Y: r.Y + r.H/2}, 1)
				l.settle(400 * time.Millisecond)
				return
			}
		}
	}
	l.t.Fatalf("no work line %q: %q", lead, l.tt.Texts())
}

// shot saves what shows now in light and dark, at 2x, as dir/name-light.png and name-dark.png.
func (l *live) shot(dir, name string) {
	if dir == "" {
		return
	}
	l.tt.SetScale(2)
	for _, dark := range []bool{false, true} {
		l.tt.SetDark(dark)
		l.a.bump()
		l.frame()
		l.frame()
		theme := "light"
		if dark {
			theme = "dark"
		}
		savePNG(l.t, filepath.Join(dir, name+"-"+theme+".png"), l.tt.Image())
	}
	l.tt.SetDark(false)
	l.tt.SetScale(1)
	l.a.bump()
	l.frame()
}

// tab is the conversation open now, as the view last said it.
func (l *live) tab() *Tab { return l.o.tab(l.a.tab) }

// gapAboveDock is the blank between the log's last line drawn and the top of the dock (the first
// of the process list, the pill, the queued rows and the composer that shows).
func (l *live) gapAboveDock(lastLine string) float32 {
	l.t.Helper()
	last, ok := l.tt.Find(lastLine)
	if !ok {
		l.t.Fatalf("no %q on screen: %q", lastLine, l.tt.Texts())
	}
	top := float32(1e9)
	for _, label := range []string{"作業中", "待機", "queued", "steering", "Message, or / for commands", "Steer the run, or ⌘⏎ to queue for its end"} {
		if r, ok := l.tt.Find(label); ok && r.Y > last.Y {
			top = min(top, r.Y)
		}
	}
	return top - (last.Y + last.H)
}

func step(content ...any) faux.ResponseStep {
	var blocks ai.AssistantContent
	tools := false
	for _, c := range content {
		switch c := c.(type) {
		case string:
			blocks = append(blocks, faux.Text(c))
		case *ai.ToolCall:
			blocks = append(blocks, c)
			tools = true
		case *ai.ThinkingContent:
			blocks = append(blocks, c)
		}
	}
	if tools {
		return faux.AssistantMessage(blocks, faux.AssistantMessageOptions{StopReason: ai.StopReasonToolUse})
	}
	return faux.AssistantMessage(blocks)
}

func bash(command string) *ai.ToolCall {
	return faux.ToolCall("bash", map[string]any{"command": command})
}

func background(command string) *ai.ToolCall {
	return faux.ToolCall("bash", map[string]any{"command": command, "run_in_background": true})
}

const liveAnswer = `## How the token bucket works

The bucket packs **the tokens left** and **the last refill** into one 64-bit word, so taking a token is a single compare-and-swap and never takes a lock.

- Each call reads the word, refills by the time elapsed, and tries to swap the new word in.
- A lost race retries with the word it read; nothing waits.
- Refill happens on read, so an idle bucket costs nothing.

` + "```go" + `
func (b *Bucket) tryConsume(n uint32) bool {
	for {
		old := b.state.Load()
		tokens, at := unpack(old)
		tokens = refill(tokens, at, b.rate, b.burst)
		if tokens < n {
			return false
		}
		if b.state.CompareAndSwap(old, pack(tokens-n, now())) {
			return true
		}
	}
}
` + "```" + `

| | before | after |
|---|---|---|
| p99 at 64 goroutines | 4.82 ms | 0.19 ms |
| allocations per call | 2 | 0 |

The only cost is that the burst size is capped at 2^32 tokens, far above any real limit.`

// liveCost is the follow-up's answer, a numbered list and a line of code.
const liveCost = `The cost is in the edges, not the hot path.

1. **Burst is capped at 2^32 tokens.** The count and the timestamp share one word, so each gets 32 bits.
2. **Time is kept in milliseconds.** A rate above 1000 tokens a second refills in steps rather than smoothly, which no caller has noticed.
3. **Clock jumps.** A wall clock set back would starve the bucket until it caught up, so the bucket reads the monotonic clock.

` + "```go" + `
func now() uint32 { return uint32(time.Since(epoch) / time.Millisecond) }
` + "```" + `

None of this shows in the benchmarks. The 32-bit stamp wraps after 49 days, and the refill reads a smaller stamp as a wrap.`

// liveBuild is an answer taller than the window.
const liveBuild = `The build is green: every package compiled and the 214 unit tests pass.

| package | time |
|---|---|
| api | 1.2 s |
| auth | 0.8 s |
| billing | 2.4 s |
| limiter | 0.6 s |
| mail | 0.9 s |
| search | 3.1 s |
| storage | 1.7 s |
| web | 2.2 s |

- No new warnings since yesterday.
- The binary is 18.4 MB, 0.2 MB smaller than the last release.
- The slowest package is search, which builds its index fixtures first.`

// liveDirs are where the live conversations save what the view said and what showed, when
// ORB_LIVE=1 runs them: ORB_LIVE_LINES and ORB_LIVE_SHOTS.
func liveDirs(t *testing.T) (lines, shots string) {
	if os.Getenv("ORB_LIVE") != "1" {
		t.Skip("set ORB_LIVE=1 to hold real conversations with the app")
	}
	return os.Getenv("ORB_LIVE_LINES"), os.Getenv("ORB_LIVE_SHOTS")
}

// A plain question, answered in markdown streamed at a model's pace. The answer outgrows the window
// as the log follows it, so once it ends the chip offers its start, and a click brings it back. The
// follow-up's answer is read from the conversation's start, scrolled up mid-stream: it ends below,
// and the chip brings it.
func TestLiveQuestionAndAnswer(t *testing.T) {
	linesDir, shots := liveDirs(t)
	l := newLive(t, 1280, 800, 70, ui.TesterOptions{})
	l.provider.SetResponses([]faux.ResponseStep{step(liveAnswer), step(liveCost)})
	l.open()
	l.say("How does the token bucket in limiter.go work, and what did it buy us?", 0)
	l.until("it writes", func() bool { return l.tt.HasExactText("writing") })
	l.settle(1500 * time.Millisecond)
	l.shot(shots, "qa-writing")
	l.until("the answer ends", func() bool { return l.tab() != nil && !l.tab().Busy })
	l.settle(300 * time.Millisecond)
	l.shot(shots, "qa-chip")
	if err := l.tt.Click("New message"); err != nil {
		t.Fatalf("no chip once the answer outgrew the window: %v", err)
	}
	l.settle(500 * time.Millisecond)
	l.shot(shots, "qa-answer")

	l.say("And what does it cost us?", 0)
	l.until("the follow-up's answer grows", func() bool { return l.tt.HasText("Clock jumps.") })
	for range 10 {
		l.tt.Scroll(ui.Point{X: 800, Y: 300}, 0, -2000)
	}
	l.settle(300 * time.Millisecond)
	l.shot(shots, "qa-scrolled-up-writing")
	l.until("it ends below", func() bool { return !l.tab().Busy && l.tt.HasExactText("↓ New message") })
	l.settle(300 * time.Millisecond)
	l.shot(shots, "qa-ended-scrolled-up")
	if err := l.tt.Click("New message"); err != nil {
		t.Fatalf("no chip for the answer that ended below: %v", err)
	}
	l.settle(500 * time.Millisecond)
	l.shot(shots, "qa-new-message")
	l.save(linesDir, "qa")
}

// A coding turn: reads, a failing check, an edit, the check passing, the answer; the step list
// opened.
func TestLiveCodingTurn(t *testing.T) {
	linesDir, shots := liveDirs(t)
	l := newLive(t, 1280, 800, 60, ui.TesterOptions{})
	_ = os.WriteFile(filepath.Join(l.cwd, "limit.conf"), []byte("burst=64\nrate=10\n"), 0o644)
	_ = os.WriteFile(filepath.Join(l.cwd, "check.sh"), []byte("#!/bin/sh\nsleep 1\ngrep -q 'rate=20' limit.conf && echo 'ok: rate is 20' || { echo 'FAIL: rate is 10, want 20'; exit 1; }\n"), 0o755)
	l.provider.SetResponses([]faux.ResponseStep{
		step("I'll read the config and the check first.", faux.ToolCall("read", map[string]any{"path": "limit.conf"}), faux.ToolCall("read", map[string]any{"path": "check.sh"})),
		step(bash("sh check.sh")),
		step("The check wants a rate of 20; updating the config.", faux.ToolCall("edit", map[string]any{"path": "limit.conf", "edits": []any{map[string]any{"oldText": "rate=10", "newText": "rate=20"}}})),
		step(bash("sh check.sh")),
		step("Raised the rate to 20 in `limit.conf`; the check passes now. The burst stays at 64, which the check doesn't constrain."),
	})
	l.open()
	l.say("Make check.sh pass without touching the script.", 0)
	l.until("the failing check runs", func() bool { return l.tt.HasText("sh check.sh") })
	l.shot(shots, "coding-running")
	l.until("the answer", func() bool { return l.tab() != nil && !l.tab().Busy })
	l.settle(400 * time.Millisecond)
	l.shot(shots, "coding-done")
	l.openSteps("Edited")
	l.shot(shots, "coding-steps")
	l.save(linesDir, "coding")
}

// A long run: three checks at once, one as a background job; the run answers while the job goes
// on, and the job's end starts a turn of its own. The window narrows and widens on the way, and
// Usage opens.
func TestLiveLongRunWithABackgroundJob(t *testing.T) {
	linesDir, shots := liveDirs(t)
	l := newLive(t, 1280, 800, 60, ui.TesterOptions{})
	l.provider.SetResponses([]faux.ResponseStep{
		step("Running lint and the unit tests now, and the e2e suite in the background.",
			bash("sleep 2; echo 'lint: 0 problems'"), bash("sleep 3; echo 'unit: 214 passed'"), background("sleep 9; echo 'e2e: 38 passed'")),
		step("Lint is clean and the 214 unit tests pass. The e2e suite is still running in the background; I'll tell you when it ends."),
		step("The e2e suite finished: 38 passed. Everything is green, so the branch is ready to merge."),
	})
	l.open()
	l.say("Run lint, the unit tests and the e2e suite before I merge.", 0)
	l.until("the checks run", func() bool { return l.tt.HasText("running sleep") })
	l.settle(700 * time.Millisecond)
	l.shot(shots, "long-run")
	l.tt.Resize(640, 480)
	l.a.bump()
	l.settle(300 * time.Millisecond)
	l.shot(shots, "long-run-640")
	l.tt.Resize(2560, 1440)
	l.a.bump()
	l.settle(300 * time.Millisecond)
	l.shot(shots, "long-run-2560")
	l.tt.Resize(1280, 800)
	l.a.bump()
	l.until("it answers with the job still going", func() bool {
		return l.tt.HasText("I'll tell you when it ends") && l.tab() != nil && !l.tab().Streaming && len(l.tab().Processes) > 0
	})
	l.settle(500 * time.Millisecond)
	l.shot(shots, "answered-job-running")
	l.until("the job's end reported and answered", func() bool {
		return l.tt.HasText("The e2e suite finished") && l.tab() != nil && !l.tab().Busy
	})
	l.settle(2 * time.Second)
	l.shot(shots, "job-done")
	l.a.openUsage()
	l.settle(500 * time.Millisecond)
	l.shot(shots, "usage")
	l.save(linesDir, "long-run")
}

// Mid-run, a follow-up is queued (⏎) and a steer sent (⌘⏎): both wait over the composer, the steer
// lands after the step under way, the follow-up once the run ends.
func TestLiveQueueAndSteer(t *testing.T) {
	linesDir, shots := liveDirs(t)
	l := newLive(t, 1280, 800, 60, ui.TesterOptions{})
	l.provider.SetResponses([]faux.ResponseStep{
		step("Starting the migration on the default database.", bash("sleep 5; echo 'migrated 12 tables'")),
		step("Switching to staging as you asked.", bash("sleep 2; echo 'staging: migrated 12 tables'")),
		step("Done: the 12 tables are migrated on staging."),
		step("Added the migration to the changelog under 0.36."),
	})
	l.open()
	l.say("Run the migration.", 0)
	l.until("the migration runs", func() bool { return l.tt.HasText("running sleep 5") })
	l.say("Then add it to the changelog.", cmd)
	l.say("Use the staging database, not the default one.", 0)
	l.until("both wait over the composer", func() bool {
		return l.tt.HasExactText("queued") && l.tt.HasExactText("steering")
	})
	l.shot(shots, "queued-and-steering")
	l.until("the steer lands", func() bool { return !l.tt.HasExactText("steering") })
	l.settle(300 * time.Millisecond)
	l.shot(shots, "steer-landed")
	l.until("the follow-up answered", func() bool {
		return l.tt.HasText("Added the migration to the changelog") && l.tab() != nil && !l.tab().Busy
	})
	l.settle(500 * time.Millisecond)
	l.shot(shots, "queue-done")
	l.save(linesDir, "queue-steer")
}

// The agent asks a question; the takeover shows it, a choice answers, the run goes on.
func TestLiveQuestion(t *testing.T) {
	linesDir, shots := liveDirs(t)
	l := newLive(t, 1280, 800, 60, ui.TesterOptions{})
	l.provider.SetResponses([]faux.ResponseStep{
		step("Two databases match; I need to know which one first.", faux.ToolCall(questions.ToolName, map[string]any{"questions": []any{map[string]any{
			"id": "db", "question": "Which database should I migrate first?", "header": "Database",
			"options": []any{map[string]any{"label": "staging", "description": "the copy refreshed nightly"}, map[string]any{"label": "production"}},
		}}})),
		step("Migrating staging first, as you chose; production waits for your go."),
	})
	l.open()
	l.say("Migrate the invoices table.", 0)
	l.until("the question", func() bool { return l.tab() != nil && l.tab().Ask != nil })
	l.settle(600 * time.Millisecond)
	l.shot(shots, "question")
	if err := l.tt.Click("staging"); err != nil {
		l.t.Fatalf("choose: %v (%q)", err, l.tt.Texts())
	}
	l.until("answered", func() bool { return l.tt.HasText("Migrating staging first") && !l.tab().Busy })
	l.settle(400 * time.Millisecond)
	l.shot(shots, "question-answered")
	l.save(linesDir, "question")
}

// A conversation longer than the 80 messages a conversation opens with: opened anew, it starts at
// its last turns, and earlier messages loads the rest without moving what shows.
func TestLiveEarlierMessages(t *testing.T) {
	linesDir, shots := liveDirs(t)
	l := newLive(t, 1280, 800, 0, ui.TesterOptions{})
	const turns = 44
	var steps []faux.ResponseStep
	for i := range turns {
		steps = append(steps, step(fmt.Sprintf("Answer %d: the limiter keeps one bucket per tenant, refilled on read, so a quiet tenant costs nothing until it calls again.", i+1)))
	}
	l.provider.SetResponses(steps)
	l.open()
	for i := range turns {
		l.say(fmt.Sprintf("Question %d about the limiter?", i+1), 0)
		l.until("the answer", func() bool { return l.tt.HasText(fmt.Sprintf("Answer %d:", i+1)) && !l.tab().Busy })
	}
	// The app opened anew on the same Orb.
	l.attachApp()
	l.open()
	l.until("it starts at its last turns", func() bool { return l.tab().Earlier })
	for range 30 {
		l.tt.Scroll(ui.Point{X: 800, Y: 400}, 0, -2000)
	}
	l.settle(300 * time.Millisecond)
	l.shot(shots, "earlier-control")
	if err := l.tt.Click("earlier messages"); err != nil {
		l.t.Fatalf("earlier messages: %v (%q)", err, l.tt.Texts())
	}
	l.until("older turns came", func() bool { return l.tt.HasText("Question 1 about the limiter?") || !l.tab().Earlier })
	l.settle(400 * time.Millisecond)
	l.shot(shots, "earlier-loaded")
	l.save(linesDir, "earlier")
}

// stopped is what a real provider answers when asked once the run was stopped: aborted (the faux
// one would say it has nothing queued).
var stopped = faux.Factory(func(ctx context.Context, _ ai.Context, _ *ai.StreamOptions, _ faux.State, _ *ai.Model) (*ai.AssistantMessage, error) {
	if ctx.Err() == nil {
		return nil, fmt.Errorf("asked again with the run not stopped")
	}
	msg := "aborted"
	return &ai.AssistantMessage{StopReason: ai.StopReasonAborted, ErrorMessage: &msg}, nil
})

// esc stops a run under way, as the pill's cap says, well before its command would end.
func TestLiveStop(t *testing.T) {
	linesDir, shots := liveDirs(t)
	l := newLive(t, 1280, 800, 60, ui.TesterOptions{})
	l.provider.SetResponses([]faux.ResponseStep{step("Building the release.", bash("sleep 30; echo built")), stopped})
	l.open()
	l.say("Build the release.", 0)
	l.until("the build runs", func() bool { return l.tt.HasText("running sleep 30") })
	l.settle(500 * time.Millisecond)
	l.shot(shots, "stopping")
	l.stop()
	l.settle(500 * time.Millisecond)
	l.shot(shots, "stopped")
	l.save(linesDir, "stop")
}

// stop presses esc and waits for the run to stop, failing when it takes as long as a command.
func (l *live) stop() {
	l.t.Helper()
	pressed := time.Now()
	l.tt.Key(0, ui.KeyEscape)
	l.until("it stops", func() bool { return l.tab() != nil && !l.tab().Busy })
	if d := time.Since(pressed); d > 5*time.Second {
		l.t.Fatalf("esc took %v to stop the run", d)
	}
}

// count is how many of the drawn texts are exactly text.
func (l *live) count(text string) int {
	n := 0
	for _, s := range l.tt.Texts() {
		if s == text {
			n++
		}
	}
	return n
}

// The invariants a real conversation keeps, on the real stack and fast enough for every run: the
// pill says the step in the present, the log's last line sits right above the dock with no empty
// band, a queued message stays over the composer until it lands in the log and then leaves it, a
// run that ends while the log is scrolled up brings the new message chip, and esc stops a run.
func TestLiveConversationKeepsItsShape(t *testing.T) {
	shots := ""
	if os.Getenv("ORB_LIVE") == "1" {
		shots = os.Getenv("ORB_LIVE_SHOTS")
	}
	l := newLive(t, 1280, 800, 400, ui.TesterOptions{})
	l.provider.SetResponses([]faux.ResponseStep{
		step("Checking the build first.", bash("sleep 1; echo 'build ok'")),
		step(liveBuild),
		step("Added it to the changelog."),
		step(liveAnswer),
		step("Building the release.", bash("sleep 30; echo built")),
		stopped,
	})
	l.open()
	// The faux model reads no plan windows and costs nothing: the composer shows neither orbits
	// nor a spend, and never another provider's plan.
	if u := l.a.planFor(l.tab()); u != nil || slices.ContainsFunc(l.tt.Texts(), func(s string) bool { return strings.HasPrefix(s, "$") }) {
		t.Fatalf("the faux model's composer shows a plan or a spend: %+v %q", u, l.tt.Texts())
	}
	l.say("Check the build.", 0)
	l.until("the pill names the step in the present", func() bool { return l.tt.HasExactText("running sleep 1; echo 'build ok'") })
	if gap := l.gapAboveDock("Checking the build first."); gap < 0 || gap > 60 {
		t.Fatalf("a %.0fpx band between the log and the pill", gap)
	}

	const queued = "Then add it to the changelog."
	l.say(queued, cmd)
	l.until("the message waits over the composer", func() bool { return l.tt.HasExactText("queued") })
	if gap := l.gapAboveDock("Checking the build first."); gap < 0 || gap > 60 {
		t.Fatalf("a %.0fpx band between the log and the dock with a queued row", gap)
	}
	l.until("the queued message lands and leaves the dock", func() bool {
		waiting, shown := l.tt.HasExactText("queued"), l.count(queued)
		if !waiting && shown == 0 {
			t.Fatalf("the queued row left before its message landed: %q", l.tt.Texts())
		}
		return !waiting && shown == 1 && l.tt.HasText("Added it to the changelog.") && !l.tab().Busy
	})

	const asked = "How does the token bucket work?"
	l.say(asked, 0)
	l.until("it writes", func() bool { return l.tt.HasExactText("writing") })
	// Back up to the conversation's start, the answer's start well below the window.
	for range 10 {
		l.tt.Scroll(ui.Point{X: 800, Y: 300}, 0, -2000)
	}
	l.frame()
	const top = "Checking the build first."
	held, ok := l.tt.Find(top)
	if !ok {
		t.Fatalf("scrolled up, the conversation's start is not on screen: %q", l.tt.Texts())
	}
	l.until("the answer ends while scrolled up", func() bool { return !l.tab().Busy })
	l.until("the new message chip", func() bool { return l.tt.HasExactText("↓ New message") })
	if at, ok := l.tt.Find(top); !ok || at.Y != held.Y {
		t.Fatalf("the log moved under the person while the answer ended: %v then %v", held, at)
	}
	l.shot(shots, "shape-chip")

	l.say("Build the release.", 0)
	l.until("the build runs", func() bool { return l.tt.HasExactText("running sleep 30; echo built") })
	l.stop()
}

// The sidebar's one-line rows on the real stack: a run under way, a question, a failure, an
// answer given out of sight, a long title, and a conversation on another device, each its own
// Orb, the last on a paired device.
func TestLiveSidebarOneLine(t *testing.T) {
	linesDir, shots := liveDirs(t)
	l := newLive(t, 1280, 800, 60, ui.TesterOptions{})
	working, wSession := startOrb(t, l.ctx, l.b, t.TempDir(), 60)
	asking, aSession := startOrb(t, l.ctx, l.b, t.TempDir(), 60)
	failing, fSession := startOrb(t, l.ctx, l.b, t.TempDir(), 60)
	long, lSession := startOrb(t, l.ctx, l.b, t.TempDir(), 0)
	mac := l.pairDevice("MacBook Pro")
	there, pSession := startOrb(t, l.ctx, mac, t.TempDir(), 0)

	long.SetResponses([]faux.ResponseStep{step("Raised the rate to 20 in `limit.conf`; the check passes and the burst stays at 64.")})
	l.openSession(lSession)
	l.say("Make check.sh pass without touching the script, and keep the burst at sixty-four tokens", 0)
	l.until("the long one answers", func() bool { return l.tt.HasText("the check passes") && !l.tab().Busy })

	there.SetResponses([]faux.ResponseStep{step("The site builds in 41 s; nothing to fix.")})
	l.openSession(pSession)
	l.say("Check the site build.", 0)
	l.until("the MacBook answers", func() bool { return l.tt.HasText("nothing to fix") && !l.tab().Busy })

	failing.SetResponses([]faux.ResponseStep{faux.Factory(func(context.Context, ai.Context, *ai.StreamOptions, faux.State, *ai.Model) (*ai.AssistantMessage, error) {
		return nil, fmt.Errorf("401 invalid api key")
	})})
	l.openSession(fSession)
	l.say("Deploy to staging.", 0)
	l.until("the run fails", func() bool { e, _ := l.entry(fSession); return e.State == "failed" })

	asking.SetResponses([]faux.ResponseStep{
		step("Two databases match.", faux.ToolCall(questions.ToolName, map[string]any{"questions": []any{map[string]any{
			"id": "db", "question": "Which database should I migrate first?", "header": "Database",
			"options": []any{map[string]any{"label": "staging"}, map[string]any{"label": "production"}},
		}}})),
		step("Migrating staging first."),
	})
	l.openSession(aSession)
	l.say("Migrate the invoices table.", 0)
	l.until("it asks", func() bool { e, _ := l.entry(aSession); return e.Asks || e.State == "asking" })
	l.tt.Key(0, ui.KeyEscape) // later: the question waits in its row

	working.SetResponses([]faux.ResponseStep{step("Building the release.", bash("sleep 60; echo built")), stopped})
	l.openSession(wSession)
	l.say("Build the release.", 0)
	l.until("it runs", func() bool { e, _ := l.entry(wSession); return e.State == "working" && e.Detail != "" })

	// The first answers while another conversation shows: it is unread.
	l.provider.SetResponses([]faux.ResponseStep{step("The limiter keeps one bucket per tenant, refilled on read; a quiet tenant costs nothing until it calls again.")})
	l.open()
	l.say("Summarize the limiter change.", 0)
	l.openSession(lSession)
	l.until("the answer given out of sight", func() bool { e, _ := l.entry(l.session); return e.Unread > 0 })
	l.settle(500 * time.Millisecond)

	for _, want := range []string{"MacBook Pro", "now", "Failed: 401 · invalid api key", "Which database should I migrate first?", "running sleep 60; echo built"} {
		if !l.tt.HasText(want) {
			t.Errorf("the sidebar does not say %q: %q", want, l.tt.Texts())
		}
	}
	if len(newAnswers(l.tt)) == 0 {
		t.Errorf("no unread dot: %q", l.tt.Texts())
	}
	l.shot(shots, "one-line-live")
	_ = l.tt.Hover("Check the site build")
	l.settle(300 * time.Millisecond)
	l.shot(shots, "one-line-live-hover")
	l.save(linesDir, "one-line")
}
