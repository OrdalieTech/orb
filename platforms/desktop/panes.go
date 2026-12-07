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

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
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
	bitmap       *ui.Bitmap
	video        *ui.VideoPlayer
	rawBytes     []byte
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
		st.rawBytes = raw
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
func (a *app) filePane(id string, x *tile) {
	a.ensurePaneMaps()
	st := a.files[id]
	if st == nil {
		a.loadFilePane(id)
		st = a.files[id]
	}
	pal := p()
	ext := strings.ToLower(path.Ext(st.name))
	dirty := !st.binary && st.content != st.savedContent

	if x == a.active {
		ui.Shortcut(cmd, ui.KeyS, func() {
			if !st.binary {
				a.saveFilePane(id, false)
			}
		})
	}

	// TODO(mygo 1.0): .Background(pal.bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(pal.bg)).Children(func() {
		// Full-bleed clean text editor: omit the redundant header bar when a text/code/Markdown
		// file is clean and conflict-free (the Top Bar tab chip already shows icon, name, path).
		showBar := dirty || st.conflict || st.binary || st.bitmap != nil || st.video != nil || st.err != ""
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if showBar {
			// TODO(mygo 1.0): .BorderColor(pal.rule.Alpha(0.55)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Width(style.Fill), style.Height(30), style.Padding(0, margin), style.Gap(8), style.Align(style.Center), style.BorderColor(pal.rule.Alpha(0.55)), style.BorderWidth(0, 0, 1, 0)).Children(func() {
				// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tidy(st.path)).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.FontSize(12), style.TextColor(pal.meta), style.SingleLine(true)).Tooltip(st.path)
				if dirty {
					ui.Text("•").Style(style.FontSize(small), style.FontWeight(style.Weight(strong)), style.TextColor(rupture))
					saveLbl := "Save " + keys("S")
					if st.saving {
						saveLbl = "Saving…"
					}
					// TODO(mygo 1.0): .Background(pal.fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					btn := hover(ui.Row().Key("save").Style(style.Padding(2, 9), style.Radius(6), style.Background(pal.fg)), pal.fg.Alpha(0.85)).Children(func() {
						// TODO(mygo 1.0): .TextColor(pal.bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(saveLbl).Style(style.FontSize(12), style.FontWeight(style.Weight(medium)), style.TextColor(pal.bg))
					})
					if press(btn) && !st.saving {
						a.saveFilePane(id, false)
					}
				}
			})
		}

		// Conflict banner when modified externally.
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if st.conflict {
			ui.Row().Style(style.Width(style.Fill), style.Padding(8, margin), style.Gap(10), style.Align(style.Center), style.Background(rupture.Alpha(0.08)), style.BorderColor(rupture.Alpha(0.3)), style.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Text("File changed on disk since you opened it.").Style(style.Grow(1), style.FontSize(12), style.TextColor(rupture))
				// TODO(mygo 1.0): .Border(pal.rule) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				rBtn := hover(ui.Row().Key("conflict-reload").Style(style.Padding(3, 9), style.Radius(6), style.BorderWidth(1), style.BorderColor(pal.rule)), pal.hover).Children(func() {
					// TODO(mygo 1.0): .TextColor(pal.fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text("Reload").Style(style.FontSize(12), style.TextColor(pal.fg))
				})
				if press(rBtn) {
					a.loadFilePane(id)
				}
				oBtn := hover(ui.Row().Key("conflict-overwrite").Style(style.Padding(3, 9), style.Radius(6), style.Background(rupture)), rupture.Alpha(0.85)).Children(func() {
					ui.Text("Overwrite").Style(style.FontSize(12), style.FontWeight(style.Weight(medium)), style.TextColor(style.RGB(255, 255, 255)))
				})
				if press(oBtn) {
					a.saveFilePane(id, true)
				}
			})
		}

		// Body
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		switch {
		case st.loading && st.content == "" && st.bitmap == nil && st.video == nil:
			ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
				// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text("Loading "+st.name+"…").Style(style.FontSize(small), style.TextColor(pal.meta))
			})
		case st.err != "":
			ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Padding(20, margin), style.Gap(10)).Children(func() {
				ui.Text(st.err).Style(style.FontSize(small), style.TextColor(rupture))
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
				// TODO(mygo 1.0): .TextColor(pal.fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(st.name).Style(style.FontSize(15), style.FontWeight(style.Weight(strong)), style.TextColor(pal.fg))
				// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Textf("%s · %s", cmp.Or(st.mime, "application/octet-stream"), formatBytes(st.size)).Style(style.FontSize(12), style.TextColor(pal.meta))
				// TODO(mygo 1.0): .Background(pal.raised) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Border(pal.rule) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				openBtn := hover(ui.Row().Key("open-ext:"+id).Style(style.Padding(6, 12), style.Gap(6), style.Radius(8), style.Background(pal.raised), style.BorderWidth(1), style.BorderColor(pal.rule), style.Align(style.Center)), pal.hover).Children(func() {
					feather(icExternal, 13, pal.fg)
					// TODO(mygo 1.0): .TextColor(pal.fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text("Open externally").Style(style.FontSize(small), style.FontWeight(style.Weight(medium)), style.TextColor(pal.fg))
				})
				if press(openBtn) {
					a.openExternally(st)
				}
			})
		default:
			ranges := highlightCode(st.content, ext, *pal)
			ui.ScrollView().Key("code-scroll:"+id).Style(style.Grow(1), style.Basis(0), style.Width(style.Fill)).Children(func() {
				ed := ui.TextAreaBase(a.strSig("editor:"+id, &st.content))
				ed.Key("editor:"+id).
					Style(style.Width(style.Fill), style.FontSize(body), style.TextColor(pal.fg), style.LineHeight(1.5), style.Padding(14, margin, 40))

				if len(ranges) > 0 {
					ed.TextRanges(ranges)
				}
			})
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
			_, _ = f.Write(data)
			_ = f.Close()
			st.tempPath = f.Name()
			target = st.tempPath
		}
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", target)
	case "windows":
		cmd = exec.Command("cmd", "/c", "start", "", target)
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
		ui.ScrollView().Key("img-scroll:"+id).Style(style.Grow(1), style.Basis(0), style.Width(style.Fill)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Padding(20), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				img := ui.Image(st.bitmap).Fit(ui.Contain).Key("img:" + id)
				if st.zoom != 1 {
					img.Style(style.Scale(st.zoom))
				} else {
					img.Style(style.MaxWidth(style.Percent(95)), style.MaxHeight(style.Percent(85)))
				}
			})
		})
		// TODO(mygo 1.0): .BorderColor(pal.rule.Alpha(0.5)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Width(style.Fill), style.Padding(6, margin), style.Gap(6), style.Justify(style.Center), style.Align(style.Center), style.BorderColor(pal.rule.Alpha(0.5)), style.BorderWidth(1, 0, 0, 0)).Children(func() {
			for _, z := range []struct {
				label string
				fn    func()
			}{
				{"−", func() { st.zoom = max(st.zoom*0.8, 0.25) }},
				{"100%", func() { st.zoom = 1 }},
				{"+", func() { st.zoom = min(st.zoom*1.25, 4) }},
			} {
				// TODO(mygo 1.0): .Border(pal.rule) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				b := hover(ui.Row().Key("z:"+z.label).Style(style.Padding(2, 8), style.Radius(5), style.BorderWidth(1), style.BorderColor(pal.rule)), pal.hover).Children(func() {
					// TODO(mygo 1.0): .TextColor(pal.fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(z.label).Style(style.FontSize(12), style.TextColor(pal.fg))
				})
				if press(b) {
					z.fn()
				}
			}
			// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Textf("%d%% · %s", int(st.zoom*100+0.5), formatBytes(st.size)).Style(style.FontSize(12), style.TextColor(pal.meta), style.Padding(0, 8))
		})
	})
}

func (a *app) videoPaneBody(st *filePaneState) {
	pal := p()
	ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Justify(style.Center), style.Align(style.Center), style.Padding(24)).Children(func() {
		// TODO(mygo 1.0): .Background(pal.recessed) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Border(pal.rule) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Width(360), style.Padding(20), style.Gap(10), style.Radius(12), style.Background(pal.recessed), style.BorderWidth(1), style.BorderColor(pal.rule), style.Align(style.Center)).Children(func() {
			// TODO(mygo 1.0): .TextColor(pal.fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text("▶").Style(style.FontSize(22), style.TextColor(pal.fg))
			// TODO(mygo 1.0): .TextColor(pal.fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(st.name).Style(style.FontSize(15), style.FontWeight(style.Weight(strong)), style.TextColor(pal.fg), style.SingleLine(true))
			// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Textf("%s · %s", cmp.Or(st.mime, "video"), formatBytes(st.size)).Style(style.FontSize(12), style.TextColor(pal.meta))
			target := st.tempPath
			if target == "" && (st.machine == "" || st.machine == a.o.state.Self) {
				target = st.path
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if target != "" {
				// TODO(mygo 1.0): .Background(pal.fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				btn := hover(ui.Row().Key("open-video").Style(style.Margin(6, 0, 0, 0), style.Padding(7, 14), style.Radius(8), style.Background(pal.fg)), pal.fg.Alpha(0.85)).Children(func() {
					// TODO(mygo 1.0): .TextColor(pal.bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text("Open in player").Style(style.FontSize(small), style.FontWeight(style.Weight(medium)), style.TextColor(pal.bg))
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
	// TODO(mygo 1.0): .Background(pal.bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(pal.bg)).Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if s.term == nil {
			ui.Text(s.err).Style(style.FontSize(small), style.TextColor(rupture), style.Padding(8, margin))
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
