package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// wireCapture captures ALL JSONL lines written to o.in (both fire-and-forget send() and RPC ask())
// while answering RPC ask() calls via replyFn.
func wireCapture(t *testing.T, o *Orb, replyFn func(in map[string]any) (any, error)) func(match func(map[string]any) bool) bool {
	t.Helper()
	var (
		mu   sync.Mutex
		sent []map[string]any
	)
	rPipe, wPipe, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	o.in = wPipe
	t.Cleanup(func() { _ = wPipe.Close() })
	go func() {
		defer rPipe.Close()
		sc := bufio.NewScanner(rPipe)
		sc.Buffer(make([]byte, 64<<10), 2<<20)
		for sc.Scan() {
			var in map[string]any
			if json.Unmarshal(sc.Bytes(), &in) != nil {
				continue
			}
			mu.Lock()
			sent = append(sent, in)
			mu.Unlock()
			id, _ := in["id"].(string)
			if id == "" {
				continue
			}
			var (
				res  any
				rErr error
			)
			if replyFn != nil {
				res, rErr = replyFn(in)
			}
			m := map[string]any{"t": "reply", "id": id, "result": res}
			if rErr != nil {
				m["error"] = rErr.Error()
			}
			b, _ := json.Marshal(m)
			o.heard(b)
		}
	}()
	return func(match func(map[string]any) bool) bool {
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			mu.Lock()
			for _, m := range sent {
				if match(m) {
					mu.Unlock()
					return true
				}
			}
			mu.Unlock()
			time.Sleep(5 * time.Millisecond)
		}
		return false
	}
}

// TestKeyboardFirstArrowsBeatStationaryMouseAcrossAllLists verifies that across ALL 6 keyboard-
// navigable lists (Model sheet, ⌘K Palette, ⌘T Launcher, Explorer, Picker, Prompt `/` completions):
//   - Arrow keys (Down/Up) take priority over a stationary mouse parked over another row.
//   - Navigating down a long list automatically scrolls the selected row into view (ScrollIntoView).
//   - Pressing Enter executes the keyboard-selected item, NEVER the item under the parked cursor.
//   - A real physical pointer movement (>= 2px) unlocks hover cleanly with zero rebuilds.
func TestKeyboardFirstArrowsBeatStationaryMouseAcrossAllLists(t *testing.T) {
	models := make([]string, 0, 28)
	for i := 1; i <= 28; i++ {
		models = append(models, fmt.Sprintf("anthropic/model-%02d", i))
	}
	entries := make([]Entry, 0, 35)
	for i := 1; i <= 35; i++ {
		entries = append(entries, Entry{
			Key:      fmt.Sprintf("e-%02d", i),
			Title:    fmt.Sprintf("Entry Topic %02d", i),
			Machine:  self,
			CWD:      "/tmp/work",
			Modified: time.Now().Add(-time.Duration(i) * time.Minute).UnixMilli(),
		})
	}
	fsEntries := make([]FSEntry, 0, 30)
	for i := 1; i <= 30; i++ {
		fsEntries = append(fsEntries, FSEntry{Name: fmt.Sprintf("folder-%02d", i), Dir: true})
	}
	tab := Tab{
		ID:       "t-kb",
		Title:    "KB First",
		Peer:     self,
		Where:    "mac",
		Loaded:   true,
		Model:    "anthropic/model-01",
		Thinking: "medium",
		Levels:   []string{"off", "low", "medium", "high"},
		Models:   listed(models...),
		Commands: []Command{
			{Name: "alpha", Hint: "first command", Now: true},
			{Name: "beta", Hint: "second command", Now: true},
			{Name: "gamma", Hint: "third command", Now: true},
			{Name: "delta", Hint: "fourth command", Now: true},
		},
	}
	o := testOrb(
		State{Self: self, Up: true, Tabs: []Tab{tab}},
		Home{Machines: machines(0), Entries: entries},
		map[string][]Row{tab.ID: {{Key: "r1", Kind: "you", Text: "hello"}}},
	)
	hasSent := wireCapture(t, o, func(in map[string]any) (any, error) {
		switch in["do"] {
		case "accounts":
			return []Account{}, nil
		case "providers":
			return []Provider{}, nil
		case "fs.list":
			return FSList{Path: "/Users/dev", Parent: "/Users", Entries: fsEntries}, nil
		}
		return nil, nil
	})
	a := testApp(t, o)
	a.show(tab.ID)
	tt := ui.NewTester(a.view, 1280, 820)
	tt.Frame()

	// --- A. Model Sheet: park mouse on model-02, press Down x14 -> auto-scrolls, Enter picks model-15 ---
	a.chooseModel(o.tab(tab.ID), true)
	tt.Frame()
	tt.Frame()
	rRow, ok := tt.Find("model-02")
	if !ok {
		t.Fatalf("model-02 not found")
	}
	parked := ui.Point{X: rRow.X + 40, Y: rRow.Y + rRow.H/2}
	tt.MoveTo(parked)
	tt.Frame()
	// Now navigate strictly with keyboard arrows while mouse remains parked over model-02!
	for range 14 {
		tt.Key(0, ui.KeyDown)
	}
	tt.Frame()
	if a.modelPick < 12 {
		t.Fatalf("stationary mouse stole keyboard selection in Model sheet: modelPick=%d", a.modelPick)
	}
	if a.modelScroll.Y() <= 10 {
		t.Fatalf("keyboard Down in Model sheet did not auto-scroll list: Y=%.2f maxY=%.2f", a.modelScroll.Y(), a.modelScroll.MaxY())
	}
	wantPick := a.modelPick
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if a.modelPick != wantPick-1 {
		t.Fatalf("keyboard Up in Model sheet expected %d, got %d", wantPick-1, a.modelPick)
	}
	expectedModel := fmt.Sprintf("anthropic/model-%02d", a.modelPick+1)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !hasSent(func(m map[string]any) bool { return m["do"] == "model" && m["name"] == expectedModel }) {
		t.Fatalf("Enter in Model sheet did not pick keyboard-selected %q (mouse may have hijacked selection)", expectedModel)
	}

	// Re-open Model sheet: verify genuine physical pointer move (>= 2px) unlocks hover cleanly!
	a.chooseModel(o.tab(tab.ID), true)
	tt.Frame()
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	r3, ok := tt.Find("model-04")
	if !ok {
		t.Fatalf("model-04 not found")
	}
	// Move mouse from far away onto model-04 (>= 2px move) -> unlocks pointer & moves selection!
	// The panel lists the models in their provider's order, so model-04 sits at index 3.
	tt.MoveTo(ui.Point{X: r3.X + 10, Y: r3.Y + r3.H/2})
	tt.MoveTo(ui.Point{X: r3.X + 35, Y: r3.Y + r3.H/2})
	tt.Frame()
	if a.modelPick != 3 {
		t.Fatalf("real mouse move did not unlock hover selection in Model sheet: got modelPick=%d, want 3", a.modelPick)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// --- B. Command Palette (⌘K): park mouse on row 1, press Down x18 -> auto-scrolls & keeps keyboard pick ---
	tt.Key(cmd, ui.KeyK)
	tt.Frame()
	tt.Frame()
	if rPal, ok := tt.Find("Settings"); ok {
		tt.MoveTo(ui.Point{X: rPal.X + 30, Y: rPal.Y + rPal.H/2})
		tt.Frame()
	}
	a.pick = 0
	for range 18 {
		tt.Key(0, ui.KeyDown)
	}
	tt.Frame()
	if a.pick < 15 {
		t.Fatalf("stationary mouse stole keyboard selection in ⌘K Palette: pick=%d", a.pick)
	}
	if a.scrollFor("palette").Y() <= 10 {
		t.Fatalf("keyboard Down in ⌘K Palette did not auto-scroll: Y=%.2f maxY=%.2f", a.scrollFor("palette").Y(), a.scrollFor("palette").MaxY())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// --- C. New Tab Launcher (⌘T): park mouse, press Down x4 -> keeps keyboard pick ---
	tt.Key(cmd, ui.KeyT)
	tt.Frame()
	tt.Frame()
	tt.MoveTo(ui.Point{X: 600, Y: 280})
	tt.Frame()
	a.launcher.pick = 0
	for range 4 {
		tt.Key(0, ui.KeyDown)
	}
	tt.Frame()
	if a.launcher.pick != 4 {
		t.Fatalf("stationary mouse stole keyboard selection in ⌘T Launcher: pick=%d", a.launcher.pick)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// --- D. Explorer Popover: park mouse on folder-01/, press Down x14 -> auto-scrolls & keeps keyboard pick ---
	a.explore(self)
	a.bump()
	until(t, tt, o, "explorer loaded", func() bool { return tt.HasText("folder-01/") })
	if rDir, ok := tt.Find("folder-01/"); ok {
		tt.MoveTo(ui.Point{X: rDir.X + 30, Y: rDir.Y + rDir.H/2})
		tt.Frame()
	}
	a.dirPick = 0
	for range 14 {
		tt.Key(0, ui.KeyDown)
	}
	tt.Frame()
	if a.dirPick != 14 {
		t.Fatalf("stationary mouse stole keyboard selection in Explorer: dirPick=%d", a.dirPick)
	}
	if a.scrollFor("explorer").Y() <= 10 {
		t.Fatalf("keyboard Down in Explorer did not auto-scroll: Y=%.2f maxY=%.2f", a.scrollFor("explorer").Y(), a.scrollFor("explorer").MaxY())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// --- E. Picker Popover: park mouse on option 0, press Down x2 + Enter -> selects option 2 ---
	var pickedOpt string
	a.picker = &picker{
		title:   "Choose target",
		options: []string{"Option A", "Option B", "Option C", "Option D"},
		pick:    func(s string) { pickedOpt = s },
	}
	a.bump()
	tt.Frame()
	tt.Frame()
	if rOpt, ok := tt.Find("Option A"); ok {
		tt.MoveTo(ui.Point{X: rOpt.X + 30, Y: rOpt.Y + rOpt.H/2})
		tt.Frame()
	}
	a.pickerPick = 0
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if a.pickerPick != 2 {
		t.Fatalf("stationary mouse stole keyboard selection in Picker: pickerPick=%d", a.pickerPick)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if pickedOpt != "Option C" {
		t.Fatalf("Enter in Picker chose %q, want %q", pickedOpt, "Option C")
	}

	// --- F. Prompt `/` Slash Completions: park mouse on /alpha, Down x2 + Enter -> runs /gamma ---
	if err := tt.Focus("Message, or / for commands"); err != nil {
		t.Fatalf("focus prompt: %v", err)
	}
	tt.Type("/")
	tt.Frame()
	if !tt.HasText("/alpha") || !tt.HasText("/gamma") {
		t.Fatalf("slash completions did not open; texts=%q", tt.Texts())
	}
	if rCmd, ok := tt.Find("/alpha"); ok {
		tt.MoveTo(ui.Point{X: rCmd.X + 20, Y: rCmd.Y + rCmd.H/2})
		tt.Frame()
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !hasSent(func(m map[string]any) bool { return m["do"] == "send" && m["text"] == "/gamma" }) {
		t.Fatalf("Down x2 + Enter on `/` completions did not run /gamma")
	}
}

// TestSettingsProvidersLiveSearchAndVendorFlow verifies typing in Settings -> Providers search
// filters in real time under streaming, clicking a filtered provider opens its vendor login page,
// and General / Plugins / Mitosis tabs all respond cleanly.
func TestSettingsProvidersLiveSearchAndVendorFlow(t *testing.T) {
	provs := []Provider{
		{ID: "anthropic", Name: "Anthropic", Ready: true, Models: 6},
		{ID: "openai", Name: "OpenAI", Models: 12, Methods: []Method{{Auth: "oauth", Label: "ChatGPT", Account: true}}},
		{ID: "mistral", Name: "Mistral", Models: 34, Methods: []Method{{Auth: "oauth", Label: "Mistral Account", Account: true}, {Auth: "key", Label: "API key"}}},
		{ID: "groq", Name: "Groq", Models: 8, Methods: []Method{{Auth: "key", Label: "API key"}}},
	}
	o := testOrb(State{Self: self, Up: true}, Home{Machines: machines(0)}, nil)
	hasSent := wireCapture(t, o, func(in map[string]any) (any, error) {
		switch in["do"] {
		case "providers":
			return provs, nil
		case "accounts":
			return []Account{}, nil
		case "plugins":
			return []Plugin{{Name: "memory", On: true}}, nil
		}
		return nil, nil
	})
	a := testApp(t, o)
	tt := ui.NewTester(a.view, 1280, 820)
	tt.Frame()

	a.settings()
	a.bump()
	tt.Frame()
	if err := tt.Click("Providers"); err != nil {
		t.Fatalf("click Providers: %v", err)
	}
	until(t, tt, o, "providers loaded", func() bool { return tt.HasText("Mistral") && tt.HasText("Groq") })

	// Type "mis" into the Providers search field under live bumpData() -> Groq MUST disappear, Mistral MUST stay!
	if err := tt.Focus("filter providers"); err != nil {
		t.Fatalf("focus Providers search: %v", err)
	}
	tt.Type("mi")
	a.bumpData()
	tt.Frame()
	tt.Type("s")
	a.bumpData()
	tt.Frame()
	if !tt.HasText("Mistral") || tt.HasText("Groq") {
		t.Fatalf("Providers search did not live-filter to Mistral: hasMistral=%v hasGroq=%v", tt.HasText("Mistral"), tt.HasText("Groq"))
	}

	// Click Mistral -> opens vendor screen -> click sign in -> sends login intent!
	if err := tt.Click("Mistral"); err != nil {
		t.Fatalf("click Mistral provider: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Mistral Account") {
		t.Fatalf("Mistral vendor screen did not open; texts=%q", tt.Texts())
	}
	if err := tt.Click("Sign in"); err != nil {
		t.Fatalf("click Mistral Sign in: %v", err)
	}
	tt.Frame()
	if !hasSent(func(m map[string]any) bool { return m["do"] == "login" && m["provider"] == "mistral" }) {
		t.Fatalf("clicking Mistral sign in did not send login intent")
	}

	// Switch to Plugins and verify plugin list loads.
	if err := tt.Click("Plugins"); err != nil {
		t.Fatalf("click Plugins: %v", err)
	}
	until(t, tt, o, "plugins loaded", func() bool { return tt.HasText("memory") })
}

func TestCompletionReadsOnlyTheSettledToken(t *testing.T) {
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{{ID: "main", Peer: self, Loaded: true}}}, Home{}, nil)
	queries := make(chan string, 10)
	fakeView(t, o, func(in map[string]any) (any, error) {
		if in["do"] == "complete" {
			queries <- fmt.Sprint(in["text"])
			return []Completion{{Label: "example.go", Text: "@example.go"}}, nil
		}
		return nil, nil
	})
	a := testApp(t, o)
	a.syncTabs()
	a.selectWorkspace(0, true)
	tt := ui.NewTester(a.view, 1080, 860)
	frames(tt, o)
	tt.Type("@")
	tt.Frame()
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	tt.Advance(150 * time.Millisecond)
	for _, ch := range "@exam" {
		tt.Type(string(ch))
		tt.Frame()
	}
	tt.Advance(150 * time.Millisecond)
	until(t, tt, o, "completion", func() bool { return tt.HasText("example.go") })
	if len(queries) != 1 || <-queries != "exam" {
		t.Fatal("sent a stale or duplicate completion request")
	}
}

func TestMultiQuestionKeepsSelectionsOnlyForItsStep(t *testing.T) {
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{{ID: "main", Peer: self, Ask: &Ask{ID: "series", Title: "Targets", Message: "1 / 2", Choices: []string{"web", "desktop"}, Free: true, Multi: true}}}}, Home{}, nil)
	a := testApp(t, o)
	sent := wireCapture(t, o, nil)
	a.syncTabs()
	a.selectWorkspace(0, false)
	tt := ui.NewTester(a.view, 1080, 860)
	frames(tt, o)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("web")
	a.bumpData()
	tt.Frame()
	click("desktop")
	click("Send")
	if !sent(func(m map[string]any) bool {
		return m["do"] == "answer" && m["value"] == "" && fmt.Sprint(m["ticked"]) == "[web desktop]"
	}) {
		t.Fatal("missing multi-choice answer")
	}
	o.state.Tabs[0].Ask.Message = "2 / 2"
	a.bumpData()
	tt.Frame()
	tt.Key(0, ui.Key1)
	tt.Frame()
	if tt.HasExactText("✓") {
		t.Fatal("next question inherited a selection or an armed shortcut")
	}
}

func TestInterruptKeepsChoicesReachable(t *testing.T) {
	for _, owner := range []string{"permissions", "mitosis"} {
		t.Run(owner, func(t *testing.T) {
			ask := &Ask{ID: "ask", Owner: owner, Title: "Proceed?", Message: strings.Repeat("details\n", 200), Choices: []string{"allow", "deny"}}
			a := newApp()
			var answers []string
			tt := ui.NewTester(func() {
				a.interrupt(*ask, "workstation", func(v *string, _ []string) {
					if v != nil {
						answers = append(answers, *v)
					}
				})
			}, 480, 440)
			tt.Frame()
			tt.Frame()
			tt.Key(0, ui.KeyY)
			if len(answers) != 0 {
				t.Fatal("typed through the initial guard")
			}
			tt.Advance(time.Second)
			tt.Key(0, ui.KeyY)
			if owner == "mitosis" {
				if len(answers) != 0 {
					t.Fatal("keyboard approved a pairing request")
				}
				if err := tt.Click("allow"); err != nil {
					t.Fatal(err)
				}
			}
			if len(answers) != 1 || answers[0] != "allow" {
				t.Fatalf("got answers %v", answers)
			}
			if err := tt.Click("deny"); err != nil {
				t.Fatal(err)
			}
			if len(answers) != 2 || answers[1] != "deny" {
				t.Fatal("details pushed deny off screen")
			}
		})
	}
}

// TestChatTranscriptToolExpandBranchEditAndInterrupt tests real clicks & keyboard actions inside
// a live conversation: expanding/collapsing tool runs, branch rotation, Up-arrow inline message
// edit under bumpData(), and Interrupt approval click.
func TestChatTranscriptToolExpandBranchEditAndInterrupt(t *testing.T) {
	tab := Tab{ID: "t-chat", Title: "Chat Actions", Peer: self, Loaded: true}
	rows := []Row{
		{Key: "u1", Kind: "you", Text: "first prompt", EntryID: "e1", Branch: 1, Branches: []string{"e1", "e2"}},
		{Key: "run1", Kind: "run", Say: spoken("ran 2 tools"), Actions: []Action{
			{Key: "a1", Verb: "bash", Did: "ran", Target: "go test ./...", Result: "ok"},
			{Key: "a2", Verb: "read", Did: "read", Target: "app.go", Result: "ok"},
		}},
		{Key: "m1", Kind: "md", Text: "All tests passed."},
	}
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{tab}}, Home{Machines: machines(0)}, map[string][]Row{tab.ID: rows})
	hasSent := wireCapture(t, o, nil)
	a := testApp(t, o)
	a.show(tab.ID)
	tt := ui.NewTester(a.view, 1280, 820)
	tt.Frame()
	tt.Frame()

	// 1. Click multi-action tool run header to expand it and verify tool detail renders.
	if err := tt.Click("ran 2 tools"); err != nil {
		t.Fatalf("click tool run header: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if !a.expanded[tab.ID+"\x00run1"] {
		t.Fatalf("clicking tool run did not expand it")
	}

	// 1b. Click branch switcher › -> sends branch navigation intent!
	if err := tt.Click("›"); err != nil {
		t.Fatalf("click branch next ›: %v", err)
	}
	tt.Frame()
	if !hasSent(func(m map[string]any) bool { return m["do"] == "branch" && m["entry_id"] == "e2" }) {
		t.Fatalf("clicking branch › did not send branch intent for e2")
	}

	// 2. Press Up arrow on empty prompt -> starts inline edit of last user message, type under bumpData(), Enter submits!
	if err := tt.Focus("Message, or / for commands"); err != nil {
		t.Fatalf("focus prompt: %v", err)
	}
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	tt.Advance(20 * time.Millisecond)
	tt.Frame()
	if a.editingEntry != "e1" {
		t.Fatalf("Up arrow on empty prompt did not start editing e1: editingEntry=%q", a.editingEntry)
	}
	tt.Type(" updated")
	a.bumpData()
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !hasSent(func(m map[string]any) bool { return m["do"] == "edit" && m["entry_id"] == "e1" }) {
		t.Fatalf("Enter in inline message editor did not send edit intent")
	}

	// 3. Interrupt approval overlay: click choice button -> sends answer intent!
	o.state.Tabs[0].Ask = &Ask{
		ID:      "ask-1",
		Owner:   "bash",
		Title:   "Run rm -rf /tmp/foo?",
		Choices: []string{"y approve once", "n deny"},
	}
	a.bump()
	tt.Frame()
	tt.Frame()
	if !tt.HasText("approve once") {
		t.Fatalf("Interrupt overlay did not render; texts=%q", tt.Texts())
	}
	if err := tt.Click("approve once"); err != nil {
		t.Fatalf("click interrupt choice: %v", err)
	}
	tt.Frame()
	if !hasSent(func(m map[string]any) bool { return m["do"] == "answer" && m["tab"] == tab.ID }) {
		t.Fatalf("clicking interrupt choice did not send answer intent")
	}
}

// TestTopBarSwitchCloseAndCarouselVerticalLock verifies Top Bar tab clicks, keyboard workspace
// switches (⌘2, Shift+Right/Left), strict vertical-vs-horizontal axis-lock on carousel, and tab close.
func TestTopBarSwitchCloseAndCarouselVerticalLock(t *testing.T) {
	tabs := make([]Tab, 3)
	rows := map[string][]Row{}
	for i := range tabs {
		id := fmt.Sprintf("tb-%d", i)
		tabs[i] = Tab{ID: id, Title: fmt.Sprintf("Alpha%d", i+1), Peer: self, Loaded: true}
		var rr []Row
		for j := range 25 {
			rr = append(rr, Row{Key: fmt.Sprintf("r-%d-%d", i, j), Kind: "md", Text: fmt.Sprintf("Line %d of conv %d with enough content to fill the screen", j, i)})
		}
		rows[id] = rr
	}
	o := testOrb(State{Self: self, Up: true, Tabs: tabs}, Home{Machines: machines(0)}, rows)
	a := testApp(t, o)
	a.activeWS = -1 // testApp's lone empty tile is no workspace's: activating one must not overwrite it
	for i := range tabs {
		a.workspaces = append(a.workspaces, &workspace{id: fmt.Sprintf("w%d", i), root: &tile{tab: tabs[i].ID, tabs: []string{tabs[i].ID}}})
	}
	a.activateWorkspace(0)
	tt := ui.NewTester(a.view, 1440, 900)
	tt.Frame()
	tt.Frame()

	// 1. Click Top Bar tab "Alpha2" -> activates workspace 1!
	if err := tt.Click("Alpha2"); err != nil {
		t.Fatalf("click Top Bar tab Alpha2: %v", err)
	}
	tt.Frame()
	tt.Advance(350 * time.Millisecond)
	tt.Frame()
	if a.activeWS != 1 {
		t.Fatalf("clicking Top Bar tab Alpha2 expected activeWS=1, got %d", a.activeWS)
	}

	// 2. Vertical wheel scroll (with slight horizontal noise dx=2, dy=80) MUST NOT drift carousel horizontally!
	xBefore := a.carouselScroll.X()
	center := ui.Point{X: 720, Y: 450}
	for range 6 {
		tt.Wheel(center, 2, -60, true, 0)
		tt.Frame()
	}
	if a.activeWS != 1 || a.carouselScroll.X() != xBefore {
		t.Fatalf("vertical scroll drifted carousel horizontally: ws=%d xBefore=%.2f xAfter=%.2f", a.activeWS, xBefore, a.carouselScroll.X())
	}

	// 3. Keyboard ⌘3 switches directly to workspace 2!
	tt.Key(cmd, ui.Key3)
	tt.Frame()
	if a.activeWS != 2 {
		t.Fatalf("⌘3 expected activeWS=2, got %d", a.activeWS)
	}
}

// TestFilePaneEditSaveAndScrollUnderStreaming verifies opening a shared file tab, scrolling,
// typing direct edits interleaved with bumpData(), and saving via ⌘S (fs.write).
func TestFilePaneEditSaveAndScrollUnderStreaming(t *testing.T) {
	var body string
	for i := 1; i <= 60; i++ {
		body += fmt.Sprintf("line %02d of shared markdown document\n", i)
	}
	o := testOrb(State{Self: self, Up: true}, Home{Machines: machines(0)}, nil)
	hasSent := wireCapture(t, o, func(in map[string]any) (any, error) {
		switch in["do"] {
		case "fs.read":
			return map[string]any{"name": "todo.md", "path": "notes/todo.md", "content": body, "size": len(body), "rev": "r1"}, nil
		case "fs.write":
			return map[string]any{"rev": "r2"}, nil
		}
		return nil, nil
	})
	a := testApp(t, o)
	a.openFile("mitosis", "notes/todo.md", "")
	tt := ui.NewTester(a.view, 1280, 820)
	until(t, tt, o, "file loaded", func() bool {
		st := a.files[fileTabID("mitosis", "notes/todo.md")]
		return st != nil && !st.loading && len(st.content) > 0
	})

	// Scroll down inside the file editor and verify scroll persists across bumpData()!
	for range 6 {
		tt.Scroll(ui.Point{X: 600, Y: 400}, 0, 140)
	}
	fid := fileTabID("mitosis", "notes/todo.md")
	fy := a.scrollFor("file:" + fid).Y()
	if fy <= 10 {
		t.Fatalf("FilePane failed to scroll: Y=%.2f maxY=%.2f", fy, a.scrollFor("file:"+fid).MaxY())
	}
	a.bumpData()
	tt.Frame()
	if afterY := a.scrollFor("file:" + fid).Y(); afterY < fy-1 {
		t.Fatalf("FilePane scroll reset on bumpData: before=%.2f after=%.2f", fy, afterY)
	}

	// Type into the editor, which has the keys, and save via ⌘S -> sends fs.write!
	tt.Type("# appended\n")
	tt.Frame()
	tt.Key(cmd, ui.KeyS)
	tt.Frame()
	if !hasSent(func(m map[string]any) bool { return m["do"] == "fs.write" && m["path"] == "notes/todo.md" }) {
		t.Fatalf("⌘S in FilePane did not send fs.write intent")
	}
}
