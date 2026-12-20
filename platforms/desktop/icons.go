package main

import (
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Bytesize Icons (MIT) + bespoke Orb glyphs on an architectural 32x32 grid
// with sharp miter/butt strokes.
const glyphHead = `<svg xmlns="http://www.w3.org/2000/svg" width="32" height="32" viewBox="0 0 32 32" fill="none" stroke="currentColor" stroke-width="2.25" stroke-linecap="butt" stroke-linejoin="miter">`

func mustGlyph(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(glyphHead + body + `</svg>`))
}

// Bytesize 32x32 architectural stroke icons, parsed once at startup.
var (
	icTerminal  = mustGlyph(`<path d="M4 9 L13 16 4 23 M15 23 L28 23"/>`)
	icFile      = mustGlyph(`<path d="M6 2 L6 30 26 30 26 10 18 2 Z M18 2 L18 10 26 10"/>`)
	icFileCode  = mustGlyph(`<path d="M10 9 L3 17 10 25 M22 9 L29 17 22 25 M18 7 L14 27"/>`)
	icImage     = mustGlyph(`<path d="M20 24 L12 16 2 26 2 2 30 2 30 24 M16 20 L22 14 30 22 30 30 2 30 2 24"/><circle cx="10" cy="9" r="3"/>`)
	icVideo     = mustGlyph(`<path d="M22 13 L30 8 30 24 22 19 Z M2 8 L2 24 22 24 22 8 Z"/>`)
	icFolder    = mustGlyph(`<path d="M2 26 L30 26 30 7 14 7 10 4 2 4 Z M30 12 L2 12"/>`)
	icChat      = mustGlyph(`<path d="M2 4 L30 4 30 22 16 22 8 29 8 22 2 22 Z"/>`)
	icShared    = mustGlyph(`<circle cx="11" cy="16" r="8"/><circle cx="21" cy="16" r="8"/>`)
	icSearch    = mustGlyph(`<circle cx="14" cy="14" r="11"/><path d="M22 22 L30 30"/>`)
	icPlus      = mustGlyph(`<path d="M16 4 L16 28 M4 16 L28 16"/>`)
	icClose     = mustGlyph(`<path d="M5 27 L27 5 M27 27 L5 5"/>`)
	icCopy      = mustGlyph(`<path d="M10 10 L10 30 28 30 28 10 Z M22 10 L22 4 4 4 4 22 10 22"/>`)
	icCheck     = mustGlyph(`<path d="M2 20 L12 28 30 4"/>`)
	icEdit      = mustGlyph(`<path d="M30 7 L25 2 5 22 3 29 10 27 Z M21 6 L26 11 M5 22 L10 27"/>`)
	icBranch    = mustGlyph(`<circle cx="9" cy="7" r="3"/><circle cx="9" cy="25" r="3"/><circle cx="23" cy="11" r="3"/><path d="M9 10 L9 22 M23 14 L23 18 9 18"/>`)
	icExternal  = mustGlyph(`<path d="M14 9 L3 9 3 29 23 29 23 18 M18 4 L28 4 28 14 M28 4 L14 18"/>`)
	icDownload  = mustGlyph(`<path d="M16 4 L16 22 M9 15 L16 22 23 15 M4 22 L4 28 28 28 28 22"/>`)
	icAttach    = mustGlyph(`<path d="M10 9 L10 24 C10 28 13 30 16 30 19 30 22 28 22 24 L22 6 C22 3 20 2 18 2 16 2 14 3 14 6 L14 23 C14 24 15 25 16 25 17 25 18 24 18 23 L18 9"/>`)
	icGrid      = mustGlyph(`<path d="M3 3 L13 3 13 13 3 13 Z M19 3 L29 3 29 13 19 13 Z M3 19 L13 19 13 29 3 29 Z M19 19 L29 19 29 29 19 29 Z"/>`)
	icMenu      = mustGlyph(`<path d="M4 8 L28 8 M4 16 L28 16 M4 24 L28 24"/>`)
	icSettings  = mustGlyph(`<path d="M13 2 L13 6 11 7 8 4 4 8 7 11 6 13 2 13 2 19 6 19 7 21 4 24 8 28 11 25 13 26 13 30 19 30 19 26 21 25 24 28 28 24 25 21 26 19 30 19 30 13 26 13 25 11 28 8 24 4 21 7 19 6 19 2 Z"/><circle cx="16" cy="16" r="4"/>`)
	icActivity  = mustGlyph(`<path d="M4 16 L11 16 14 29 18 3 21 16 28 16"/>`)
	icEye       = mustGlyph(`<circle cx="17" cy="15" r="1"/><circle cx="16" cy="16" r="6"/><path d="M2 16 C2 16 7 6 16 6 25 6 30 16 30 16 30 16 25 26 16 26 7 26 2 16 2 16 Z"/>`)
	icLightning = mustGlyph(`<path d="M18 13 L26 2 8 13 14 19 6 30 24 19 Z"/>`)
	icSend      = mustGlyph(`<path d="M2 16 L30 2 16 30 12 20 Z M30 2 L12 20"/>`)
	icOptions   = mustGlyph(`<path d="M28 6 L4 6 M28 16 L4 16 M28 26 L4 26 M24 3 L24 9 M8 13 L8 19 M20 23 L20 29"/>`)
	icSplitH    = mustGlyph(`<path d="M3 5 L29 5 29 27 3 27 Z M16 5 L16 27"/>`)
	icSplitV    = mustGlyph(`<path d="M3 5 L29 5 29 27 3 27 Z M3 16 L29 16"/>`)
	icSidebar   = mustGlyph(`<path d="M3 5 L29 5 29 27 3 27 Z M12 5 L12 27"/>`)
	icReload    = mustGlyph(`<path d="M29 16 C29 22 24 29 16 29 8 29 3 22 3 16 3 10 8 3 16 3 21 3 25 6 27 9 M20 10 L27 9 28 2"/>`)
	icHome      = mustGlyph(`<path d="M12 20 L12 30 4 30 4 12 16 2 28 12 28 30 20 30 20 20 Z"/>`)
	icKeyboard  = mustGlyph(`<path d="M2 7 L30 7 30 25 2 25 Z M7 12 L9 12 M13 12 L15 12 M19 12 L21 12 M24 12 L26 12 M7 17 L9 17 M13 17 L15 17 M19 17 L21 17 M10 21 L22 21"/>`)
	icQuote     = mustGlyph(`<path d="M4 6 L4 26 M11 10 L28 10 M11 16 L24 16 M11 22 L28 22"/>`)
	icStop      = mustGlyph(`<path d="M7 7 L25 7 25 25 7 25 Z"/>`)
)

func glyph(icon *ui.SVG, size float32, color s.Color) ui.Element {
	return ui.Icon(icon).Style(s.Width(size), s.Height(size), s.TextColor(color))
}

func feather(icon *ui.SVG, size float32, color s.Color) ui.Element {
	return glyph(icon, size, color)
}

func processKindIcon(kind, verb string) *ui.SVG {
	switch kind {
	case "subagent":
		if strings.Contains(strings.ToLower(verb), "scout") {
			return icEye
		}
		return icLightning
	case "job":
		return icActivity
	case "peer":
		return icSend
	default:
		return icTerminal
	}
}

func fileKindIcon(name string, dir bool) *ui.SVG {
	if dir {
		return icFolder
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".svg", ".ico", ".heic", ".avif":
		return icImage
	case ".mp4", ".mov", ".webm", ".mkv", ".avi", ".m4v":
		return icVideo
	case ".go", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".py", ".rs", ".c", ".h", ".cc", ".cpp", ".hpp",
		".java", ".kt", ".swift", ".rb", ".php", ".sh", ".bash", ".zsh", ".fish", ".sql", ".html", ".css",
		".scss", ".json", ".yaml", ".yml", ".toml", ".xml", ".proto", ".zig", ".lua", ".ex", ".exs":
		return icFileCode
	default:
		return icFile
	}
}
