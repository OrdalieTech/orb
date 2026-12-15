package main

import (
	"cmp"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type mediaAsset struct {
	Key   string
	Kind  string // image · video · audio · pdf
	Ref   string // tool ref OR "file:<path>" OR "url:<https>"
	Label string
	Path  string
	order int
}

type fileAsset struct {
	Path      string
	FullPath  string
	Name      string
	Dir       string
	Verb      string // wrote · edited · read
	Result    string
	MediaKind string
	order     int
}

type conversationAssets struct {
	Media []mediaAsset
	Files []fileAsset
}

func (c conversationAssets) total() int {
	return len(c.Media) + len(c.Files)
}

var mentionedMediaRe = regexp.MustCompile(`(?i)(?:~/|/|\.\.?/|[a-z0-9._-]+/)[a-z0-9._/@%+-]+\.(?:png|jpe?g|webp|gif|svg|avif|bmp|mp4|webm|mov|pdf)\b`)

func stripLineRange(p string) string {
	s := strings.TrimSpace(p)
	if idx := strings.LastIndexByte(s, ':'); idx > 0 {
		tail := s[idx+1:]
		allDigits := len(tail) > 0
		for _, r := range tail {
			if (r < '0' || r > '9') && r != '-' {
				allDigits = false
				break
			}
		}
		if allDigits {
			rest := s[:idx]
			if idx2 := strings.LastIndexByte(rest, ':'); idx2 > 0 {
				t2 := rest[idx2+1:]
				d2 := len(t2) > 0
				for _, r := range t2 {
					if r < '0' || r > '9' {
						d2 = false
						break
					}
				}
				if d2 {
					return rest[:idx2]
				}
			}
			return rest
		}
	}
	return s
}

func mediaAssetKind(p string) string {
	clean := stripLineRange(p)
	if q := strings.IndexAny(clean, "?#"); q >= 0 {
		clean = clean[:q]
	}
	switch strings.ToLower(path.Ext(clean)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".svg", ".bmp", ".avif":
		return "image"
	case ".mp4", ".webm", ".mov", ".m4v":
		return "video"
	case ".mp3", ".wav", ".m4a", ".ogg", ".flac":
		return "audio"
	case ".pdf":
		return "pdf"
	default:
		return ""
	}
}

func isWebAssetURL(s string) bool {
	lower := strings.ToLower(strings.TrimSpace(s))
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

func assetBase(p string) string {
	return path.Base(p)
}

func resolveAssetPath(raw, cwd string) string {
	clean := stripLineRange(raw)
	if clean == "" {
		return ""
	}
	if isWebAssetURL(clean) || strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "~") {
		return clean
	}
	rel := strings.TrimPrefix(clean, "./")
	if cwd == "" {
		return rel
	}
	return strings.TrimRight(cwd, "/") + "/" + rel
}

func fileAssetRef(full string) string {
	if isWebAssetURL(full) {
		return "url:" + full
	}
	return "file:" + full
}

func collectBlockImages(b Block, out *[]struct{ alt, src string }) {
	if b.Type == "image" && b.Src != "" {
		*out = append(*out, struct{ alt, src string }{alt: b.Text, src: b.Src})
	}
	for _, c := range b.Blocks {
		collectBlockImages(c, out)
	}
}

func collectBlockPlainText(b Block, parts *[]string) {
	for _, sp := range b.Spans {
		if sp.Text != "" {
			*parts = append(*parts, sp.Text)
		}
	}
	for _, c := range b.Blocks {
		collectBlockPlainText(c, parts)
	}
	for _, row := range b.Rows {
		for _, cell := range row {
			for _, sp := range cell {
				if sp.Text != "" {
					*parts = append(*parts, sp.Text)
				}
			}
		}
	}
}

func extractMentionedMedia(b Block, cwd string) []mediaAsset {
	if b.Type == "image" || b.Type == "code" || b.Type == "art" {
		return nil
	}
	var parts []string
	collectBlockPlainText(b, &parts)
	if len(parts) == 0 {
		return nil
	}
	joined := strings.Join(parts, " ")
	matches := mentionedMediaRe.FindAllStringIndex(joined, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var out []mediaAsset
	for _, loc := range matches {
		start, end := loc[0], loc[1]
		tokStart := start
		for tokStart > 0 && !strings.ContainsRune(" \t\n\r\"'()[]<>", rune(joined[tokStart-1])) {
			tokStart--
		}
		if strings.Contains(joined[tokStart:end], "://") {
			continue
		}
		raw := joined[start:end]
		full := resolveAssetPath(raw, cwd)
		if full == "" || seen[full] {
			continue
		}
		seen[full] = true
		kind := mediaAssetKind(full)
		if kind == "" {
			continue
		}
		ref := ""
		if kind == "image" {
			ref = fileAssetRef(full)
		}
		out = append(out, mediaAsset{
			Key:   cmp.Or(ref, "media:"+full),
			Kind:  kind,
			Ref:   ref,
			Label: cmp.Or(path.Base(full), raw),
			Path:  full,
		})
	}
	return out
}

func collectGalleryItems(rows []Row, cwd string) (refs []string, labels []string) {
	seen := map[string]int{}
	push := func(ref, label string, explicit bool) {
		if ref == "" {
			return
		}
		if idx, ok := seen[ref]; ok {
			if explicit && label != "" {
				labels[idx] = label
			}
			return
		}
		seen[ref] = len(refs)
		refs = append(refs, ref)
		labels = append(labels, label)
	}
	for _, r := range rows {
		for _, ref := range r.Images {
			push(ref, "Image", false)
		}
		if r.Kind == "md" && r.Block != nil {
			var imgs []struct{ alt, src string }
			collectBlockImages(*r.Block, &imgs)
			for _, img := range imgs {
				resolved := resolveAssetPath(img.src, cwd)
				push(fileAssetRef(resolved), cmp.Or(img.alt, path.Base(resolved), resolved), img.alt != "")
			}
			for _, m := range extractMentionedMedia(*r.Block, cwd) {
				if m.Kind == "image" && m.Ref != "" {
					push(m.Ref, m.Label, false)
				}
			}
		}
		if r.Kind == "run" {
			for _, act := range r.Actions {
				if act.Target == "" || (act.Verb != "write" && act.Verb != "edit" && act.Verb != "read") {
					continue
				}
				clean := stripLineRange(act.Target)
				if mediaAssetKind(clean) != "image" {
					continue
				}
				full := resolveAssetPath(clean, cwd)
				push(fileAssetRef(full), cmp.Or(path.Base(full), clean), false)
			}
		}
	}
	return refs, labels
}

func collectConversationAssets(rows []Row, cwd string) conversationAssets {
	mediaMap := map[string]mediaAsset{}
	fileMap := map[string]fileAsset{}
	order := 0
	touchMedia := func(m mediaAsset) {
		order++
		m.order = order
		mediaMap[m.Key] = m
	}
	touchFile := func(f fileAsset) {
		order++
		if prev, ok := fileMap[f.FullPath]; ok {
			if (prev.Verb == "wrote" || prev.Verb == "edited") && f.Verb == "read" {
				f.Verb = prev.Verb
			}
			if f.Result == "" {
				f.Result = prev.Result
			}
		}
		f.order = order
		fileMap[f.FullPath] = f
	}

	for _, r := range rows {
		for _, ref := range r.Images {
			touchMedia(mediaAsset{
				Key:   ref,
				Kind:  "image",
				Ref:   ref,
				Label: "Attached image",
			})
		}
		if r.Kind == "md" && r.Block != nil {
			var imgs []struct{ alt, src string }
			collectBlockImages(*r.Block, &imgs)
			for _, img := range imgs {
				resolved := resolveAssetPath(img.src, cwd)
				ref := fileAssetRef(resolved)
				localPath := resolved
				if isWebAssetURL(resolved) {
					localPath = ""
				}
				touchMedia(mediaAsset{
					Key:   ref,
					Kind:  "image",
					Ref:   ref,
					Label: cmp.Or(img.alt, path.Base(resolved), resolved),
					Path:  localPath,
				})
			}
			for _, m := range extractMentionedMedia(*r.Block, cwd) {
				touchMedia(m)
			}
		}
		if r.Kind == "run" {
			for _, act := range r.Actions {
				if act.Target == "" || (act.Verb != "write" && act.Verb != "edit" && act.Verb != "read") {
					continue
				}
				clean := stripLineRange(act.Target)
				if clean == "" || strings.ContainsAny(clean, " \t\n\r") {
					continue
				}
				full := resolveAssetPath(clean, cwd)
				name := cmp.Or(path.Base(full), clean)
				dir := ""
				if parent := path.Dir(full); parent != "." && parent != "/" {
					dir = path.Base(parent)
				}
				verb := "read"
				switch act.Verb {
				case "write":
					verb = "wrote"
				case "edit":
					verb = "edited"
				}
				mk := mediaAssetKind(clean)
				if mk != "" {
					ref := ""
					if mk == "image" {
						ref = fileAssetRef(full)
					}
					touchMedia(mediaAsset{
						Key:   cmp.Or(ref, "media:"+full),
						Kind:  mk,
						Ref:   ref,
						Label: name,
						Path:  full,
					})
				} else {
					touchFile(fileAsset{
						Path:     clean,
						FullPath: full,
						Name:     name,
						Dir:      dir,
						Verb:     verb,
						Result:   act.Result,
					})
				}
			}
		}
	}

	media := make([]mediaAsset, 0, len(mediaMap))
	for _, m := range mediaMap {
		media = append(media, m)
	}
	slices.SortFunc(media, func(x, y mediaAsset) int { return cmp.Compare(y.order, x.order) })

	files := make([]fileAsset, 0, len(fileMap))
	for _, f := range fileMap {
		files = append(files, f)
	}
	slices.SortFunc(files, func(x, y fileAsset) int { return cmp.Compare(y.order, x.order) })
	return conversationAssets{Media: media, Files: files}
}

func (a *app) toggleAssets(tabID string) {
	if a.assetsOpen == nil {
		a.assetsOpen = map[string]bool{}
	}
	a.assetsOpen[tabID] = !a.assetsOpen[tabID]
	a.bump()
}

func (a *app) openGalleryAt(tabID, ref string) {
	cwd := ""
	if t := a.o.tab(tabID); t != nil {
		cwd = t.CWD
	}
	refs, labels := collectGalleryItems(a.o.rows[tabID], cwd)
	idx := slices.Index(refs, ref)
	if idx < 0 {
		refs = append([]string{ref}, refs...)
		labels = append([]string{""}, labels...)
		idx = 0
	}
	a.viewing = [2]string{ref, tabID}
	a.viewRefs = refs
	a.viewLabels = labels
	a.viewIndex = idx
	a.bump()
}

// mentionedMediaStrip renders crisp inline preview cards right beneath an assistant message when
// it mentions local media paths that exist on disk (no broken boxes for nonexistent example paths).
func (a *app) mentionedMediaStrip(items []mediaAsset, t *Tab, onFile func(path, splitSide string)) {
	if t == nil || len(items) == 0 {
		return
	}
	var ready []mediaAsset
	for _, m := range items {
		if m.Kind == "image" && m.Ref != "" {
			a.ensurePicture(m.Ref, t.ID, 384)
			if a.hasPicture(m.Ref, 384) {
				ready = append(ready, m)
			}
		} else {
			ready = append(ready, m)
		}
	}
	if len(ready) == 0 {
		return
	}
	pal := p()
	ui.Row().Style(style.Wrap(true), style.Gap(10), style.Margin(8, 0, 4)).Unselectable().Children(func() {
		for _, m := range ready {
			m := m
			ui.Column().Key("mm:"+m.Path).Style(style.Width(210), style.Gap(4)).Children(func() {
				var thumb ui.Element
				hasThumb := false
				if m.Kind == "image" && m.Ref != "" {
					if el, _, _, ok := a.imageEl(m.Ref, 384); ok {
						thumb = el.Fit(ui.Cover).Style(style.Width(210), style.Height(128), style.BorderWidth(1), style.BorderColor(pal.rule.Alpha(0.6)))
						hasThumb = true
					}
				}
				if !hasThumb {
					thumb = ui.Row().Style(style.Width(210), style.Height(128), style.Background(pal.raised), style.BorderWidth(1), style.BorderColor(pal.rule.Alpha(0.6)), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
						ui.Text(m.Kind).Style(style.FontSize(11), style.FontWeight(style.Weight(medium)), style.TextColor(pal.meta))
					})
				}
				onPress(thumb.Tooltip(m.Path), func() {
					split := clickSplit(thumb)
					if m.Kind == "image" && m.Ref != "" && split == "" {
						a.openGalleryAt(t.ID, m.Ref)
					} else if onFile != nil {
						onFile(m.Path, cmp.Or(split, "right"))
					}
				})
				ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(6)).Children(func() {
					ui.Text(m.Label).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.FontSize(11), style.TextColor(pal.meta), style.SingleLine(true), style.Ellipsis("…"))
					if onFile != nil {
						sp := hover(ui.Row().Style(style.Padding(1, 3), style.NoShrink(true)), pal.hover).Children(func() {
							ui.Text("split").Style(style.FontSize(10.5), style.FontWeight(style.Weight(medium)), style.TextColor(pal.meta))
						})
						if press(sp.Tooltip("Open side by side")) {
							onFile(m.Path, "right")
						}
					}
				})
			})
		}
	})
}

// chatAssets renders the collapsible conversation media & produced files tray right above the composer.
func (a *app) chatAssets(t *Tab, assets conversationAssets) {
	if t == nil || assets.total() == 0 {
		return
	}
	pal := p()
	filter := cmp.Or(a.assetsFilter, "all")
	if filter == "media" && len(assets.Media) == 0 {
		filter = "all"
	}
	if filter == "files" && len(assets.Files) == 0 {
		filter = "all"
	}
	showMedia := (filter == "all" || filter == "media") && len(assets.Media) > 0
	showFiles := (filter == "all" || filter == "files") && len(assets.Files) > 0

	reading().Style(style.Padding(0, margin, 6, margin)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Background(pal.raised), style.Padding(8, 10), style.Gap(8)).Children(func() {
			// Filter tabs + close
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(4)).Children(func() {
				tabBtn := func(id, title string, count int) {
					active := filter == id
					bg := style.RGBA(0, 0, 0, 0)
					fg := pal.meta
					if active {
						bg, fg = pal.fg, pal.bg
					}
					btn := hover(ui.Row().Key("af:"+id).Style(style.Padding(3, 8), style.Background(bg), style.Align(style.Center), style.Gap(4)), pal.hover).Children(func() {
						ui.Text(fmt.Sprintf("%s %d", title, count)).Style(style.FontSize(11.5), style.FontWeight(style.Weight(medium)), style.TextColor(fg), style.SingleLine(true))
					})
					if press(btn) {
						a.assetsFilter = id
						a.bump()
					}
				}
				if len(assets.Media) > 0 && len(assets.Files) > 0 {
					tabBtn("all", "All", assets.total())
					tabBtn("media", "Media", len(assets.Media))
					tabBtn("files", "Files", len(assets.Files))
				} else if len(assets.Media) > 0 {
					ui.Text(fmt.Sprintf("Media %d", len(assets.Media))).Style(style.Padding(3, 4), style.FontSize(11.5), style.FontWeight(style.Weight(medium)), style.TextColor(pal.mute), style.SingleLine(true))
				} else {
					ui.Text(fmt.Sprintf("Files %d", len(assets.Files))).Style(style.Padding(3, 4), style.FontSize(11.5), style.FontWeight(style.Weight(medium)), style.TextColor(pal.mute), style.SingleLine(true))
				}
				ui.Spacer()
				cls := hover(ui.Row().Key("af:close").Style(style.Width(22), style.Height(22), style.Justify(style.Center), style.Align(style.Center)), pal.hover).Children(func() {
					ui.Text("×").Style(style.FontSize(14), style.TextColor(pal.meta))
				})
				if press(cls.Tooltip("Close assets")) {
					a.assetsOpen[t.ID] = false
					a.bump()
				}
			})

			// Scrollable body
			ui.ScrollView().Style(style.Width(style.Fill), style.MaxHeight(260), style.Overflow(style.Scroll)).Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
					if showMedia {
						ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Width(style.Fill)).Children(func() {
							ui.Row().Style(style.Gap(8)).Children(func() {
								for _, item := range assets.Media {
									item := item
									ui.Column().Key("am:"+item.Key).Style(style.Width(148), style.NoShrink(true), style.Gap(4)).Children(func() {
										var box ui.Element
										if item.Kind == "image" && item.Ref != "" {
											a.ensurePicture(item.Ref, t.ID, 384)
											if el, _, _, ok := a.imageEl(item.Ref, 384); ok {
												box = el.Fit(ui.Cover).Style(style.Width(148), style.Height(92), style.BorderWidth(1), style.BorderColor(pal.rule.Alpha(0.6)))
											} else {
												box = ui.Row().Style(style.Width(148), style.Height(92), style.Background(pal.bg), style.BorderWidth(1), style.BorderColor(pal.rule.Alpha(0.6)), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
													ui.Text("image").Style(style.FontSize(11), style.TextColor(pal.meta))
												})
											}
										} else {
											box = ui.Row().Style(style.Width(148), style.Height(92), style.Background(pal.bg), style.BorderWidth(1), style.BorderColor(pal.rule.Alpha(0.6)), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
												ui.Text(item.Kind).Style(style.FontSize(11), style.FontWeight(style.Weight(medium)), style.TextColor(pal.meta))
											})
										}
										if press(box.Tooltip(cmp.Or(item.Path, item.Label))) {
											split := clickSplit(box)
											if item.Kind == "image" && item.Ref != "" && split == "" {
												a.openGalleryAt(t.ID, item.Ref)
											} else if item.Path != "" {
												a.openFile(t.Peer, item.Path, cmp.Or(split, "right"))
											}
										}
										ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(4)).Children(func() {
											ui.Text(item.Label).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.FontSize(11), style.TextColor(pal.mute), style.SingleLine(true), style.Ellipsis("…"))
											if item.Path != "" {
												sp := hover(ui.Row().Key("ams:"+item.Key).Style(style.Padding(1, 3), style.NoShrink(true)), pal.hover).Children(func() {
													ui.Text("split").Style(style.FontSize(10.5), style.FontWeight(style.Weight(medium)), style.TextColor(pal.meta))
												})
												if press(sp.Tooltip("Open side by side")) {
													a.openFile(t.Peer, item.Path, "right")
												}
											}
										})
									})
								}
							})
						})
					}

					if showFiles {
						ui.Column().Style(style.Width(style.Fill), style.Gap(1)).Children(func() {
							for _, f := range assets.Files {
								f := f
								row := hover(ui.Row().Key("af:"+f.FullPath).Style(style.Width(style.Fill), style.Padding(4, 6), style.Gap(7), style.Align(style.Center)), pal.hover).Children(func() {
									ic := icFile
									if f.MediaKind != "" {
										ic = icImage
									}
									feather(ic, 12, pal.meta)
									ui.Text(f.Name).Style(style.FontSize(12), style.FontWeight(style.Weight(medium)), style.TextColor(pal.fg), style.SingleLine(true))
									if f.Dir != "" {
										ui.Text(f.Dir).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.FontSize(11), style.TextColor(pal.meta), style.SingleLine(true), style.Ellipsis("…"))
									} else {
										ui.Spacer()
									}
									verbInk := pal.meta
									if f.Verb == "wrote" || f.Verb == "edited" {
										verbInk = pal.active
									}
									ui.Text(f.Verb).Style(style.FontSize(10.5), style.FontWeight(style.Weight(medium)), style.TextColor(verbInk), style.SingleLine(true), style.NoShrink(true))
									if f.Result != "" {
										ui.Text(f.Result).Style(style.FontSize(10.5), style.TextColor(pal.meta), style.SingleLine(true), style.NoShrink(true))
									}
								})
								if press(row.Tooltip(f.FullPath)) {
									a.openFile(t.Peer, f.FullPath, cmp.Or(clickSplit(row), "right"))
								}
							}
						})
					}
				})
			})
		})
	})
}
