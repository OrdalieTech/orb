package main

import (
	"cmp"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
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
	return splitForMods(e.ClickModifiers())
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
	machine      string
	path         string
	name         string
	size         int64
	content      string
	savedContent string
	modTime      int64
	binary       bool
	mime         string
	loading      bool
	saving       bool
	conflict     bool
	err          string
	previewMD    bool
	bitmap       *ui.Bitmap
	video        *ui.VideoPlayer
	tempPath     string
	zoom         float32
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
		ext := strings.ToLower(path.Ext(filePath))
		a.files[id] = &filePaneState{
			machine:   machine,
			path:      filePath,
			name:      path.Base(filePath),
			previewMD: ext == ".md" || ext == ".markdown",
			zoom:      1,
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

func (a *app) loadFilePane(id string) {
	a.ensurePaneMaps()
	st := a.files[id]
	if st == nil {
		machine, p, ok := parseFileTab(id)
		if !ok {
			return
		}
		ext := strings.ToLower(path.Ext(p))
		st = &filePaneState{
			machine:   machine,
			path:      p,
			name:      path.Base(p),
			previewMD: ext == ".md" || ext == ".markdown",
			zoom:      1,
		}
		a.files[id] = st
	}
	st.loading = true
	st.err = ""
	st.conflict = false
	then(a.o, func(r FSRead, err error) {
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
		st.bitmap = nil
		if st.video != nil {
			st.video.Close()
			st.video = nil
		}
		if !r.Binary {
			st.content = r.Content
			st.savedContent = r.Content
			return
		}
		raw, decErr := base64.StdEncoding.DecodeString(r.Content)
		if decErr != nil {
			st.err = "Could not decode binary file"
			return
		}
		ext := strings.ToLower(path.Ext(st.name))
		switch {
		case ext == ".gif":
			if dec, err := ui.NewGIFDecoder(raw); err == nil {
				if vp, err := ui.NewVideoPlayer(dec); err == nil {
					vp.SetLoop(true)
					st.video = vp
					return
				}
			}
			if bmp, err := ui.DecodeBitmap(raw); err == nil {
				st.bitmap = bmp
			}
		case ext == ".apng":
			if dec, err := ui.NewAPNGDecoder(raw); err == nil {
				if vp, err := ui.NewVideoPlayer(dec); err == nil {
					vp.SetLoop(true)
					st.video = vp
					return
				}
			}
			if bmp, err := ui.DecodeBitmap(raw); err == nil {
				st.bitmap = bmp
			}
		case isImageExt(ext) || strings.HasPrefix(r.MIME, "image/"):
			if bmp, err := ui.DecodeBitmap(raw); err == nil {
				st.bitmap = bmp
			} else {
				st.err = "Could not decode image: " + err.Error()
			}
		case isVideoExt(ext) || strings.HasPrefix(r.MIME, "video/"):
			if f, err := os.CreateTemp("", "orb-media-*"+ext); err == nil {
				_, _ = f.Write(raw)
				_ = f.Close()
				st.tempPath = f.Name()
			}
		}
	}, "fs.read", "machine", st.machine, "path", st.path)
}

func (a *app) saveFilePane(id string, force bool) {
	st := a.files[id]
	if st == nil || st.binary || st.saving {
		return
	}
	st.saving = true
	st.err = ""
	st.conflict = false
	expectedMod := st.modTime
	if force {
		expectedMod = 0
	}
	content := st.content
	then(a.o, func(r FSWrite, err error) {
		st.saving = false
		if err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "conflict") {
				st.conflict = true
				return
			}
			st.err = err.Error()
			a.say("Save failed: " + err.Error())
			return
		}
		st.savedContent = content
		st.modTime = r.ModTime
		st.size = r.Size
		a.say("Saved " + st.name)
	}, "fs.write", "machine", st.machine, "path", st.path, "content", content, "binary", false, "mod_time", expectedMod)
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
		if st := a.files[id]; st != nil && !st.binary && st.content != st.savedContent {
			dirty = true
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
func (a *app) filePane(c *ui.Context, id string, x *tile) {
	a.ensurePaneMaps()
	st := a.files[id]
	if st == nil {
		a.loadFilePane(id)
		st = a.files[id]
	}
	pal := p(c)
	ext := strings.ToLower(path.Ext(st.name))
	isMD := ext == ".md" || ext == ".markdown"
	dirty := !st.binary && st.content != st.savedContent

	if x == a.active {
		c.OnShortcut(cmd, ui.KeyS, func() {
			if !st.binary {
				a.saveFilePane(id, false)
			}
		})
		if isMD {
			c.OnShortcut(cmd, ui.KeyE, func() {
				st.previewMD = !st.previewMD
			})
		}
	}

	ui.Column(c).Fill().Background(pal.bg).Children(func() {
		a.titleBar(c, func() {})
		// Sub-header bar: machine pip + filename + tidy path + dirty dot + actions.
		ui.Row(c).FillWidth().Padding(6, margin).Gap(8).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(pal.rule.Alpha(0.55)).Children(func() {
			if st.machine == "mitosis" {
				// Subtle monochrome shared-pack glyph.
				ui.Text(c, "◈").FontSize(12).TextColor(pal.meta).Tooltip("Mitosis synced shared pack")
			} else {
				where(c, a.o.hue(st.machine), st.loading || st.saving, false, pal.fg)
			}
			ui.Text(c, st.name).FontSize(small).FontWeight(strong).TextColor(pal.fg).SingleLine()
			if dirty {
				ui.Text(c, "•").FontSize(small).FontWeight(strong).TextColor(rupture)
			}
			ui.Text(c, a.machineLabel(st.machine)+" · "+tidy(st.path)).Grow(1).Basis(0).MinWidth(0).FontSize(12).TextColor(pal.meta).SingleLine()
			if isMD && !st.binary {
				modeLabel := "Edit"
				if !st.previewMD {
					modeLabel = "Preview"
				}
				btn := hover(ui.Row(c.Key("md-toggle")).Padding(3, 8).Radius(6).Border(1, pal.rule), pal.hover).Children(func() {
					ui.Text(c, modeLabel).FontSize(12).TextColor(pal.fg)
				}).Tooltip(modeLabel + "  " + keys("E"))
				if press(btn) {
					st.previewMD = !st.previewMD
				}
			}
			if dirty {
				saveLbl := "Save " + keys("S")
				if st.saving {
					saveLbl = "Saving…"
				}
				btn := hover(ui.Row(c.Key("save")).Padding(3, 9).Radius(6).Background(pal.fg), pal.fg.Alpha(0.85)).Children(func() {
					ui.Text(c, saveLbl).FontSize(12).FontWeight(medium).TextColor(pal.bg)
				})
				if press(btn) && !st.saving {
					a.saveFilePane(id, false)
				}
			}
			reload := hover(ui.Row(c.Key("reload")).Padding(3, 8).Radius(6).Border(1, pal.rule), pal.hover).Children(func() {
				ui.Text(c, "Reload").FontSize(12).TextColor(pal.mute)
			})
			if press(reload) {
				a.loadFilePane(id)
			}
		})

		// Conflict banner when modified externally.
		if st.conflict {
			ui.Row(c).FillWidth().Padding(8, margin).Gap(10).AlignItems(ui.Center).Background(rupture.Alpha(0.08)).BorderWidth(0, 0, 1, 0).BorderColor(rupture.Alpha(0.3)).Children(func() {
				ui.Text(c, "File changed on disk since you opened it.").Grow(1).FontSize(12).TextColor(rupture)
				rBtn := hover(ui.Row(c.Key("conflict-reload")).Padding(3, 9).Radius(6).Border(1, pal.rule), pal.hover).Children(func() {
					ui.Text(c, "Reload").FontSize(12).TextColor(pal.fg)
				})
				if press(rBtn) {
					a.loadFilePane(id)
				}
				oBtn := hover(ui.Row(c.Key("conflict-overwrite")).Padding(3, 9).Radius(6).Background(rupture), rupture.Alpha(0.85)).Children(func() {
					ui.Text(c, "Overwrite").FontSize(12).FontWeight(medium).TextColor(ui.RGB(255, 255, 255))
				})
				if press(oBtn) {
					a.saveFilePane(id, true)
				}
			})
		}

		// Body
		switch {
		case st.loading && st.content == "" && st.bitmap == nil && st.video == nil:
			ui.Column(c).Grow(1).FillWidth().Justify(ui.Center).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "Loading "+st.name+"…").FontSize(small).TextColor(pal.meta)
			})
		case st.err != "":
			ui.Column(c).Grow(1).FillWidth().Padding(20, margin).Gap(10).Children(func() {
				ui.Text(c, st.err).FontSize(small).TextColor(rupture)
			})
		case st.video != nil:
			ui.Column(c).Grow(1).FillWidth().Justify(ui.Center).AlignItems(ui.Center).Padding(16).Children(func() {
				ui.Video(c.Key("vid:"+id), st.video).MaxWidthPercent(95).MaxHeightPercent(90).Fit(ui.Contain)
			})
		case st.bitmap != nil:
			a.imagePaneBody(c, id, st)
		case st.binary && (isVideoExt(ext) || strings.HasPrefix(st.mime, "video/")):
			a.videoPaneBody(c, st)
		case st.binary:
			ui.Column(c).Grow(1).FillWidth().Justify(ui.Center).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, st.name).FontSize(15).FontWeight(strong).TextColor(pal.fg)
				ui.Text(c, fmt.Sprintf("Binary file · %s · %s", cmp.Or(st.mime, "application/octet-stream"), formatBytes(st.size))).FontSize(12).TextColor(pal.meta)
			})
		case isMD && st.previewMD:
			blocks := parseSimpleMarkdown(st.content)
			ui.Scroll(c.Key("md-scroll:" + id)).Grow(1).Basis(0).FillWidth().Children(func() {
				ui.Column(c).FillWidth().MaxWidth(760).Padding(20, margin, 40).Gap(10).Children(func() {
					for i, b := range blocks {
						markdown(c.Key(fmt.Sprint(i)), b, size, pal.fg, nil, 0)
					}
				})
			})
		default:
			ranges := highlightCode(st.content, ext, *pal)
			ui.Scroll(c.Key("code-scroll:" + id)).Grow(1).Basis(0).FillWidth().Children(func() {
				ed := ui.TextAreaBase(c.Key("editor:"+id), &st.content).
					FillWidth().
					Padding(14, margin, 40).
					Font(mono).
					FontSize(small).
					TextColor(pal.fg).
					LineHeight(1.5)
				if len(ranges) > 0 {
					ed.TextRanges(ranges...)
				}
			})
		}
	})
}

func (a *app) imagePaneBody(c *ui.Context, id string, st *filePaneState) {
	pal := p(c)
	if st.zoom <= 0 {
		st.zoom = 1
	}
	ui.Column(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Scroll(c.Key("img-scroll:" + id)).Grow(1).Basis(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(20).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				img := ui.Image(c.Key("img:"+id), st.bitmap).Fit(ui.Contain)
				if st.zoom != 1 {
					img.Scale(st.zoom, st.zoom)
				} else {
					img.MaxWidthPercent(95).MaxHeightPercent(85)
				}
			})
		})
		ui.Row(c).FillWidth().Padding(6, margin).Gap(6).Justify(ui.Center).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(pal.rule.Alpha(0.5)).Children(func() {
			for _, z := range []struct {
				label string
				fn    func()
			}{
				{"−", func() { st.zoom = max(st.zoom*0.8, 0.25) }},
				{"100%", func() { st.zoom = 1 }},
				{"+", func() { st.zoom = min(st.zoom*1.25, 4) }},
			} {
				b := hover(ui.Row(c.Key("z:"+z.label)).Padding(2, 8).Radius(5).Border(1, pal.rule), pal.hover).Children(func() {
					ui.Text(c, z.label).FontSize(12).TextColor(pal.fg)
				})
				if press(b) {
					z.fn()
				}
			}
			ui.Text(c, fmt.Sprintf("%d%% · %s", int(st.zoom*100+0.5), formatBytes(st.size))).FontSize(12).TextColor(pal.meta).Padding(0, 8)
		})
	})
}

func (a *app) videoPaneBody(c *ui.Context, st *filePaneState) {
	pal := p(c)
	ui.Column(c).Grow(1).FillWidth().Justify(ui.Center).AlignItems(ui.Center).Padding(24).Children(func() {
		ui.Column(c).Width(360).Padding(20).Gap(10).Radius(12).Background(pal.recessed).Border(1, pal.rule).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "▶").FontSize(22).TextColor(pal.fg)
			ui.Text(c, st.name).FontSize(15).FontWeight(strong).TextColor(pal.fg).SingleLine()
			ui.Text(c, fmt.Sprintf("%s · %s", cmp.Or(st.mime, "video"), formatBytes(st.size))).FontSize(12).TextColor(pal.meta)
			target := st.tempPath
			if target == "" && (st.machine == "" || st.machine == a.o.state.Self) {
				target = st.path
			}
			if target != "" {
				btn := hover(ui.Row(c.Key("open-video")).Margin(6, 0, 0, 0).Padding(7, 14).Radius(8).Background(pal.fg), pal.fg.Alpha(0.85)).Children(func() {
					ui.Text(c, "Open in player").FontSize(small).FontWeight(medium).TextColor(pal.bg)
				})
				if press(btn) {
					openFileExternally(target)
				}
			}
		})
	})
}

func openFileExternally(p string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", p)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", p)
	default:
		cmd = exec.Command("xdg-open", p)
	}
	_ = cmd.Start()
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
func (a *app) termPane(c *ui.Context, id string, x *tile) {
	a.ensurePaneMaps()
	pal := p(c)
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
	ui.Column(c).Fill().Background(pal.bg).Children(func() {
		a.titleBar(c, func() {})
		if s.term == nil {
			ui.Text(c, s.err).FontSize(small).TextColor(rupture).Padding(8, margin)
			return
		}
		terminal.View(c.Key(id), s.term).Grow(1).Basis(0).FillWidth().AutoFocus()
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

// --- Lightweight Markdown block parser for .md file preview ---

func parseSimpleMarkdown(src string) []Block {
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	var out []Block
	for i := 0; i < len(lines); {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			i++
			continue
		}
		// Fenced code block
		if strings.HasPrefix(trimmed, "```") {
			lang := strings.TrimSpace(strings.TrimPrefix(trimmed, "```"))
			i++
			var body []string
			for i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```") {
				body = append(body, lines[i])
				i++
			}
			if i < len(lines) {
				i++
			}
			out = append(out, Block{Type: "code", Lang: lang, Text: strings.Join(body, "\n")})
			continue
		}
		// Horizontal rule
		if trimmed == "---" || trimmed == "***" || trimmed == "___" {
			out = append(out, Block{Type: "rule"})
			i++
			continue
		}
		// Heading
		if strings.HasPrefix(trimmed, "#") {
			lvl := 0
			for lvl < len(trimmed) && lvl < 6 && trimmed[lvl] == '#' {
				lvl++
			}
			if lvl < len(trimmed) && trimmed[lvl] == ' ' {
				out = append(out, Block{Type: "h", Level: lvl, Spans: parseInlineSpans(strings.TrimSpace(trimmed[lvl+1:]))})
				i++
				continue
			}
		}
		// Blockquote
		if strings.HasPrefix(trimmed, ">") {
			var q []string
			for i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), ">") {
				q = append(q, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines[i]), ">")))
				i++
			}
			out = append(out, Block{Type: "quote", Blocks: []Block{{Type: "p", Spans: parseInlineSpans(strings.Join(q, " "))}}})
			continue
		}
		// List item
		if strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ") {
			out = append(out, Block{Type: "li", Mark: "•", Spans: parseInlineSpans(strings.TrimSpace(trimmed[2:]))})
			i++
			continue
		}
		// Paragraph
		var para []string
		for i < len(lines) {
			t := strings.TrimSpace(lines[i])
			if t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "```") || strings.HasPrefix(t, ">") || strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* ") || t == "---" {
				break
			}
			para = append(para, lines[i])
			i++
		}
		if len(para) > 0 {
			out = append(out, Block{Type: "p", Spans: parseInlineSpans(strings.Join(para, " "))})
		} else {
			i++
		}
	}
	return out
}

func parseInlineSpans(s string) []Span {
	var out []Span
	var buf strings.Builder
	flush := func() {
		if buf.Len() > 0 {
			out = append(out, Span{Text: buf.String()})
			buf.Reset()
		}
	}
	for i := 0; i < len(s); {
		if s[i] == '`' {
			if end := strings.IndexByte(s[i+1:], '`'); end >= 0 {
				flush()
				out = append(out, Span{Text: s[i+1 : i+1+end], Code: true})
				i += end + 2
				continue
			}
		}
		if strings.HasPrefix(s[i:], "**") {
			if end := strings.Index(s[i+2:], "**"); end >= 0 {
				flush()
				out = append(out, Span{Text: s[i+2 : i+2+end], Bold: true})
				i += end + 4
				continue
			}
		}
		r, sz := utf8.DecodeRuneInString(s[i:])
		buf.WriteRune(r)
		i += sz
	}
	flush()
	return out
}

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
