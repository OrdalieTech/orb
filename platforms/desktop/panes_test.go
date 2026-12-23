package main

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestFileRepliesDecodeBeforeDelivery(t *testing.T) {
	var media fileReply
	if err := json.Unmarshal([]byte(`{"name":"video.mp4","binary":true,"content":"ZGF0YQ=="}`), &media); err != nil || string(media.raw) != "data" || media.Content != "" {
		t.Fatalf("video reply: %v %+v", err, media)
	}
	var animation fileReply
	if err := json.Unmarshal([]byte(`{"name":"image.gif","binary":true,"content":"R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw=="}`), &animation); err != nil || animation.animation == nil {
		t.Fatalf("animation: %v", err)
	}
	var bad fileReply
	if err := json.Unmarshal([]byte(`{"name":"bad.jpg","binary":true,"content":"!"}`), &bad); err == nil {
		t.Fatal("accepted invalid data")
	}
}

func TestCoalesceWorkspaceSelectionUntilAfterGlide(t *testing.T) {
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{{ID: "first", Peer: self}, {ID: "second", Peer: self}}}, Home{}, nil)
	a := testApp(t, o)
	tt := ui.NewTester(a.view, 1440, 800)
	frames(tt, o)
	a.savedTiles = nil
	for i := range 20 {
		a.selectWorkspace(i%2, false)
	}
	tt.Advance(100 * time.Millisecond)
	if len(a.savedTiles) != 0 {
		t.Fatal("layout serialized during the glide")
	}
	tt.Advance(150 * time.Millisecond)
	var layout keptLayout
	if json.Unmarshal(a.savedTiles, &layout) != nil || layout.ActiveWS != 1 || layout.Home || len(layout.Workspaces) != 2 {
		t.Fatalf("last layout: %s", a.savedTiles)
	}
	restored := &app{}
	restored.loadTiles()
	if restored.home || restored.tab != "second" {
		t.Fatalf("restored tab = %q, home = %v", restored.tab, restored.home)
	}
	a.insert(a.active, "right", &tile{tab: "third"})
	a.showHome(false)
	a.flushTiles()
	if json.Unmarshal(a.savedTiles, &layout) != nil || !layout.Home {
		t.Fatalf("close did not save Home: %s", a.savedTiles)
	}
	restored = &app{}
	restored.loadTiles()
	if !restored.home || len(restored.workspaces) != 2 || restored.workspaces[1].active.tab != "third" {
		t.Fatalf("lost Home or split focus after restart: %s", a.savedTiles)
	}
}

func TestClientTabIDParsing(t *testing.T) {
	id := fileTabID("lab-3", "/home/dev/main.go")
	if !isFileTab(id) || !isClientTab(id) || isTermTab(id) {
		t.Fatalf("expected file tab for %q", id)
	}
	machine, p, ok := parseFileTab(id)
	if !ok || machine != "lab-3" || p != "/home/dev/main.go" {
		t.Fatalf("parseFileTab(%q) = (%q, %q, %v)", id, machine, p, ok)
	}

	sharedID := fileTabID("mitosis", "notes/todo.md")
	sm, sp, ok := parseFileTab(sharedID)
	if !ok || sm != "mitosis" || sp != "notes/todo.md" {
		t.Fatalf("parseFileTab(%q) = (%q, %q, %v)", sharedID, sm, sp, ok)
	}

	tid := termTabID("42")
	if !isTermTab(tid) || !isClientTab(tid) || isFileTab(tid) {
		t.Fatalf("expected term tab for %q", tid)
	}

	if isClientTab("tab-123") || isFileTab("file:onlymachine") || isFileTab("file:m|") || isTermTab("term:") {
		t.Fatalf("invalid client tab IDs should not parse")
	}
}

func TestSplitForMods(t *testing.T) {
	if got := splitForMods(0); got != "" {
		t.Fatalf("0 mods = %q, want empty", got)
	}
	if got := splitForMods(ui.Alt); got != "right" {
		t.Fatalf("Alt = %q, want right", got)
	}
	if got := splitForMods(ui.Alt | ui.Shift); got != "bottom" {
		t.Fatalf("Alt|Shift = %q, want bottom", got)
	}
	if got := splitForMods(ui.Shift); got != "" {
		t.Fatalf("Shift = %q, want empty", got)
	}
}

func TestLauncherKeyboardNavigationAndSharedCreate(t *testing.T) {
	a := &app{
		o: &Orb{
			state: State{Self: "self-1", Up: true},
			home: Home{
				Machines: []Machine{
					{ID: "self-1", Name: "Workstation", Self: true, Connected: true, Launch: true},
					{ID: "peer-1", Name: "lab-3", Connected: true, Launch: true},
				},
			},
		},
		root: &tile{},
	}
	a.active = a.root

	a.openLauncher()
	if !a.launcher.open {
		t.Fatalf("expected launcher to be open")
	}
	items := a.launcherTopItems()
	if len(items) < 4 {
		t.Fatalf("expected at least 4 top-level launcher items, got %d", len(items))
	}
	a.launcher.keys.move(1, len(items))
	if a.launcher.pick != 1 {
		t.Fatalf("pick after down = %d, want 1", a.launcher.pick)
	}
	a.launcher.keys.move(-2, len(items))
	if a.launcher.pick != len(items)-1 {
		t.Fatalf("pick wrap up = %d, want %d", a.launcher.pick, len(items)-1)
	}

	// A file browser offers a new file of a name nothing there has: a draft of that name.
	a.launcher.browsePeer = "mitosis"
	a.launcher.browseList = FSList{
		Path:    "",
		Entries: []FSEntry{{Name: "readme.md", Dir: false}},
	}
	a.launcher.query = "notes/todo.md"
	browseItems := a.launcherBrowseItems()
	if len(browseItems) == 0 || browseItems[0].title != "New file notes/todo.md" {
		t.Fatalf("expected a new file item, got %+v", browseItems)
	}
	a.launcher.query = "readme.md"
	if items := a.launcherBrowseItems(); slices.ContainsFunc(items, func(it launcherItem) bool { return strings.HasPrefix(it.title, "New file") }) {
		t.Fatalf("offered a new file over one there: %+v", items)
	}
}

func TestModelSheetSelectionClampAndFuzzy(t *testing.T) {
	models := listed("anthropic/claude-sonnet-4", "openai/gpt-4o", "google/gemini-2.5-pro")
	filtered := fuzzyFilterModels(models, "sonnet")
	if len(filtered) != 1 || filtered[0].ID != "anthropic/claude-sonnet-4" {
		t.Fatalf("fuzzyFilterModels = %v", filtered)
	}
	if clampIndex(-1, 3) != 0 || clampIndex(5, 3) != 2 || clampIndex(1, 0) != 0 {
		t.Fatalf("clampIndex failed")
	}
}

func TestRowBranchJSONAndEditIntent(t *testing.T) {
	raw := `{"k":"r1","kind":"you","text":"hello","entry_id":"e-2","branch":2,"branches":["e-1","e-2","e-3"]}`
	var r Row
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		t.Fatalf("unmarshal Row: %v", err)
	}
	if r.EntryID != "e-2" || r.Branch != 2 || len(r.Branches) != 3 {
		t.Fatalf("unexpected Row branch fields: %+v", r)
	}

	a := &app{o: &Orb{}}
	a.startEditMessage("tab-1", "e-2", "hello")
	if a.editingTab != "tab-1" || a.editingEntry != "e-2" || a.editingText != "hello" || !a.editingFocus {
		t.Fatalf("startEditMessage did not populate state")
	}
	a.cancelEditMessage()
	if a.editingEntry != "" {
		t.Fatalf("cancelEditMessage did not clear state")
	}
}

func TestUpdatePrefsAndVersionComparison(t *testing.T) {
	dir := t.TempDir()
	pf := filepath.Join(dir, "desktop-prefs.json")
	if p := loadDesktopPrefs(pf); p.AutoUpdate {
		t.Fatalf("default AutoUpdate should be false")
	}
	if err := saveDesktopPrefs(pf, desktopPrefs{AutoUpdate: true}); err != nil {
		t.Fatalf("saveDesktopPrefs: %v", err)
	}
	if p := loadDesktopPrefs(pf); !p.AutoUpdate {
		t.Fatalf("expected persisted AutoUpdate=true")
	}

	a := &app{
		o: &Orb{
			state: State{Self: "self-1", Latest: "0.9.0"},
			home: Home{
				Machines: []Machine{{ID: "self-1", Self: true, Version: "0.8.0"}},
			},
		},
	}
	if !a.updateAvailable() {
		t.Fatalf("expected updateAvailable=true for 0.8.0 -> 0.9.0")
	}
	a.upd.latest = "0.10.0"
	if got := a.latestKnownVersion(); got != "0.10.0" {
		t.Fatalf("latestKnownVersion = %q, want 0.10.0", got)
	}
}

func TestHighlightCode(t *testing.T) {
	ranges := highlightCode("package main\n// comment\nfunc main() { x := \"hi\" + 42 }\n", ".go", light)
	if len(ranges) < 4 {
		t.Fatalf("expected syntax highlight ranges, got %d", len(ranges))
	}
}

func TestTopBarGroupedSubTabsAndCleanFilePane(t *testing.T) {
	tabs := []Tab{
		{ID: "t1", Title: "Folio API", Peer: self, Where: device, Loaded: true},
		{ID: "t2", Title: "Other", Peer: self, Where: device, Loaded: true},
	}
	a := testApp(t, testOrb(State{Self: self, Up: true, Tabs: tabs}, Home{Machines: machines(0)}, nil))
	a.files = map[string]*filePaneState{}
	fID := fileTabID("mitosis", "notes/todo.md")
	a.files[fID] = &filePaneState{
		machine:      "mitosis",
		path:         "notes/todo.md",
		name:         "todo.md",
		content:      "# Todo\n- ship it\n",
		savedContent: "# Todo\n- ship it\n",
	}

	a.show("t1")
	a.place(a.active, "right", fID, false)

	tt := ui.NewTester(a.view, 1080, 760)
	tt.Frame()

	// Top Bar renders both sub-tabs of the split workspace + the other workspace tab.
	if !tt.HasText("Folio API") || !tt.HasText("todo.md") || !tt.HasText("Other") {
		t.Fatalf("expected Top Bar grouped sub-tabs, got texts=%q", tt.Texts())
	}
	// Full-bleed clean text file: omits redundant header bar (Top Bar tab chip already shows todo.md).
	if tt.HasText("notes/todo.md") {
		t.Fatalf("expected clean text file to omit redundant header bar, got texts=%q", tt.Texts())
	}
	if tt.HasText("Preview") || tt.HasText("Edit") || tt.HasText("Reload") || tt.HasText("MITOSIS") {
		t.Fatalf("unexpected Preview/Edit/Reload/MITOSIS clutter in FilePane header: %q", tt.Texts())
	}

	// A file read says saved; typing says saving, with no save button: it writes itself.
	if !tt.HasText("saved") {
		t.Fatalf("expected a clean file to say saved, got texts=%q", tt.Texts())
	}
	a.files[fID].ed.Insert("now ")
	a.files[fID].ed.Refresh()
	tt.Frame()
	tt.Frame()
	if !tt.HasText("saving") || tt.HasText("Save") {
		t.Fatalf("expected typing to say saving and offer no save button, got texts=%q", tt.Texts())
	}
}

func TestDetectFilePath(t *testing.T) {
	cases := []struct {
		in   string
		path string
		line int
		ok   bool
	}{
		{"platforms/desktop/chat.go", "platforms/desktop/chat.go", 0, true},
		{"platforms/desktop/chat.go:42", "platforms/desktop/chat.go", 42, true},
		{"platforms/desktop/chat.go:42:10", "platforms/desktop/chat.go", 42, true},
		{"/home/ordalie/orb-main/README.md", "/home/ordalie/orb-main/README.md", 0, true},
		{"~/notes/todo.md", "~/notes/todo.md", 0, true},
		{"./foo.ts", "./foo.ts", 0, true},
		{"notes/todo.md", "notes/todo.md", 0, true},
		{"README.md", "README.md", 0, true},
		{"https://example.com/a/b.go", "", 0, false},
		{"http://localhost:8080/foo.ts", "", 0, false},
		{"mailto:user@example.com", "", 0, false},
		{"go test ./...", "", 0, false},
		{"--flag", "", 0, false},
		{"justword", "", 0, false},
	}
	for _, tc := range cases {
		gotPath, gotLine, gotOK := detectFilePath(tc.in)
		if gotOK != tc.ok || gotPath != tc.path || gotLine != tc.line {
			t.Errorf("detectFilePath(%q) = (%q, %d, %v), want (%q, %d, %v)",
				tc.in, gotPath, gotLine, gotOK, tc.path, tc.line, tc.ok)
		}
	}
}

func TestQuoteSelected(t *testing.T) {
	if got := quoteSelected("   \n\t "); got != "" {
		t.Fatalf("quoteSelected(blank) = %q, want empty", got)
	}
	got := quoteSelected("\n  first line\n\nsecond line  \n")
	want := "> first line\n>\n> second line\n\n"
	if got != want {
		t.Fatalf("quoteSelected = %q, want %q", got, want)
	}
}

func TestPromptTextRangesMarkdown(t *testing.T) {
	draft := "# Heading\n> quote\nUse **bold**, *ital*, `code`, ~~gone~~ and /skill:plan @foo.go"
	ranges := promptTextRanges(draft, light)
	var hasBold, hasItalic, hasCode, hasStrike, hasHeading, hasQuote, hasSlash bool
	for _, r := range ranges {
		if r.Start < 0 || r.End > len([]rune(draft)) || r.Start >= r.End {
			t.Fatalf("invalid rune range %+v for draft len %d", r, len([]rune(draft)))
		}
		sub := string([]rune(draft)[r.Start:r.End])
		switch {
		case sub == "# Heading" && r.Weight == strong:
			hasHeading = true
		case sub == "> quote" && r.Color == light.mute:
			hasQuote = true
		case sub == "**bold**" && r.Weight == strong:
			hasBold = true
		case sub == "*ital*" && r.Color == light.mute:
			hasItalic = true
		case sub == "`code`" && r.Color == light.fg && r.Weight == medium:
			hasCode = true
		case sub == "~~gone~~" && r.Color == light.meta:
			hasStrike = true
		case sub == "/skill:plan" && r.Weight == strong:
			hasSlash = true
		}
	}
	if !hasHeading || !hasQuote || !hasBold || !hasItalic || !hasCode || !hasStrike || !hasSlash {
		t.Fatalf("missing expected markdown prompt ranges: heading=%v quote=%v bold=%v italic=%v code=%v strike=%v slash=%v",
			hasHeading, hasQuote, hasBold, hasItalic, hasCode, hasStrike, hasSlash)
	}
}

func TestLauncherKeyboardPriorityAndTabComplete(t *testing.T) {
	a := &app{o: &Orb{}}
	a.openLauncher()
	if !a.launcher.keys.ptrLocked.Peek() {
		t.Fatalf("openLauncher should lock pointer until it moves")
	}
	a.launcher.keys.ptrLocked.Set(false)
	a.launcher.keys.move(1, 5)
	if !a.launcher.keys.ptrLocked.Peek() || a.launcher.pick != 1 {
		t.Fatalf("keyboard should lock pointer and advance pick, got locked=%v pick=%d", a.launcher.keys.ptrLocked.Peek(), a.launcher.pick)
	}

	if !isPathQuery("~/notes/to") || !isPathQuery("/etc/hosts") || !isPathQuery("./src") || !isPathQuery("a/b") || isPathQuery("readme") {
		t.Fatalf("isPathQuery classification failed")
	}
	if dir, base := splitPathQuery("~/notes/to"); dir != "~/notes" || base != "to" {
		t.Fatalf("splitPathQuery(~/notes/to) = (%q, %q)", dir, base)
	}
	if dir, base := splitPathQuery("~/notes/"); dir != "~/notes" || base != "" {
		t.Fatalf("splitPathQuery(~/notes/) = (%q, %q)", dir, base)
	}
	if next, ok := launcherTabComplete(launcherItem{completePath: "~/notes", isDir: true}); !ok || next != "~/notes/" {
		t.Fatalf("launcherTabComplete(dir) = (%q, %v)", next, ok)
	}
	if next, ok := launcherTabComplete(launcherItem{completePath: "~/notes/todo.md", isDir: false}); !ok || next != "~/notes/todo.md" {
		t.Fatalf("launcherTabComplete(file) = (%q, %v)", next, ok)
	}
}
