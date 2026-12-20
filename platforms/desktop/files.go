package main

import (
	"cmp"
	"encoding/json"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// Writing a file is as quick as writing a note (docs/DESIGN.md, "Files and the editor"): a new
// file is a draft open at once in the folder on screen, named from its first line and written when
// it is left; an open file writes itself 800 ms after typing stops and when it is left, guarded by
// its modification time, so a file changed elsewhere is never written over.

// autosaveDelay is how long typing rests before an open file is written.
const autosaveDelay = 800 * time.Millisecond

// fileDraft is a new file not written yet.
type fileDraft struct {
	folder string          // where it goes: the folder on screen when it was made
	typed  string          // the name typed over the one its first line suggests
	taken  map[string]bool // the names in folder, which the suggestion steps around
	shown  string          // the name its tab says
}

// A draft's tab is a file tab in its folder under a name no file has: a NUL never is in a path.
const draftMark = "\x00draft-"

func isDraftTab(id string) bool {
	_, p, ok := parseFileTab(id)
	return ok && strings.HasPrefix(path.Base(p), draftMark)
}

// newDraft opens an empty editor in folder on machine, the caret in its text: no form, no create
// step. name, when given, is the name typed for it.
func (a *app) newDraft(machine, folder, name, side string) {
	a.ensurePaneMaps()
	machine = cmp.Or(machine, a.o.state.Self)
	a.draftSeq++
	id := fileTabID(machine, path.Join(cmp.Or(folder, "/"), draftMark+strconv.Itoa(a.draftSeq)))
	st := &filePaneState{machine: machine, path: folder, name: "untitled.md", zoom: 1,
		draft: &fileDraft{folder: folder, typed: name, taken: map[string]bool{}}}
	st.ed = a.textEditor(st, "")
	st.draft.shown = a.draftName(st)
	a.files[id] = st
	then(a.o, func(r FSList, err error) {
		if err != nil || st.draft == nil {
			return
		}
		for _, e := range r.Entries {
			st.draft.taken[e.Name] = true
		}
		st.draft.shown = a.draftName(st)
		a.bump()
	}, "fs.list", "machine", machine, "path", folder)
	if side != "" {
		a.place(a.active, side, id, false)
	} else {
		a.show(id)
	}
}

// newDraftHere opens a draft in the folder the file at hand is in.
func (a *app) newDraftHere() bool {
	st := a.files[a.tab]
	if a.home || a.overview || a.usageOpen || len(a.stack) > 0 || st == nil || st.ed == nil {
		return false
	}
	folder := path.Dir(st.path)
	if st.draft != nil {
		folder = st.draft.folder
	} else if st.machine == "mitosis" && folder == "." {
		folder = ""
	}
	a.newDraft(st.machine, folder, "", "")
	return true
}

// draftName is what a draft is written as: the name typed, else its first line's, stepped around
// the names its folder has.
func (a *app) draftName(st *filePaneState) string {
	if name := strings.TrimSpace(st.draft.typed); name != "" {
		return name
	}
	return freeName(suggestName(firstLines(st.text())), func(n string) bool { return st.draft.taken[n] })
}

// firstLines is the start of a text, as much as names it.
func firstLines(text string) string {
	if len(text) > 4096 {
		return text[:4096]
	}
	return text
}

// text is the file's text as it is now.
func (st *filePaneState) text() string {
	if st.ed != nil {
		return st.ed.Buffer.String()
	}
	return st.content
}

// signal is what the file's header follows: its saving, failing and conflicts.
func (st *filePaneState) signal() *ui.Signal[int] {
	if st.rev == nil {
		st.rev = ui.NewSignal(0)
	}
	return st.rev
}

func (st *filePaneState) changed() { st.signal().Set(st.signal().Peek() + 1) }

// pending says the file has what is not written yet, or could not be.
func (st *filePaneState) pending() bool {
	if st.draft != nil {
		return strings.TrimSpace(st.text()) != ""
	}
	return st.wait != nil || st.saving || st.conflict || st.saveErr != ""
}

// textEditor makes the editor of a text file over text.
func (a *app) textEditor(st *filePaneState, text string) *editor.State {
	ed := editorOn(st, editor.NewBuffer(text))
	st.seen = ed.Buffer.Version()
	return ed
}

// editorOn is the editor of a text file over buf: Markdown in Orb Sans 15 with its lists, headings
// and code set apart; code in Term Curly 13, numbered, indented as the file itself is.
func editorOn(st *filePaneState, buf *editor.Buffer) *editor.State {
	ed := &editor.State{Buffer: buf}
	st.prose = st.draft != nil || isMarkdown(st.name)
	ed.Buffer.SetLanguage(editor.LanguageFor(st.name))
	ed.SoftWrap, ed.FitContent, ed.NoFolding, ed.NoIndentGuides, ed.NoActiveLine = true, true, true, true, true
	ed.Indent, ed.Label, ed.Bindings = editor.IndentDetect, st.name, appKeys()
	if st.prose {
		ed.Font, ed.LineHeight = editor.Font{Family: human, Size: 15}, 1.6
		ed.LineNumbers, ed.NoAutoClose = editor.LineNumbersOff, true
		ed.OnInput = func(ev editor.InputEvent) bool { return proseKey(ed, ev) }
	} else {
		ed.Font, ed.LineHeight = editor.Font{Family: machine, Size: 13}, 1.6
	}
	return ed
}

// appKeys leave the app the keys it acts on everywhere, which code editors would take.
func appKeys() []editor.Binding {
	var out []editor.Binding
	for _, k := range []struct {
		mods ui.Modifiers
		key  ui.Key
	}{
		{cmd, ui.KeyD}, {cmd | ui.Shift, ui.KeyD}, {cmd, ui.KeyK}, {cmd, ui.KeyN}, {cmd, ui.KeyT},
		{cmd | ui.Shift, ui.KeyT}, {cmd, ui.KeyW}, {cmd | ui.Shift, ui.KeyW}, {cmd, ui.KeyB}, {cmd, ui.KeyP},
		{cmd, ui.KeyR}, {cmd, ui.KeyS}, {cmd, ui.KeyComma}, {cmd, ui.KeyPeriod},
	} {
		out = append(out, editor.Binding{Mods: k.mods, Key: k.key, Command: editor.NoCommand})
	}
	return out
}

// proseKey continues and ends Markdown lists on ⏎, and moves list items in and out on ⇥ and ⇧⇥.
func proseKey(ed *editor.State, ev editor.InputEvent) bool {
	if ev.Kind != editor.InputKeyDown || ev.Key != ui.KeyEnter && ev.Key != ui.KeyTab {
		return false
	}
	sel := ed.Selection()
	if sel.Anchor != sel.Head || len(ed.Selections()) != 1 {
		return false
	}
	buf := ed.Buffer
	at := buf.Pos(sel.Head)
	line, start := buf.Line(at.Line), sel.Head-at.Col
	switch {
	case ev.Key == ui.KeyEnter && ev.Mods == 0:
		insert, end, ok := continueList(line, at.Col)
		if !ok || inFence(buf.Slice(0, start)) {
			return false
		}
		if end {
			replaceText(ed, start, start+len(line), "")
		} else {
			ed.Insert(insert)
		}
		return true
	case ev.Key == ui.KeyTab && (ev.Mods == 0 || ev.Mods == ui.Shift):
		it, ok := parseListItem(line)
		if !ok || inFence(buf.Slice(0, start)) {
			return false
		}
		var above []string
		for i := max(0, at.Line-200); i < at.Line; i++ {
			above = append(above, buf.Line(i))
		}
		indent, ok := shiftItem(above, line, ev.Mods == 0)
		if !ok {
			return true // an item that can go no further stays where it is
		}
		replaceText(ed, start, start+len(it.indent), indent)
		caret := max(start+len(indent), sel.Head+len(indent)-len(it.indent))
		ed.Select(caret, caret)
		return true
	}
	return false
}

// replaceText replaces bytes start to end of the editor's text with text, as one step of undo.
func replaceText(ed *editor.State, start, end int, text string) {
	ed.Select(start, end)
	switch {
	case text != "":
		ed.Insert(text)
	case end > start:
		ed.Run(editor.Backspace)
	}
}

// editorThemes are the editor's colours for each palette: the app's own, syntax as quiet as the
// rest of Orb (keywords in weight, strings and numbers in mute, comments in meta).
var (
	editorThemes   = map[*palette]*editor.Theme{}
	editorThemesMu sync.Mutex
)

func editorTheme(pal *palette) *editor.Theme {
	editorThemesMu.Lock()
	defer editorThemesMu.Unlock()
	if t := editorThemes[pal]; t != nil {
		return t
	}
	t := &editor.Theme{
		Background: pal.panel, Text: pal.fg, LineNumber: pal.faint, ActiveLineNumber: pal.meta,
		ActiveLine: pal.panel, Selection: pal.fg.Alpha(0.18), InactiveSelection: pal.fg.Alpha(0.1), Cursor: pal.amber,
		MatchingBracket: s.Transparent, Match: pal.amber.Alpha(0.22), CurrentMatch: pal.amber.Alpha(0.45),
		Occurrence: pal.fg.Alpha(0.08), IndentGuide: pal.track, ActiveIndentGuide: pal.track, WrapGuide: pal.track,
		Whitespace: pal.faint, Error: pal.ruptureInk, Warning: pal.amber, Info: pal.meta, Hint: pal.faint,
		Added: pal.plus, Deleted: pal.minus, Modified: pal.amber,
	}
	for k := range t.Tokens {
		t.Tokens[k].Color = pal.fg
	}
	for _, k := range []editor.TokenKind{editor.TokenString, editor.TokenNumber, editor.TokenConstant, editor.TokenEscape, editor.TokenRegexp, editor.TokenLink} {
		t.Tokens[k].Color = pal.mute
	}
	for _, k := range []editor.TokenKind{editor.TokenComment, editor.TokenPunctuation, editor.TokenMeta} {
		t.Tokens[k].Color = pal.meta
	}
	t.Tokens[editor.TokenCode].Color = pal.mute
	t.Tokens[editor.TokenDeleted].Color = pal.minus
	t.Tokens[editor.TokenInserted].Color = pal.plus
	t.Tokens[editor.TokenInvalid].Color = pal.ruptureInk
	t.Tokens[editor.TokenKeyword].Bold = true
	t.Tokens[editor.TokenHeading].Bold = true
	t.Tokens[editor.TokenStrong].Bold = true
	t.Tokens[editor.TokenEmphasis].Italic = true
	editorThemes[pal] = t
	return t
}

// Markdown headings at their sizes, in Orb Sans semibold.
var headingSize = [7]float32{0, 22, 18.5, 16.5, 15, 15, 15}

// markProse sets a Markdown file's headings at their sizes, its fenced code in Term Curly on a
// raised ground, and its code spans on the recessed one of inline code.
func markProse(ed *editor.State, pal *palette) {
	text := ed.Buffer.String()
	if len(text) > 1<<20 {
		return
	}
	m := markdownMarks(text)
	var styles []editor.LineStyle
	for line, level := range m.headings {
		styles = append(styles, editor.LineStyle{Line: line, Font: editor.Font{Size: headingSize[level], Weight: strong}, LineHeight: 1.4})
	}
	var grounds []editor.LineBackground
	for _, line := range m.code {
		styles = append(styles, editor.LineStyle{Line: line, Font: editor.Font{Family: machine, Size: 13}, LineHeight: 1.85})
		if n := len(grounds); n > 0 && grounds[n-1].Last == line-1 {
			grounds[n-1].Last = line
		} else {
			grounds = append(grounds, editor.LineBackground{First: line, Last: line, Color: pal.float()})
		}
	}
	spans := make([]editor.TextBackground, 0, len(m.spans))
	for _, sp := range m.spans {
		spans = append(spans, editor.TextBackground{Start: sp[0], End: sp[1], Color: pal.recessed})
	}
	ed.SetLineStyles(styles)
	ed.LineBackgrounds, ed.TextBackgrounds = grounds, spans
	ed.Refresh()
}

// edited follows an edit of a file: a draft's suggested name, a Markdown file's marks, and the
// write autosave waits for.
func (a *app) edited(id string, st *filePaneState) {
	if st.ed == nil {
		return
	}
	v := st.ed.Buffer.Version()
	if st.prose {
		markProse(st.ed, p())
	}
	if st.draft != nil {
		if name := a.draftName(st); name != st.draft.shown {
			st.draft.shown = name
			a.bump() // the tab and the sidebar say the new name
		}
		st.seen = v
		return
	}
	if v == st.seen {
		return
	}
	st.seen = v
	if st.wait != nil {
		st.wait()
	}
	before := st.wait != nil
	st.wait = a.after(autosaveDelay, func() {
		st.wait = nil
		a.write(id, st, false)
	})
	if !before {
		st.changed()
	}
}

// after runs fn on the main thread once d has passed, by the window's clock.
func (a *app) after(d time.Duration, fn func()) func() {
	if a.tileClock != nil {
		return a.tileClock.After(d, fn)
	}
	t := time.AfterFunc(d, func() { a.o.update(fn) })
	return func() { t.Stop() }
}

// writeJob is one write of a file's text.
type writeJob struct {
	machine, path string
	content       string
	mod           int64 // the modification time it was read at; 0 writes over whatever is there
	fresh         bool  // a draft: its name steps around what its folder has by then
}

// writeFile writes j and waits for the answer, so never on the main thread but at quitting. It
// returns where the text went.
func (o *Orb) writeFile(j writeJob) (string, FSWrite, error) {
	target := j.path
	if j.fresh {
		dir, name := path.Split(target)
		listed := strings.TrimSuffix(dir, "/")
		if dir == "/" {
			listed = dir
		}
		taken := map[string]bool{}
		if raw, err := o.ask("fs.list", "machine", j.machine, "path", listed); err == nil {
			var l FSList
			if json.Unmarshal(raw, &l) == nil {
				for _, e := range l.Entries {
					taken[e.Name] = true
				}
			}
		}
		target = dir + freeName(name, func(n string) bool { return taken[n] })
	}
	var r FSWrite
	raw, err := o.ask("fs.write", "machine", j.machine, "path", target, "content", j.content, "binary", false, "mod_time", j.mod)
	if err == nil && len(raw) > 0 && string(raw) != "null" {
		err = json.Unmarshal(raw, &r)
	}
	return target, r, err
}

// job is the write st's text needs now, false when it needs none: an empty draft leaves nothing,
// an unchanged file is not written again (unless keep is set: keep mine, over a conflict).
func (a *app) job(st *filePaneState, keep bool) (writeJob, bool) {
	if st.ed == nil || st.binary {
		return writeJob{}, false
	}
	j := writeJob{machine: st.machine, path: st.path, content: st.text(), mod: st.modTime}
	switch {
	case st.draft != nil:
		if strings.TrimSpace(j.content) == "" {
			return j, false
		}
		j.path, j.mod, j.fresh = draftPath(st.draft.folder, a.draftName(st), st.machine == "mitosis"), 0, true
	case keep:
		j.mod = 0
	case st.conflict || j.content == st.savedContent:
		return j, false
	}
	return j, true
}

// write writes a file now, or once the write under way is done.
func (a *app) write(id string, st *filePaneState, keep bool) {
	if st.saving {
		st.again = st.again || !keep
		return
	}
	j, ok := a.job(st, keep)
	if !ok {
		st.changed()
		return
	}
	st.saving, st.again, st.saveErr = true, false, ""
	st.changed()
	o := a.o
	go func() {
		target, r, err := o.writeFile(j)
		o.update(func() { a.wrote(id, st, j, target, r, err) })
	}()
}

// wrote takes in the answer to a write: a draft becomes the file it was written as, a conflict
// says so and waits for reload or keep mine, and typing that went on meanwhile is written next.
func (a *app) wrote(id string, st *filePaneState, j writeJob, target string, r FSWrite, err error) {
	st.saving = false
	defer st.changed()
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "conflict") {
			st.conflict = true
			return
		}
		st.saveErr = writeError(err, target)
		return
	}
	st.conflict = false
	st.savedContent, st.content, st.modTime, st.size = j.content, j.content, r.ModTime, r.Size
	if st.draft != nil {
		st.draft = nil
		st.path, st.name = target, path.Base(target)
		st.ed.Label = st.name
		a.recordRecentFile(st.machine, target)
		if a.files[id] == st {
			id = a.retab(id, fileTabID(st.machine, target))
		}
		st.seen = st.ed.Buffer.Version()
	}
	if st.again || a.files[id] == st && st.text() != st.savedContent && st.wait == nil {
		st.again = false
		a.write(id, st, false)
	}
}

// writeError says why a write failed in a few words, as the header has room for.
func writeError(err error, target string) string {
	msg := err.Error()
	if strings.Contains(msg, "no such file or directory") {
		return "no folder " + tidy(path.Dir(target)) + " to write in"
	}
	return "not saved: " + msg
}

// retab moves a draft's tab to the file it was written as, where it is shown; the editor, its
// caret and undo go with it.
func (a *app) retab(old, id string) string {
	for _, ws := range a.workspaces {
		if ws == nil || ws.root == nil {
			continue
		}
		for _, t := range ws.root.tiles(nil) {
			if t.tab == old {
				t.tab = id
			}
			for i, tab := range t.tabs {
				if tab == old {
					t.tabs[i] = id
				}
			}
		}
	}
	if a.files[id] != nil && a.files[id] != a.files[old] {
		a.forget(id)
	}
	a.files[id] = a.files[old]
	delete(a.files, old)
	if since, ok := a.clientSince[old]; ok {
		a.clientSince[id] = since
		delete(a.clientSince, old)
	}
	for i, k := range a.sbHeld {
		if k == old {
			a.sbHeld[i] = id
		}
	}
	if sc := a.scrolls["file:"+old]; sc != nil {
		a.scrolls["file:"+id] = sc
		delete(a.scrolls, "file:"+old)
	}
	if a.tab == old {
		a.tab = id
	}
	a.saveTiles()
	a.bump()
	return id
}

// saveFilePane writes a file now (⌘S, leaving it); keep writes over a file changed elsewhere.
func (a *app) saveFilePane(id string, keep bool) {
	st := a.files[id]
	if st == nil {
		return
	}
	if st.wait != nil {
		st.wait()
		st.wait = nil
	}
	a.write(id, st, keep)
}

// reloadFile reads a file changed elsewhere again: its text replaces the one edited here as one
// step that undo takes back.
func (a *app) reloadFile(id string, st *filePaneState) {
	then(a.o, func(r FSRead, err error) {
		defer st.changed()
		if err != nil {
			st.saveErr = "could not reload: " + err.Error()
			return
		}
		st.conflict, st.saveErr = false, ""
		st.savedContent, st.content, st.modTime, st.size = r.Content, r.Content, r.ModTime, r.Size
		if st.ed != nil {
			st.ed.Buffer.Set(r.Content)
			st.seen = st.ed.Buffer.Version()
		}
	}, "fs.read", "machine", st.machine, "path", st.path)
}

// fileAtHand is the file or draft the keys are in, "" when none.
func (a *app) fileAtHand() string {
	if a.home || !isFileTab(a.tab) {
		return ""
	}
	return a.tab
}

// leaveFile writes a file or draft the keys just left; an empty draft left for another tab goes.
func (a *app) leaveFile(id string) {
	st := a.files[id]
	if st == nil || st.ed == nil {
		return
	}
	if st.draft != nil && strings.TrimSpace(st.text()) == "" {
		if a.tab != id {
			a.close(id)
			a.bump()
		}
		return
	}
	a.saveFilePane(id, false)
}

// leaveFiles writes every draft and file with typing not written yet, as the app goes to the
// background.
func (a *app) leaveFiles() {
	for id, st := range a.files {
		if st.draft != nil || st.wait != nil {
			a.saveFilePane(id, false)
		}
	}
}

// flushFiles writes what drafts and files hold, waiting up to limit: the app is quitting.
func (a *app) flushFiles(limit time.Duration) {
	type done struct {
		id     string
		st     *filePaneState
		j      writeJob
		target string
		r      FSWrite
		err    error
	}
	var jobs []done
	for id, st := range a.files {
		if st.wait != nil {
			st.wait()
			st.wait = nil
		}
		if j, ok := a.job(st, false); ok && !st.saving {
			jobs = append(jobs, done{id: id, st: st, j: j})
		}
	}
	if len(jobs) == 0 {
		return
	}
	var wg sync.WaitGroup
	for i := range jobs {
		wg.Go(func() { jobs[i].target, jobs[i].r, jobs[i].err = a.o.writeFile(jobs[i].j) })
	}
	finished := make(chan struct{})
	go func() { wg.Wait(); close(finished) }()
	select {
	case <-finished:
	case <-time.After(limit):
		return
	}
	for _, d := range jobs {
		if d.err != nil {
			continue
		}
		// Written: the next flush (the window closing after the quit began) finds nothing to write,
		// and a draft's tab is its file's, which the next launch brings back.
		d.st.savedContent, d.st.modTime = d.j.content, d.r.ModTime
		if d.st.draft != nil {
			d.st.draft, d.st.path, d.st.name = nil, d.target, path.Base(d.target)
			a.retab(d.id, fileTabID(d.st.machine, d.target))
		}
	}
}

// fileHeader is a file's header: where it is (its device diamond, device and folder), and at
// right what became of its writing, then its menu.
func (a *app) fileHeader(id string, st *filePaneState) {
	c := ui.Current()
	pal := p()
	tb := c.TitleBar().Get()
	right := float32(16)
	if a.corner && tb.Right > 0 {
		right = tb.Right + 12
	}
	bar := ui.Row().Key("filehead:"+id).Group().Style(
		s.Width(s.Fill), s.Height(52), s.Padding(0, right, 0, logPad), s.Gap(10), s.Align(s.Center), s.NoShrink(true),
	).DragWindow()
	bar.Children(func() {
		dir := path.Dir(st.path)
		if st.draft != nil {
			dir = st.draft.folder
		}
		if dir == "." {
			dir = ""
		}
		where := a.machineLabel(st.machine)
		if st.machine == "mitosis" {
			feather(icShared, 13, pal.meta)
		} else {
			diamond(hue(a.o.hue(st.machine), pal.fg), 8)
		}
		ui.Text(strings.Join(nonEmpty(where, folderOf(dir)), " · ")).Style(s.Shrink(1), s.MinWidth(0), s.FontSize(13), s.TextColor(pal.meta), s.SingleLine(true), s.Ellipsis("…")).
			Tooltip(cmp.Or(tidy(dir), where))
		ui.Spacer()
		ui.DynamicOn(st.signal().Get, func(int) { a.fileStatus(id, st) })
		more := iconButton("file-more:"+id, "more", "File")
		more.Menu(panelMenu(func(m *ui.Menu) { a.fileMenu(m, id, st) }))
	})
	a.tileMenu(bar)
}

// fileStatus says what became of a file's writing: saved (faint), saving, or in red ink why it
// could not be written; a file changed elsewhere offers reload, or keep mine.
func (a *app) fileStatus(id string, st *filePaneState) {
	pal := p()
	quiet := func(text string, ink s.Color) ui.Element {
		return ui.Text(text).Style(s.FontSize(secondary), s.TextColor(ink), s.SingleLine(true), s.NoShrink(true))
	}
	act := func(text string, fn func()) {
		// The text keeps the keys: undo takes a reload back at once. The ground under the pointer
		// reaches past the word without moving it.
		e := hover(ui.Row().Key("act:"+text).KeepFocus().Style(s.Padding(2, 4), s.Margin(0, -4), s.Radius(rowR)), pal.recessed).Children(func() {
			ui.Text(text).Style(s.FontSize(secondary), s.FontWeight(s.Weight(medium)), s.TextColor(pal.ruptureInk), s.SingleLine(true))
		})
		onPress(e, func() { fn(); a.bump() })
	}
	switch {
	case st.conflict:
		where := "another device"
		if st.machine != "mitosis" {
			where = a.deviceName(st.machine)
		}
		ui.Row().Key("conflict").Style(s.Align(s.Center), s.NoShrink(true)).Children(func() {
			quiet("changed on "+where+":", pal.ruptureInk).Style(s.MarginEnd(4))
			act("reload", func() { a.reloadFile(id, st) })
			quiet(", or", pal.ruptureInk).Style(s.MarginEnd(4))
			act("keep mine", func() { a.saveFilePane(id, true) })
		})
	case st.saveErr != "":
		ui.Text(st.saveErr).Style(s.Shrink(1), s.MinWidth(0), s.FontSize(secondary), s.TextColor(pal.ruptureInk), s.SingleLine(true), s.Ellipsis("…")).Tooltip(st.saveErr)
	case st.saving || st.wait != nil:
		quiet("saving", pal.meta)
	case st.draft != nil || st.ed == nil:
	default:
		quiet("saved", pal.faint)
	}
}

// fileMenu is the header's menu: a new file beside this one, the file elsewhere, the tile's layout.
func (a *app) fileMenu(m *ui.Menu, id string, st *filePaneState) {
	x := a.building
	if x != nil {
		a.activate(x)
	}
	m.Item("New file").Shortcut(cmd, ui.KeyN).OnClick(func() { a.newDraftHere(); a.bump() })
	if st.draft == nil {
		m.Item("Open externally").OnClick(func() { a.openExternally(st) })
	}
	m.Separator()
	if x != nil {
		a.appendTileLayoutItems(m, x, a.root != nil && !a.root.leaf())
		m.Separator()
	}
	m.Item("Close").Shortcut(cmd, ui.KeyW).OnClick(func() { a.close(id); a.bump() })
}

// textBody is a text file's page: its name as a quiet line (a draft's to edit, its first line's
// suggestion until one is typed), then its text; Markdown in the reading column, code across.
func (a *app) textBody(id string, st *filePaneState, x *tile) {
	pal := p()
	if st.mounted {
		// Each mount takes a State of its own over the same buffer (its text, version and undo),
		// the caret carried over. MyGo makes a remade part of the view before it disposes of the
		// part it replaces, so a State mounted again (the theme flipped, a draft written as its
		// file) had the old mount's cleanup take the new one's context, root and buffer watch,
		// and leaving the file then crashed as its editor lost the focus.
		next := editorOn(st, st.ed.Buffer)
		next.SetSelections(st.ed.Selections()...)
		st.ed = next
	}
	st.mounted = true
	ed := st.ed
	ed.Theme = editorTheme(pal)
	if st.prose {
		markProse(ed, pal)
	}
	ui.Watch(func() uint64 { return ed.Version() }, func(uint64, uint64) { a.edited(id, st) })
	ui.ScrollView().Key("code-scroll:"+id).TrackScroll(a.scrollFor("file:"+id)).Style(s.Grow(1), s.Basis(0), s.Width(s.Fill)).Children(func() {
		col := ui.Column().Style(s.Width(s.Fill), s.Gap(14), s.Padding(6, logPad, 96))
		if st.prose {
			col.Style(s.MaxWidth(logWidth+2*logPad), s.Margin(0, s.AutoMargin))
		}
		col.Children(func() {
			a.fileName(id, st)
			el := editor.View(ed).Key("editor:" + id).Style(s.Width(s.Fill))
			if x == a.active && !a.carouselNeighbor {
				el.AutoFocus(ui.FocusOptions{PreventScroll: true})
			}
		})
	})
}

// fileName is the quiet line above a file's text: a draft's name to type, else the file's.
func (a *app) fileName(id string, st *filePaneState) {
	pal := p()
	// The name starts where the text does: prose 8 into the editor, past its margin.
	line := s.Of(s.Font(machine), s.FontSize(13), s.TextColor(pal.meta), s.SingleLine(true), s.PaddingStart(map[bool]float32{true: 8}[st.prose]))
	if st.draft == nil {
		ui.Text(st.name).Style(line).Tooltip(tidy(st.path))
		return
	}
	d := st.draft
	sig := a.strSig("draftname:"+id, &d.typed)
	in := ui.TextInputBase(sig).Placeholder(func() string {
		_ = st.ed.Version()
		return freeName(suggestName(firstLines(st.ed.Buffer.String())), func(n string) bool { return d.taken[n] })
	})
	in.Key("draftname:"+id).Label("Name").Style(line, s.Width(s.Fill), s.Padding(0, 0, 0, 8), s.Background(s.Transparent), s.BorderWidth(0),
		s.PlaceholderColor(pal.faint), s.CaretColor(pal.amber))
	in.OnChange(func() {
		d.typed = sig.Peek()
		if name := a.draftName(st); name != d.shown {
			d.shown = name
			a.bump()
		}
	})
}
