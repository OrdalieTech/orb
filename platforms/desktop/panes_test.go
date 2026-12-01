package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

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
	a.launcherMove(1, len(items))
	if a.launcher.pick != 1 {
		t.Fatalf("pick after down = %d, want 1", a.launcher.pick)
	}
	a.launcherMove(-2, len(items))
	if a.launcher.pick != len(items)-1 {
		t.Fatalf("pick wrap up = %d, want %d", a.launcher.pick, len(items)-1)
	}

	// Mitosis shared file browser offers creating a new shared file when typing a new path.
	a.launcher.browsePeer = "mitosis"
	a.launcher.browseList = FSList{
		Path:    "",
		Entries: []FSEntry{{Name: "readme.md", Dir: false}},
	}
	a.launcher.query = "notes/todo.md"
	browseItems := a.launcherBrowseItems()
	if len(browseItems) == 0 || !strings.Contains(browseItems[0].title, "Create shared file: notes/todo.md") {
		t.Fatalf("expected create shared file item, got %+v", browseItems)
	}
}

func TestModelSheetSelectionClampAndFuzzy(t *testing.T) {
	models := []string{"anthropic/claude-sonnet-4", "openai/gpt-4o", "google/gemini-2.5-pro"}
	filtered := fuzzyFilterModels(models, "sonnet")
	if len(filtered) != 1 || filtered[0] != "anthropic/claude-sonnet-4" {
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

func TestHighlightCodeAndSimpleMarkdown(t *testing.T) {
	ranges := highlightCode("package main\n// comment\nfunc main() { x := \"hi\" + 42 }\n", ".go", light)
	if len(ranges) < 4 {
		t.Fatalf("expected syntax highlight ranges, got %d", len(ranges))
	}

	blocks := parseSimpleMarkdown("# Title\n\nHello **world** and `code`.\n\n- item 1\n\n```go\nfmt.Println()\n```\n")
	if len(blocks) != 4 {
		t.Fatalf("expected 4 markdown blocks, got %d", len(blocks))
	}
	if blocks[0].Type != "h" || blocks[1].Type != "p" || blocks[2].Type != "li" || blocks[3].Type != "code" {
		t.Fatalf("unexpected block types: %+v", blocks)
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
		previewMD:    false,
	}

	a.show("t1")
	a.place(a.active, "right", fID, false)

	tt := ui.NewTester(a.view, 1080, 760)
	tt.Frame()

	// Top Bar renders both sub-tabs of the split workspace + the other workspace tab.
	if !tt.HasText("Folio API") || !tt.HasText("todo.md") || !tt.HasText("Other") {
		t.Fatalf("expected Top Bar grouped sub-tabs, got texts=%q", tt.Texts())
	}
	// Clean FilePane header: opens directly editable with tidy path + optional Preview toggle for .md, NO Reload or MITOSIS badge.
	if !tt.HasText("notes/todo.md") || !tt.HasText("Preview") {
		t.Fatalf("expected tidy path and Preview toggle, got texts=%q", tt.Texts())
	}
	if tt.HasText("Reload") || tt.HasText("MITOSIS") {
		t.Fatalf("unexpected Reload or MITOSIS badge in FilePane header: %q", tt.Texts())
	}
}
