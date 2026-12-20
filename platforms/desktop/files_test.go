package main

import (
	"errors"
	"path"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// fakeFS is the file system `orb app` reaches, for the editor's tests: what it holds, the writes it
// was asked for, and the conflict a write expecting another modification time meets.
type fakeFS struct {
	mu     sync.Mutex
	files  map[string]fakeFile
	clock  int64
	writes []fakeWrite
}

type fakeFile struct {
	content string
	mod     int64
}

type fakeWrite struct {
	path, content string
	mod           int64
}

func newFakeFS(files map[string]string) *fakeFS {
	f := &fakeFS{files: map[string]fakeFile{}, clock: 100}
	for p, c := range files {
		f.files[p] = fakeFile{c, f.clock}
	}
	return f
}

// change is another device writing p.
func (f *fakeFS) change(p, content string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.clock += 100
	f.files[p] = fakeFile{content, f.clock}
}

func (f *fakeFS) get(p string) (fakeFile, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	x, ok := f.files[p]
	return x, ok
}

func (f *fakeFS) written() []fakeWrite {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeWrite(nil), f.writes...)
}

func (f *fakeFS) answer(in map[string]any) (any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, _ := in["path"].(string)
	switch in["do"] {
	case "fs.read":
		x, ok := f.files[p]
		if !ok {
			return nil, errors.New("no such file")
		}
		return map[string]any{"path": p, "name": path.Base(p), "content": x.content, "size": len(x.content), "mod_time": x.mod}, nil
	case "fs.list":
		var entries []map[string]any
		for name := range f.files {
			if path.Dir(name) == p {
				entries = append(entries, map[string]any{"name": path.Base(name)})
			}
		}
		return map[string]any{"path": p, "entries": entries}, nil
	case "fs.write":
		content, _ := in["content"].(string)
		mod, _ := in["mod_time"].(float64)
		f.writes = append(f.writes, fakeWrite{p, content, int64(mod)})
		if x, ok := f.files[p]; ok && mod > 0 && x.mod != int64(mod) {
			return nil, errors.New("conflict")
		}
		if _, ok := f.files[path.Dir(p)+"/.dir"]; !ok && strings.Contains(p, "/missing/") {
			return nil, errors.New("open " + p + ": no such file or directory")
		}
		f.clock += 100
		f.files[p] = fakeFile{content, f.clock}
		return map[string]any{"path": p, "size": len(content), "mod_time": f.clock}, nil
	}
	return nil, nil
}

// filesApp is the app over fs, with one conversation to leave files for, shown 1200 by 800.
func filesApp(t *testing.T, fs *fakeFS) (*app, *ui.Tester, *Orb) {
	t.Helper()
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{{ID: "chat", Title: "Chat", Peer: self, Loaded: true}}}, Home{Machines: machines(0)}, nil)
	fakeView(t, o, fs.answer)
	a := testApp(t, o)
	a.navMode = "sidebar"
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	return a, tt, o
}

// settle draws and runs what the view answered until nothing more comes back.
func settle(tt *ui.Tester, o *Orb) {
	for range 40 {
		tt.Frame()
		if !drain(o) {
			time.Sleep(2 * time.Millisecond)
			if !drain(o) {
				tt.Frame()
				return
			}
		}
	}
}

func TestAutosaveWaitsForTypingToStop(t *testing.T) {
	fs := newFakeFS(map[string]string{"/w/notes.md": "# Notes\n"})
	a, tt, o := filesApp(t, fs)
	id := fileTabID(self, "/w/notes.md")
	a.openFile(self, "/w/notes.md", "")
	until(t, tt, o, "the file loads", func() bool { st := a.files[id]; return st != nil && st.ed != nil })
	settle(tt, o)
	st := a.files[id]
	if !tt.HasText("saved") || tt.HasText("Save ") {
		t.Fatalf("a file read says saved, with no save button: %q", tt.Texts())
	}

	tt.Type("a")
	tt.Advance(500 * time.Millisecond)
	tt.Type("b")
	tt.Advance(500 * time.Millisecond)
	settle(tt, o)
	if n := len(fs.written()); n != 0 {
		t.Fatalf("%d writes while typing went on", n)
	}
	if !tt.HasText("saving") {
		t.Fatalf("typing not written yet says saving: %q", tt.Texts())
	}
	tt.Advance(400 * time.Millisecond)
	until(t, tt, o, "the write lands", func() bool { return !st.saving && len(fs.written()) == 1 })
	settle(tt, o)
	w := fs.written()
	if len(w) != 1 || w[0].content != "ab# Notes\n" || w[0].mod != 100 {
		t.Fatalf("writes = %+v, want one of the text typed, expecting the time it was read at", w)
	}
	if x, _ := fs.get("/w/notes.md"); st.modTime != x.mod || !tt.HasText("saved") {
		t.Fatalf("after the write: mod %d (file %d), texts %q", st.modTime, x.mod, tt.Texts())
	}
	// The next write expects the time the last one left.
	tt.Type("c")
	tt.Advance(900 * time.Millisecond)
	until(t, tt, o, "the second write", func() bool { return len(fs.written()) == 2 && !st.saving })
	if w := fs.written(); w[1].mod != w[0].mod+100 {
		t.Fatalf("second write expected %d, want the first write's time %d", w[1].mod, w[0].mod+100)
	}
	// Undo spans saves: it reaches back to the text as read, past both writes.
	for range 4 {
		tt.Key(cmd, ui.KeyZ)
		tt.Frame()
	}
	if got := st.text(); got != "# Notes\n" {
		t.Fatalf("undo after saves gives %q", got)
	}
}

func TestLeavingAFileWritesItAtOnce(t *testing.T) {
	fs := newFakeFS(map[string]string{"/w/a.go": "package a\n"})
	a, tt, o := filesApp(t, fs)
	id := fileTabID(self, "/w/a.go")
	a.openFile(self, "/w/a.go", "")
	until(t, tt, o, "the file loads", func() bool { st := a.files[id]; return st != nil && st.ed != nil })
	settle(tt, o)
	tt.Type("// x\n")
	tt.Advance(100 * time.Millisecond)
	a.show("chat")
	a.bump()
	until(t, tt, o, "leaving writes", func() bool { return len(fs.written()) == 1 })
	if x, _ := fs.get("/w/a.go"); x.content != "// x\npackage a\n" {
		t.Fatalf("left file holds %q", x.content)
	}
	tt.Advance(time.Second)
	settle(tt, o)
	if n := len(fs.written()); n != 1 {
		t.Fatalf("the autosave still pending wrote again: %d writes", n)
	}
}

func TestFileChangedElsewhereIsNotWrittenOver(t *testing.T) {
	fs := newFakeFS(map[string]string{"/w/plan.md": "mine\n"})
	a, tt, o := filesApp(t, fs)
	id := fileTabID(self, "/w/plan.md")
	a.openFile(self, "/w/plan.md", "")
	until(t, tt, o, "the file loads", func() bool { st := a.files[id]; return st != nil && st.ed != nil })
	settle(tt, o)
	st := a.files[id]
	fs.change("/w/plan.md", "theirs\n")

	tt.Type("x")
	tt.Advance(900 * time.Millisecond)
	until(t, tt, o, "the conflict", func() bool { return st.conflict })
	settle(tt, o)
	if x, _ := fs.get("/w/plan.md"); x.content != "theirs\n" {
		t.Fatalf("the file changed elsewhere was written over: %q", x.content)
	}
	if !tt.HasText("changed on this computer:") || !tt.HasText("reload") || !tt.HasText("keep mine") {
		t.Fatalf("conflict not said: %q", tt.Texts())
	}
	// More typing waits for the choice: nothing is written over meanwhile, and leaving writes nothing.
	tt.Type("y")
	tt.Advance(time.Second)
	a.show("chat")
	a.bump()
	settle(tt, o)
	if n := len(fs.written()); n != 1 {
		t.Fatalf("%d writes during the conflict, want the one refused", n)
	}
	a.show(id)
	a.bump()
	settle(tt, o)

	// Reload takes their text, as one step undo takes back.
	if err := tt.Click("reload"); err != nil {
		t.Fatal(err)
	}
	until(t, tt, o, "the reload", func() bool { return !st.conflict && st.text() == "theirs\n" })
	tt.Key(cmd, ui.KeyZ)
	tt.Frame()
	if st.text() != "xymine\n" {
		t.Fatalf("undoing the reload gives %q", st.text())
	}

	// Keep mine writes over theirs, knowingly.
	fs.change("/w/plan.md", "theirs again\n")
	tt.Advance(900 * time.Millisecond)
	until(t, tt, o, "the second conflict", func() bool { return st.conflict })
	settle(tt, o)
	if err := tt.Click("keep mine"); err != nil {
		t.Fatal(err)
	}
	until(t, tt, o, "keep mine", func() bool { return !st.conflict && !st.saving })
	if x, _ := fs.get("/w/plan.md"); x.content != "xymine\n" {
		t.Fatalf("keep mine left %q", x.content)
	}
	if w := fs.written(); w[len(w)-1].mod != 0 {
		t.Fatalf("keep mine expected mod %d, want 0", w[len(w)-1].mod)
	}
	settle(tt, o)
	if !tt.HasText("saved") {
		t.Fatalf("after keep mine: %q", tt.Texts())
	}
}

func TestNewDraftIsNamedFromItsFirstLineAndWrittenWhenLeft(t *testing.T) {
	fs := newFakeFS(map[string]string{"/w/rate-limiter-notes.md": "old"})
	a, tt, o := filesApp(t, fs)
	a.newDraft(self, "/w", "", "")
	settle(tt, o)
	draft := a.tab
	st := a.files[draft]
	if st == nil || st.draft == nil || !isDraftTab(draft) {
		t.Fatalf("⌘N opened %q", draft)
	}
	if got := a.draftName(st); got != "untitled.md" {
		t.Fatalf("an empty draft is named %q", got)
	}
	tt.Type("# Rate limiter notes\n- token bucket")
	settle(tt, o)
	if got := a.draftName(st); got != "rate-limiter-notes-2.md" {
		t.Fatalf("draft named %q, want the first line's name stepped past the file there", got)
	}
	if title, _, _, _ := a.clientTabMeta(draft); title != "rate-limiter-notes-2.md" {
		t.Fatalf("the draft's tab says %q", title)
	}
	if n := len(fs.written()); n != 0 {
		t.Fatalf("a draft was written before it was left: %d", n)
	}
	// ⏎ continues the list, and on the empty item ends it.
	tt.Key(0, ui.KeyEnter)
	tt.Type("rate")
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := st.text(); got != "# Rate limiter notes\n- token bucket\n- rate\n" {
		t.Fatalf("list keys gave %q", got)
	}

	a.show("chat")
	a.bump()
	file := fileTabID(self, "/w/rate-limiter-notes-2.md")
	until(t, tt, o, "the draft is written as its file", func() bool { return a.files[file] == st && st.draft == nil })
	if x, _ := fs.get("/w/rate-limiter-notes-2.md"); x.content != "# Rate limiter notes\n- token bucket\n- rate\n" {
		t.Fatalf("written draft holds %q", x.content)
	}
	if x, _ := fs.get("/w/rate-limiter-notes.md"); x.content != "old" {
		t.Fatal("the draft wrote over the file of its name")
	}
	if a.files[draft] != nil {
		t.Fatal("the draft's tab outlived its file")
	}
	// Back in it, it is a file like any other: it saves itself, and undo reaches back past the write.
	a.show(file)
	a.bump()
	settle(tt, o)
	tt.Type("!")
	tt.Advance(900 * time.Millisecond)
	until(t, tt, o, "the autosave", func() bool { return len(fs.written()) == 2 && !st.saving })
	if w := fs.written(); w[1].path != "/w/rate-limiter-notes-2.md" || w[1].mod == 0 {
		t.Fatalf("second write %+v", w[1])
	}
}

func TestEmptyDraftLeavesNothing(t *testing.T) {
	fs := newFakeFS(nil)
	a, tt, o := filesApp(t, fs)
	a.newDraft(self, "/w", "", "")
	settle(tt, o)
	draft := a.tab
	tt.Type("   ")
	a.show("chat")
	a.bump()
	settle(tt, o)
	if n := len(fs.written()); n != 0 || a.files[draft] != nil {
		t.Fatalf("an empty draft left %d writes, its tab %v", n, a.files[draft] != nil)
	}
	for _, ws := range a.workspaces {
		for _, x := range ws.root.tiles(nil) {
			if x.tab == draft {
				t.Fatal("an empty draft's tab stayed")
			}
		}
	}
}

func TestDraftNamedIntoASubfolderAndSavedWithCmdS(t *testing.T) {
	fs := newFakeFS(map[string]string{"/w/ideas/.dir": ""})
	a, tt, o := filesApp(t, fs)
	a.newDraft(self, "/w", "", "")
	settle(tt, o)
	st := a.files[a.tab]
	tt.Type("hello")
	st.draft.typed = "ideas/hello.md"
	tt.Key(cmd, ui.KeyS)
	until(t, tt, o, "⌘S writes the draft", func() bool { return st.draft == nil && !st.saving })
	if x, ok := fs.get("/w/ideas/hello.md"); !ok || x.content != "hello" {
		t.Fatalf("draft in a subfolder: %v %q", ok, x.content)
	}
	if a.tab != fileTabID(self, "/w/ideas/hello.md") {
		t.Fatalf("the tab is %q", a.tab)
	}
	// A folder that is not there says so, and the draft stays to be written.
	a.newDraft(self, "/w", "missing/x.md", "")
	settle(tt, o)
	st = a.files[a.tab]
	tt.Type("x")
	tt.Key(cmd, ui.KeyS)
	until(t, tt, o, "the refusal", func() bool { return st.saveErr != "" && !st.saving })
	settle(tt, o)
	if st.draft == nil || !tt.HasText("no folder /w/missing to write in") {
		t.Fatalf("missing folder: draft %v, texts %q", st.draft != nil, tt.Texts())
	}
}

func TestCmdNInAFileOpensADraftBesideIt(t *testing.T) {
	fs := newFakeFS(map[string]string{"/w/sub/a.md": "a"})
	a, tt, o := filesApp(t, fs)
	a.openFile(self, "/w/sub/a.md", "")
	until(t, tt, o, "the file loads", func() bool { st := a.files[a.tab]; return st != nil && st.ed != nil })
	settle(tt, o)
	tt.Key(cmd, ui.KeyN)
	settle(tt, o)
	st := a.files[a.tab]
	if st == nil || st.draft == nil || st.draft.folder != "/w/sub" {
		t.Fatalf("⌘N in a file opened %q", a.tab)
	}
	if !st.ed.Focused() {
		t.Fatal("the new draft does not have the caret")
	}
}

func TestProseAndCodeKeys(t *testing.T) {
	fs := newFakeFS(map[string]string{"/w/main.go": "package main\n\nfunc f() {\n\tx := 1\n}\n", "/w/list.md": "- one\n- two"})
	a, tt, o := filesApp(t, fs)

	// ⇥ nests a list item under the one above, ⇧⇥ brings it back.
	md := fileTabID(self, "/w/list.md")
	a.openFile(self, "/w/list.md", "")
	until(t, tt, o, "the list loads", func() bool { st := a.files[md]; return st != nil && st.ed != nil })
	settle(tt, o)
	st := a.files[md]
	st.ed.Select(len("- one\n- tw"), len("- one\n- tw"))
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if got := st.text(); got != "- one\n  - two" {
		t.Fatalf("⇥ on a list item gives %q", got)
	}
	tt.Type("o")
	if got := st.text(); got != "- one\n  - twoo" {
		t.Fatalf("the caret moved with the item: %q", got)
	}
	tt.Key(ui.Shift, ui.KeyTab)
	tt.Frame()
	if got := st.text(); got != "- one\n- twoo" {
		t.Fatalf("⇧⇥ gives %q", got)
	}

	// Code follows its own indentation: ⏎ keeps it, ⇥ inserts it.
	code := fileTabID(self, "/w/main.go")
	a.openFile(self, "/w/main.go", "")
	until(t, tt, o, "the code loads", func() bool { st := a.files[code]; return st != nil && st.ed != nil })
	settle(tt, o)
	st = a.files[code]
	end := len("package main\n\nfunc f() {\n\tx := 1")
	st.ed.Select(end, end)
	tt.Key(0, ui.KeyEnter)
	tt.Type("y := 2")
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyTab)
	tt.Type("z")
	if got := st.text(); got != "package main\n\nfunc f() {\n\tx := 1\n\ty := 2\n\t\tz\n}\n" {
		t.Fatalf("code keys gave %q", got)
	}
}

func TestFileReopensWithItsCaret(t *testing.T) {
	fs := newFakeFS(map[string]string{"/w/a.md": "one two three"})
	a, tt, o := filesApp(t, fs)
	id := fileTabID(self, "/w/a.md")
	a.openFile(self, "/w/a.md", "")
	until(t, tt, o, "the file loads", func() bool { st := a.files[id]; return st != nil && st.ed != nil })
	a.files[id].ed.Select(8, 8)
	a.close(id)
	a.bump()
	settle(tt, o)
	a.openFile(self, "/w/a.md", "")
	until(t, tt, o, "the file loads again", func() bool { st := a.files[id]; return st != nil && st.ed != nil })
	if at := a.files[id].ed.Cursor(); at != 8 {
		t.Fatalf("reopened at %d, want 8", at)
	}
}

func TestFileBrowserNewOpensADraftInTheFolderOnScreen(t *testing.T) {
	fs := newFakeFS(map[string]string{"notes/a.md": "a"})
	a, tt, o := filesApp(t, fs)
	a.openLauncher()
	a.launcherBrowse("mitosis", "notes")
	a.bump()
	settle(tt, o)
	if err := tt.Click("+ new"); err != nil {
		t.Fatalf("no + new in the file browser: %v (%q)", err, tt.Texts())
	}
	settle(tt, o)
	st := a.files[a.tab]
	if st == nil || st.draft == nil || st.machine != "mitosis" || st.draft.folder != "notes" || a.launcher.open {
		t.Fatalf("+ new opened %q", a.tab)
	}
	tt.Type("Week plan")
	tt.Key(cmd, ui.KeyS)
	until(t, tt, o, "the shared draft is written", func() bool { _, ok := fs.get("notes/week-plan.md"); return ok })
}

// fastMarkdown is Markdown typed at full speed, as steps: text, or "\n" for ⏎, which continues
// and ends lists. fastTyped is what the file then holds.
var fastMarkdown = []string{
	"# Fast typing notes", "\n", "\n",
	"- a", "\n", "b with `code` span", "\n", "\n",
	"1. b", "\n", "c", "\n", "\n",
	"- [ ] c", "\n", "d `x := 1`", "\n", "\n",
	"## Second heading", "\n",
	"plain line with `inline` and **bold**", "\n",
	"- a",
}

const fastTyped = "# Fast typing notes\n\n- a\n- b with `code` span\n1. b\n2. c\n- [ ] c\n- [ ] d `x := 1`\n## Second heading\nplain line with `inline` and **bold**\n- a"

// typeFast types the steps a frame a character (chunk 1), or a few characters an event, as a
// platform hands on keys that came between two frames; between steps, between runs it calls
// meanwhile with the step's index.
func typeFast(tt *ui.Tester, steps []string, chunk int, meanwhile func(i int)) {
	for i, step := range steps {
		if step == "\n" {
			tt.Key(0, ui.KeyEnter)
		} else {
			r := []rune(step)
			for at := 0; at < len(r); at += chunk {
				tt.Type(string(r[at:min(at+chunk, len(r))]))
			}
		}
		meanwhile(i)
	}
}

func TestFastTypingIntoADraftLosesNothing(t *testing.T) {
	for _, chunk := range []int{1, 3} {
		fs := newFakeFS(nil)
		a, tt, o := filesApp(t, fs)
		a.newDraft(self, "/w", "", "")
		settle(tt, o)
		st := a.files[a.tab]
		typeFast(tt, fastMarkdown, chunk, func(i int) {
			switch i {
			case 9:
				// ⌘S mid-list: typing goes on while the write is unanswered.
				tt.Key(cmd, ui.KeyS)
			case 12:
				// The answer lands between two keys: the draft becomes its file, its tab another.
				until(t, tt, o, "the draft is written", func() bool { return st.draft == nil })
			}
		})
		if got := st.text(); got != fastTyped {
			t.Fatalf("chunk %d: the draft holds\n%q\nwant\n%q", chunk, got, fastTyped)
		}
		a.show("chat")
		a.bump()
		until(t, tt, o, "the draft and the rest are written", func() bool {
			x, _ := fs.get("/w/fast-typing-notes.md")
			return st.draft == nil && !st.saving && x.content == fastTyped
		})
	}
}

func TestFastTypingIntoAMarkdownFileWhileItSavesLosesNothing(t *testing.T) {
	for _, chunk := range []int{1, 3} {
		fs := newFakeFS(map[string]string{"/w/fast.md": ""})
		a, tt, o := filesApp(t, fs)
		id := fileTabID(self, "/w/fast.md")
		a.openFile(self, "/w/fast.md", "")
		until(t, tt, o, "the file loads", func() bool { st := a.files[id]; return st != nil && st.ed != nil })
		settle(tt, o)
		st := a.files[id]
		inFlight := 0
		typeFast(tt, fastMarkdown, chunk, func(i int) {
			if i%4 == 3 {
				// A pause long enough for autosave: the write leaves, and typing goes on before
				// its answer is taken in.
				tt.Advance(autosaveDelay + 50*time.Millisecond)
				if st.saving {
					inFlight++
				}
			}
			if i%4 == 0 {
				drain(o) // now and then an answer lands between two keys
			}
		})
		if inFlight == 0 {
			t.Fatal("no write was under way while typing went on")
		}
		if got := st.text(); got != fastTyped {
			t.Fatalf("chunk %d: the file holds\n%q\nwant\n%q", chunk, got, fastTyped)
		}
		tt.Advance(autosaveDelay + 50*time.Millisecond)
		until(t, tt, o, "the last write", func() bool {
			x, _ := fs.get("/w/fast.md")
			return !st.saving && st.wait == nil && x.content == fastTyped
		})
		if st.conflict || st.saveErr != "" {
			t.Fatalf("chunk %d: conflict %v, error %q", chunk, st.conflict, st.saveErr)
		}
	}
}

func TestFileEditorRemadeByAThemeFlipKeepsTypingAndLeavesCleanly(t *testing.T) {
	fs := newFakeFS(map[string]string{"/w/a.md": "x"})
	a, tt, o := filesApp(t, fs)
	id := fileTabID(self, "/w/a.md")
	a.openFile(self, "/w/a.md", "")
	until(t, tt, o, "the file loads", func() bool { st := a.files[id]; return st != nil && st.ed != nil })
	settle(tt, o)
	tt.Type("a")
	tt.SetDark(true) // the stage is made anew, the editor with it
	tt.Type("b")
	tt.Key(cmd, ui.KeyZ)
	if got := a.files[id].text(); got != "ax" {
		t.Fatalf("after the flip, typing and undo give %q", got)
	}
	// Leaving it used to crash: the old mount's cleanup had taken the new one's context.
	a.show("chat")
	a.bump()
	until(t, tt, o, "leaving writes it", func() bool { x, _ := fs.get("/w/a.md"); return x.content == "ax" })
}
