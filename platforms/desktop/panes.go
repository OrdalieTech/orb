package main

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

const (
	fileTabPrefix = "file:"
	termTabPrefix = "term:"
)

// fileTabID encodes a file tab ID for a machine (peer ID, self, or "mitosis") and path.
func fileTabID(machine, p string) string {
	return fileTabPrefix + machine + "|" + p
}

// parseFileTab decodes a file tab ID into its machine and path.
func parseFileTab(id string) (machine, p string, ok bool) {
	rest, ok := strings.CutPrefix(id, fileTabPrefix)
	if !ok {
		return "", "", false
	}
	machine, p, ok = strings.Cut(rest, "|")
	if !ok || p == "" {
		return "", "", false
	}
	return machine, p, true
}

func isFileTab(id string) bool {
	_, _, ok := parseFileTab(id)
	return ok
}

func termTabID(id string) string {
	return termTabPrefix + id
}

func isTermTab(id string) bool {
	return strings.HasPrefix(id, termTabPrefix) && len(id) > len(termTabPrefix)
}

func isClientTab(id string) bool {
	return isFileTab(id) || isTermTab(id)
}

// clickSplit returns the split side requested by modifier keys held during a click:
// Alt+Shift -> "bottom", Alt -> "right", none -> "".
func clickSplit(e ui.Element) string {
	return splitForMods(ui.Current().Modifiers())
}

func splitForMods(mods ui.Modifiers) string {
	if mods&(ui.Alt|ui.Shift) == ui.Alt|ui.Shift {
		return "bottom"
	}
	if mods&ui.Alt != 0 {
		return "right"
	}
	return ""
}

// filePaneState caches the open buffer and media state for a file tab.
type filePaneState struct {
	mounted      bool // its editor was mounted: the next mount takes a State of its own
	machine      string
	path         string // a draft's folder, until it is written
	name         string
	size         int64
	content      string // the text read, which the editor starts from
	savedContent string // the text the file holds, as last read or written
	modTime      int64  // its modification time then, which a write expects to find
	binary       bool
	mime         string
	loading      bool
	saving       bool
	conflict     bool // it changed elsewhere since: reload, or keep mine
	err          string
	saveErr      string // why the last write failed
	bitmap       *ui.Bitmap
	video        *ui.VideoPlayer
	rawBytes     []byte
	tempPath     string
	zoom         float32

	ed    *editor.State   // the text, its caret, undo and find; nil for media
	prose bool            // edited as Markdown
	draft *fileDraft      // a new file not written yet
	seen  uint64          // the buffer's version autosave last followed
	wait  func()          // cancels the write waiting for typing to stop
	again bool            // typed on while a write was under way
	rev   *ui.Signal[int] // what the header says changed
}

// termPaneState holds the target machine and working directory of a standalone terminal tab.
type termPaneState struct {
	peer string
	cwd  string
}

type recentFile struct {
	Machine string
	Path    string
}

func (a *app) ensurePaneMaps() {
	if a.files == nil {
		a.files = map[string]*filePaneState{}
	}
	if a.terms == nil {
		a.terms = map[string]*termPaneState{}
	}
}

// openFile opens a file on machine (peer ID, self, or "mitosis") in a tab, or in a split when
// splitSide is "right" or "bottom".
func (a *app) openFile(machine, filePath, splitSide string) {
	a.ensurePaneMaps()
	if machine == "" {
		machine = a.o.state.Self
	}
	id := fileTabID(machine, filePath)
	if a.files[id] == nil {
		a.files[id] = &filePaneState{
			machine: machine,
			path:    filePath,
			name:    path.Base(filePath),
			zoom:    1,
		}
		a.loadFilePane(id)
	}
	a.recordRecentFile(machine, filePath)
	if splitSide != "" {
		a.place(a.active, splitSide, id, false)
	} else {
		a.show(id)
	}
}

func (a *app) recordRecentFile(machine, filePath string) {
	rf := recentFile{Machine: machine, Path: filePath}
	a.recentFiles = slices.DeleteFunc(a.recentFiles, func(x recentFile) bool { return x == rf })
	a.recentFiles = append([]recentFile{rf}, a.recentFiles...)
	if len(a.recentFiles) > 20 {
		a.recentFiles = a.recentFiles[:20]
	}
}

// openTerm opens a standalone terminal tab for peer in cwd (or in a split if splitSide != "").
func (a *app) openTerm(peer, cwd, splitSide string) {
	a.ensurePaneMaps()
	if peer == "" {
		peer = a.o.state.Self
	}
	a.termSeq++
	id := termTabID(fmt.Sprintf("%d", a.termSeq))
	a.terms[id] = &termPaneState{peer: peer, cwd: cwd}
	if splitSide != "" {
		a.place(a.active, splitSide, id, false)
	} else {
		a.show(id)
	}
}

// then unmarshals on the RPC goroutine. Only the player needs to be created on the UI thread.
type fileReply struct {
	FSRead
	raw       []byte
	bitmap    *ui.Bitmap
	svg       *ui.SVG
	animation ui.VideoDecoder
}

func (r *fileReply) UnmarshalJSON(b []byte) error {
	if err := json.Unmarshal(b, &r.FSRead); err != nil {
		return err
	}
	ext := strings.ToLower(path.Ext(cmp.Or(r.Name, r.Path)))
	if !r.Binary {
		if (ext == ".svg" || r.MIME == "image/svg+xml") && r.Content != "" {
			r.svg, _ = ui.ParseSVG([]byte(r.Content))
		}
		return nil
	}
	raw, err := base64.StdEncoding.DecodeString(r.Content)
	if err != nil {
		return fmt.Errorf("could not decode binary file: %w", err)
	}
	r.Content = ""
	switch ext {
	case ".gif":
		r.animation, _ = ui.NewGIFDecoder(raw)
	case ".apng":
		r.animation, _ = ui.NewAPNGDecoder(raw)
	}
	if r.animation != nil {
		return nil
	}
	if isImageExt(ext) || strings.HasPrefix(r.MIME, "image/") {
		r.bitmap, err = ui.DecodeBitmap(raw)
		if err != nil {
			return fmt.Errorf("could not decode image: %w", err)
		}
	} else {
		r.raw = raw
	}
	return nil
}

func (a *app) loadFilePane(id string) {
	a.ensurePaneMaps()
	st := a.files[id]
	if st == nil {
		machine, p, ok := parseFileTab(id)
		if !ok {
			return
		}
		st = &filePaneState{
			machine: machine,
			path:    p,
			name:    path.Base(p),
			zoom:    1,
		}
		a.files[id] = st
	}
	if st.loading {
		return
	}
	st.loading = true
	st.err = ""
	st.conflict = false
	then(a.o, func(r fileReply, err error) {
		if a.files[id] != st {
			return
		}
		st.loading = false
		if err != nil {
			st.err = err.Error()
			return
		}
		st.name = cmp.Or(r.Name, path.Base(st.path))
		st.size = r.Size
		st.modTime = r.ModTime
		st.binary = r.Binary
		st.mime = r.MIME
		st.content, st.savedContent = r.Content, r.Content
		st.bitmap, st.rawBytes, st.tempPath = r.bitmap, r.raw, ""
		if !st.binary {
			// The file reopens with the caret where it was left.
			st.ed = a.textEditor(st, r.Content)
			if at, ok := a.carets[id]; ok {
				st.ed.Select(at, at)
			}
		}
		if st.video != nil {
			st.video.Close()
			st.video = nil
		}
		if r.animation != nil {
			st.video, err = ui.NewVideoPlayer(r.animation)
			if err != nil {
				st.err = err.Error()
				return
			}
			st.video.SetLoop(true)
		}
	}, "fs.read", "machine", st.machine, "path", st.path)
}

func isImageExt(ext string) bool {
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".apng", ".bmp":
		return true
	}
	return false
}

func isVideoExt(ext string) bool {
	switch ext {
	case ".mp4", ".mov", ".webm", ".mkv":
		return true
	}
	return false
}

// clientTabMeta returns the display title, tooltip, and machine hue (-1 for shared/none) for a
// file: or term: tab.
func (a *app) clientTabMeta(id string) (title, tip string, hue int, dirty bool) {
	if machine, p, ok := parseFileTab(id); ok {
		name := path.Base(p)
		whereName := a.machineLabel(machine)
		if machine == "mitosis" {
			hue = -1
		} else {
			hue = a.o.hue(machine)
		}
		st := a.files[id]
		if st != nil && st.draft != nil {
			name, p = a.draftName(st), path.Join(st.draft.folder, a.draftName(st))
		}
		if st != nil && !st.binary {
			dirty = st.pending()
		}
		return name, name + "\n" + whereName + " · " + tidy(p), hue, dirty
	}
	if isTermTab(id) {
		tp := a.terms[id]
		if tp == nil {
			return "terminal", "Terminal", -1, false
		}
		whereName := a.machineLabel(tp.peer)
		dir := cmp.Or(tidy(tp.cwd), "~")
		return "term · " + path.Base(dir), "Terminal · " + whereName + " · " + dir, a.o.hue(tp.peer), false
	}
	return id, id, -1, false
}

func (a *app) machineLabel(machine string) string {
	if machine == "mitosis" {
		return "Mitosis shared"
	}
	if machine == "" || machine == a.o.state.Self {
		return device
	}
	return a.machineName(machine)
}

// filePane renders a file, markdown, image, or video tab inside a tile.
func (a *app) filePane(id string, x *tile) {
	a.ensurePaneMaps()
	st := a.files[id]
	if st == nil {
		a.loadFilePane(id)
		st = a.files[id]
	}
	if m, fp, ok := parseFileTab(id); ok && st.draft == nil {
		st.machine, st.path = cmp.Or(st.machine, m), cmp.Or(st.path, fp)
	}
	pal := p()
	ext := strings.ToLower(path.Ext(st.name))
	if st.ed == nil && !st.binary && !st.loading && st.err == "" && st.bitmap == nil && st.video == nil {
		st.ed = a.textEditor(st, st.content)
	}

	if x == a.active {
		ui.Shortcut(cmd, ui.KeyS, func() { a.saveFilePane(id, false) })
	}

	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(pal.bg)).Children(func() {
		a.fileHeader(id, st)
		switch {
		case st.loading && st.ed == nil && st.bitmap == nil && st.video == nil:
			ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
				ui.Text("Loading "+st.name+"…").Style(style.FontSize(small), style.TextColor(pal.meta))
			})
		case st.err != "":
			ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Padding(20, logPad), style.Gap(10), style.Align(style.Start)).Children(func() {
				ui.Text(st.err).Style(style.FontSize(small), style.TextColor(pal.ruptureInk))
				if link("Try again", "") {
					a.loadFilePane(id)
				}
			})
		case st.video != nil:
			ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Justify(style.Center), style.Align(style.Center), style.Padding(16)).Children(func() {
				ui.Video(st.video).Fit(ui.Contain).Key("vid:"+id).Style(style.MaxWidth(style.Percent(95)), style.MaxHeight(style.Percent(90)))
			})
		case st.bitmap != nil:
			a.imagePaneBody(id, st)
		case st.binary && (isVideoExt(ext) || strings.HasPrefix(st.mime, "video/")):
			a.videoPaneBody(st)
		case st.binary:
			ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Justify(style.Center), style.Align(style.Center), style.Gap(10)).Children(func() {
				feather(fileKindIcon(st.name, false), 32, pal.meta)
				ui.Text(st.name).Style(style.FontSize(15), style.FontWeight(style.Weight(strong)), style.TextColor(pal.fg))
				ui.Textf("%s · %s", cmp.Or(st.mime, "application/octet-stream"), formatBytes(st.size)).Style(style.FontSize(12), style.TextColor(pal.meta))
				openBtn := hover(ui.Row().Key("open-ext:"+id).Style(style.Padding(6, 12), style.Gap(6), style.Radius(rowR), style.Background(pal.raised), style.Align(style.Center)), pal.hover).Children(func() {
					feather(icExternal, 13, pal.fg)
					ui.Text("Open externally").Style(style.FontSize(small), style.FontWeight(style.Weight(medium)), style.TextColor(pal.fg))
				})
				if press(openBtn) {
					a.openExternally(st)
				}
			})
		default:
			a.textBody(id, st, x)
		}
	})
}

// openExternally launches the OS default handler for a file, writing remote or shared
// bytes to a clean temp file first if the file does not live on this machine.
func (a *app) openExternally(st *filePaneState) {
	if st == nil {
		return
	}
	target := st.tempPath
	isLocal := st.machine == "" || st.machine == a.o.state.Self
	if target == "" {
		if isLocal {
			p := st.path
			if strings.HasPrefix(p, "~/") {
				if home, err := os.UserHomeDir(); err == nil {
					p = filepath.Join(home, p[2:])
				}
			}
			if _, err := os.Stat(p); err == nil {
				target = p
			}
		}
		if target == "" {
			data := st.rawBytes
			if len(data) == 0 && !st.binary {
				data = []byte(st.content)
			}
			ext := filepath.Ext(st.name)
			f, err := os.CreateTemp("", "orb-open-*"+ext)
			if err != nil {
				a.say("Could not prepare file: " + err.Error())
				return
			}
			_, err = f.Write(data)
			if closeErr := f.Close(); err == nil {
				err = closeErr
			}
			if err != nil {
				_ = os.Remove(f.Name())
				a.say("Could not prepare file: " + err.Error())
				return
			}
			st.tempPath = f.Name()
			target = st.tempPath
		}
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", target)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
	default:
		cmd = exec.Command("xdg-open", target)
	}
	if err := cmd.Start(); err != nil {
		a.say("Could not open externally: " + err.Error())
	}
}

func (a *app) imagePaneBody(id string, st *filePaneState) {
	pal := p()
	if st.zoom <= 0 {
		st.zoom = 1
	}
	ui.Column().Style(style.Grow(1), style.Basis(0), style.Width(style.Fill)).Children(func() {
		ui.ScrollView().Key("img-scroll:"+id).TrackScroll(a.scrollFor("file:"+id)).Style(style.Grow(1), style.Basis(0), style.Width(style.Fill)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Padding(20), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				img := ui.Image(st.bitmap).Fit(ui.Contain).Key("img:" + id)
				if st.zoom != 1 {
					img.Style(style.Scale(st.zoom))
				} else {
					img.Style(style.MaxWidth(style.Percent(95)), style.MaxHeight(style.Percent(85)))
				}
			})
		})
		ui.Row().Style(style.Width(style.Fill), style.Padding(6, margin), style.Gap(6), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
			for _, z := range []struct {
				label string
				fn    func()
			}{
				{"−", func() { st.zoom = max(st.zoom*0.8, 0.25) }},
				{"100%", func() { st.zoom = 1 }},
				{"+", func() { st.zoom = min(st.zoom*1.25, 4) }},
			} {
				b := hover(ui.Row().Key("z:"+z.label).Style(style.Padding(2, 8), style.Radius(rowR)), pal.hover).Children(func() {
					ui.Text(z.label).Style(style.FontSize(12), style.TextColor(pal.fg))
				})
				if press(b) {
					z.fn()
				}
			}
			ui.Textf("%d%% · %s", int(st.zoom*100+0.5), formatBytes(st.size)).Style(style.FontSize(12), style.TextColor(pal.meta), style.Padding(0, 8))
		})
	})
}

func (a *app) videoPaneBody(st *filePaneState) {
	pal := p()
	ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Justify(style.Center), style.Align(style.Center), style.Padding(24)).Children(func() {
		ui.Column().Style(style.Width(360), style.Padding(20), style.Gap(10), style.Radius(panelR), style.Background(pal.recessed), style.Align(style.Center)).Children(func() {
			ui.Text("▶").Style(style.FontSize(22), style.TextColor(pal.fg))
			ui.Text(st.name).Style(style.FontSize(15), style.FontWeight(style.Weight(strong)), style.TextColor(pal.fg), style.SingleLine(true))
			ui.Textf("%s · %s", cmp.Or(st.mime, "video"), formatBytes(st.size)).Style(style.FontSize(12), style.TextColor(pal.meta))
			btn := hover(ui.Row().Key("open-video").Style(style.Margin(6, 0, 0, 0), style.Padding(7, 14), style.Radius(rowR), style.Background(pal.fg)), pal.fg.Alpha(0.85)).Children(func() {
				ui.Text("Open in player").Style(style.FontSize(small), style.FontWeight(style.Weight(medium)), style.TextColor(pal.bg))
			})
			onPress(btn, func() { a.openExternally(st) })
		})
	})
}

func formatBytes(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	case n < 1024*1024*1024:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	default:
		return fmt.Sprintf("%.1f GB", float64(n)/(1024*1024*1024))
	}
}

// termPane renders a standalone terminal tab (term:<id>) reusing terminal.go's Ghostty widget.
func (a *app) termPane(id string, x *tile) {
	a.ensurePaneMaps()
	pal := p()
	tp := a.terms[id]
	if tp == nil {
		tp = &termPaneState{peer: a.o.state.Self}
		a.terms[id] = tp
	}
	s := a.shells[id]
	if s == nil {
		remote := tp.peer != "" && tp.peer != a.o.state.Self
		s = a.newStandaloneShell(id, tp.peer, tp.cwd, remote)
		a.shells[id] = s
	}
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(pal.bg)).Children(func() {
		if s.term == nil {
			ui.Text(s.err).Style(style.FontSize(small), style.TextColor(p().ruptureInk), style.Padding(8, margin))
			return
		}
		terminal.View(s.term).Key(id).Style(style.Grow(1), style.Basis(0), style.Width(style.Fill)).AutoFocus()
	})
}

func (a *app) newStandaloneShell(id, peer, cwd string, remote bool) *shell {
	dir := cwd
	if !remote {
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			dir = ""
		}
	}
	opts := terminal.Options{
		Dir:       dir,
		Env:       termEnv(),
		Font:      terminal.Font{Family: mono + ", monospace", Size: small},
		Theme:     terminalTheme(terminal.LightTheme(), light),
		DarkTheme: terminalTheme(terminal.DarkTheme(), dark),
		Cursor:    terminal.CursorBar,
	}
	if remote {
		opts.Command, opts.Dir = []string{binary(), "mitosis", "shell", peer, cwd}, ""
	}
	s := &shell{}
	opts.OnExit = func(int) {
		a.o.win.Update(func() {
			if a.shells[id] == s {
				a.close(id)
				a.bump()
			}
		})
	}
	term, err := terminal.New(opts)
	if err != nil {
		s.err = err.Error()
	}
	s.term = term
	return s
}

// --- Lightweight pure-Go syntax highlighting ---

var langKeywords = map[string]map[string]bool{
	".go":    kwSet("package", "import", "func", "return", "type", "struct", "interface", "var", "const", "if", "else", "for", "range", "switch", "case", "default", "select", "go", "defer", "chan", "map", "break", "continue", "nil", "true", "false"),
	".ts":    kwSet("import", "export", "from", "function", "return", "const", "let", "var", "type", "interface", "class", "extends", "implements", "if", "else", "for", "while", "switch", "case", "default", "async", "await", "new", "try", "catch", "throw", "null", "undefined", "true", "false"),
	".tsx":   kwSet("import", "export", "from", "function", "return", "const", "let", "var", "type", "interface", "class", "extends", "implements", "if", "else", "for", "while", "switch", "case", "default", "async", "await", "new", "try", "catch", "throw", "null", "undefined", "true", "false"),
	".js":    kwSet("import", "export", "from", "function", "return", "const", "let", "var", "class", "extends", "if", "else", "for", "while", "switch", "case", "default", "async", "await", "new", "try", "catch", "throw", "null", "undefined", "true", "false"),
	".jsx":   kwSet("import", "export", "from", "function", "return", "const", "let", "var", "class", "extends", "if", "else", "for", "while", "switch", "case", "default", "async", "await", "new", "try", "catch", "throw", "null", "undefined", "true", "false"),
	".py":    kwSet("def", "class", "return", "import", "from", "as", "if", "elif", "else", "for", "in", "while", "try", "except", "finally", "with", "yield", "async", "await", "pass", "break", "continue", "and", "or", "not", "None", "True", "False"),
	".rs":    kwSet("fn", "let", "mut", "pub", "struct", "enum", "impl", "trait", "use", "mod", "match", "if", "else", "for", "in", "while", "loop", "return", "async", "await", "where", "self", "Self", "true", "false"),
	".json":  kwSet("true", "false", "null"),
	".yaml":  kwSet("true", "false", "null"),
	".yml":   kwSet("true", "false", "null"),
	".toml":  kwSet("true", "false"),
	".sh":    kwSet("if", "then", "else", "elif", "fi", "for", "in", "do", "done", "while", "case", "esac", "function", "local", "export", "return", "exit"),
	".css":   kwSet("display", "position", "color", "background", "margin", "padding", "border", "flex", "grid", "width", "height", "font"),
	".html":  kwSet("html", "head", "body", "div", "span", "script", "style", "link", "meta", "section", "main", "header", "footer"),
	".kt":    kwSet("fun", "val", "var", "class", "object", "interface", "data", "sealed", "when", "if", "else", "for", "while", "return", "import", "package", "null", "true", "false"),
	".swift": kwSet("func", "let", "var", "struct", "class", "enum", "protocol", "extension", "if", "else", "guard", "switch", "case", "for", "in", "while", "return", "import", "nil", "true", "false"),
	".sql":   kwSet("SELECT", "FROM", "WHERE", "JOIN", "LEFT", "RIGHT", "INNER", "ON", "GROUP", "BY", "ORDER", "LIMIT", "INSERT", "INTO", "VALUES", "UPDATE", "SET", "DELETE", "CREATE", "TABLE", "INDEX", "AND", "OR", "NOT", "NULL", "AS"),
}

func kwSet(words ...string) map[string]bool {
	m := make(map[string]bool, len(words))
	for _, w := range words {
		m[w] = true
	}
	return m
}

// highlightCode returns subtle Teenage-Engineering monochrome TextRanges for supported languages.
func highlightCode(src, ext string, pal palette) []ui.TextRange {
	if len(src) == 0 || len(src) > 120_000 {
		return nil
	}
	kws := langKeywords[ext]
	if kws == nil && ext != ".md" && ext != ".markdown" {
		return nil
	}
	runes := []rune(src)
	n := len(runes)
	var out []ui.TextRange
	strColor := pal.mute
	numColor := pal.mute
	hashComment := ext == ".py" || ext == ".sh" || ext == ".yaml" || ext == ".yml" || ext == ".toml"
	dashComment := ext == ".sql"

	for i := 0; i < n; {
		r := runes[i]
		// Line comments
		if r == '/' && i+1 < n && runes[i+1] == '/' {
			start := i
			for i < n && runes[i] != '\n' {
				i++
			}
			out = append(out, ui.TextRange{Start: start, End: i, Color: pal.meta})
			continue
		}
		if hashComment && r == '#' {
			start := i
			for i < n && runes[i] != '\n' {
				i++
			}
			out = append(out, ui.TextRange{Start: start, End: i, Color: pal.meta})
			continue
		}
		if dashComment && r == '-' && i+1 < n && runes[i+1] == '-' {
			start := i
			for i < n && runes[i] != '\n' {
				i++
			}
			out = append(out, ui.TextRange{Start: start, End: i, Color: pal.meta})
			continue
		}
		// Block comments /* ... */
		if r == '/' && i+1 < n && runes[i+1] == '*' {
			start := i
			i += 2
			for i+1 < n && !(runes[i] == '*' && runes[i+1] == '/') {
				i++
			}
			if i+1 < n {
				i += 2
			}
			out = append(out, ui.TextRange{Start: start, End: i, Color: pal.meta})
			continue
		}
		// Strings
		if r == '"' || r == '\'' || r == '`' {
			quote := r
			start := i
			i++
			for i < n && runes[i] != quote {
				if runes[i] == '\\' && quote != '`' && i+1 < n {
					i++
				}
				i++
			}
			if i < n {
				i++
			}
			out = append(out, ui.TextRange{Start: start, End: i, Color: strColor})
			continue
		}
		// Numbers
		if unicode.IsDigit(r) && (i == 0 || !isIdentRune(runes[i-1])) {
			start := i
			for i < n && (unicode.IsDigit(runes[i]) || runes[i] == '.' || runes[i] == '_' || runes[i] == 'x' || runes[i] == 'X') {
				i++
			}
			out = append(out, ui.TextRange{Start: start, End: i, Color: numColor})
			continue
		}
		// Identifiers / keywords
		if isIdentStart(r) {
			start := i
			for i < n && isIdentRune(runes[i]) {
				i++
			}
			word := string(runes[start:i])
			if kws[word] || (ext == ".sql" && kws[strings.ToUpper(word)]) {
				out = append(out, ui.TextRange{Start: start, End: i, Weight: strong})
			}
			continue
		}
		i++
	}
	return out
}

func isIdentStart(r rune) bool { return unicode.IsLetter(r) || r == '_' }
func isIdentRune(r rune) bool  { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' }

func clampIndex(i, n int) int {
	if n <= 0 {
		return 0
	}
	if i < 0 {
		return 0
	}
	if i >= n {
		return n - 1
	}
	return i
}

// resolveFilePath resolves a relative file path against baseCWD.
func resolveFilePath(baseCWD, p string) string {
	p = strings.TrimPrefix(p, "@")
	if p == "" {
		return ""
	}
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, "~") {
		return p
	}
	if baseCWD == "" {
		return p
	}
	return filepath.Join(baseCWD, p)
}
