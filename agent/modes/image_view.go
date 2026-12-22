package modes

import (
	"fmt"
	"slices"
	"strings"

	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/tui"

	theme "github.com/OrdalieTech/orb/agent/modes/theme"
)

// imageStrip lays images side by side as thumbnails, in a message, under a step or above the
// composer; a click opens one large.
type imageStrip struct {
	content []*ai.ImageContent
	views   []*tui.Image
	left    int  // the margin before them
	end     bool // against the right edge
	oneRow  bool // only the last ones that fit beside each other
	placed  []placedImage
}

type placedImage struct {
	view                 *tui.Image
	row, column, columns int
	rows                 int
}

func newImageStrip(content []*ai.ImageContent, columns, rows, left int, open func(content []*ai.ImageContent, index int)) *imageStrip {
	strip := &imageStrip{content: content, left: left}
	for index, image := range content {
		var click func()
		if open != nil {
			click = func() { open(content, index) }
		}
		strip.views = append(strip.views, tui.NewImage(image.Data, image.MimeType,
			tui.ImageTheme{FallbackColor: func(text string) string { return theme.FG("dim", text) }},
			&tui.ImageOptions{MaxWidthCells: &columns, MaxHeightCells: &rows, OnClick: click},
			tui.GetImageDimensions(image.Data, image.MimeType)))
	}
	return strip
}

func (strip *imageStrip) Invalidate() {
	for _, view := range strip.views {
		view.Invalidate()
	}
}

const imageGap = 2

func (strip *imageStrip) Render(width int) []string {
	strip.placed = strip.placed[:0]
	room := max(1, width-strip.left)
	if !tui.GetCapabilities().Placeholders {
		// Images drawn at the cursor cannot share a row.
		var lines []string
		for _, view := range strip.views {
			for _, line := range view.Render(room) {
				if line != "" {
					line = strings.Repeat(" ", strip.left) + line
				}
				lines = append(lines, line)
			}
		}
		return lines
	}
	type block struct {
		view    *tui.Image
		lines   []string
		columns int
	}
	var rows [][]block
	used := 0
	for _, view := range strip.views {
		lines := view.Render(room)
		next := block{view, lines, tui.VisibleWidth(lines[0])}
		if len(rows) == 0 || used+imageGap+next.columns > room {
			rows, used = append(rows, nil), -imageGap
		}
		rows[len(rows)-1] = append(rows[len(rows)-1], next)
		used += imageGap + next.columns
	}
	if strip.oneRow && len(rows) > 1 {
		rows = rows[len(rows)-1:]
	}
	var lines []string
	for index, row := range rows {
		if index > 0 {
			lines = append(lines, "")
		}
		height, columns := 0, -imageGap
		for _, block := range row {
			height, columns = max(height, len(block.lines)), columns+imageGap+block.columns
		}
		start := strip.left
		if strip.end {
			start = max(0, width-columns-strip.left)
		}
		top, column := len(lines), start
		drawn := make([]string, height)
		for line := range drawn {
			drawn[line] = strings.Repeat(" ", start)
		}
		for index, block := range row {
			gap := imageGap
			if index == len(row)-1 {
				gap = 0
			}
			// Beside the composer they stand on one line; in the text they hang from one.
			offset := 0
			if strip.end {
				offset = height - len(block.lines)
			}
			for line := range drawn {
				cells := strings.Repeat(" ", block.columns)
				if line >= offset && line-offset < len(block.lines) {
					cells = block.lines[line-offset]
				}
				drawn[line] += cells + strings.Repeat(" ", gap)
			}
			strip.placed = append(strip.placed, placedImage{view: block.view, row: top + offset, rows: len(block.lines), column: column, columns: block.columns})
			column += block.columns + gap
		}
		lines = append(lines, drawn...)
	}
	return lines
}

func (strip *imageStrip) HandleMouse(event tui.MouseEvent) bool {
	for _, image := range strip.placed {
		if event.Row >= image.row && event.Row < image.row+image.rows && event.Column >= image.column && event.Column < image.column+image.columns {
			event.Row, event.Column = event.Row-image.row, event.Column-image.column
			return image.view.HandleMouse(event)
		}
	}
	return false
}

// imagesOf are the images among a message's or a tool result's blocks.
func imagesOf[Block any](content []Block) []*ai.ImageContent {
	var images []*ai.ImageContent
	for _, block := range content {
		if image, ok := any(block).(*ai.ImageContent); ok && image != nil && image.Data != "" {
			images = append(images, image)
		}
	}
	return images
}

// imageViewer fills the terminal with one image; the arrows step through its neighbours, and esc or a
// click closes it.
type imageViewer struct {
	content []*ai.ImageContent
	index   int
	size    func() (columns, rows int)
	ui      tui.RenderRequester
	close   func()
	view    *tui.Image
	key     [3]int
}

func (viewer *imageViewer) Invalidate() {}

func (viewer *imageViewer) Render(width int) []string {
	_, height := viewer.size()
	image := viewer.content[viewer.index]
	dimensions := tui.GetImageDimensions(image.Data, image.MimeType)
	columns, rows := max(1, width-4), max(1, height-4)
	if key := [3]int{viewer.index, columns, rows}; viewer.view == nil || viewer.key != key {
		viewer.view, viewer.key = tui.NewImage(image.Data, image.MimeType, tui.ImageTheme{}, &tui.ImageOptions{MaxWidthCells: &columns, MaxHeightCells: &rows}, dimensions), key
	}
	picture := viewer.view.Render(width)
	lines := make([]string, max(0, (height-2-len(picture))/2), height)
	for _, line := range picture {
		lines = append(lines, strings.Repeat(" ", max(0, (width-tui.VisibleWidth(picture[0]))/2))+line)
	}
	for len(lines) < height-2 {
		lines = append(lines, "")
	}
	var caption []string
	if dimensions != nil {
		caption = append(caption, fmt.Sprintf("%d × %d", dimensions.WidthPx, dimensions.HeightPx))
	}
	if len(viewer.content) > 1 {
		caption = append(caption, fmt.Sprintf("← %d of %d →", viewer.index+1, len(viewer.content)))
	}
	text := tui.TruncateToWidth(strings.Join(append(caption, "esc close"), " · "), width, "", false)
	return append(lines, strings.Repeat(" ", max(0, (width-tui.VisibleWidth(text))/2))+theme.FG("dim", text), "")
}

func (viewer *imageViewer) HandleInput(event tui.KeyEvent) {
	step := 0
	switch bindings := tui.GetKeybindings(); {
	case tui.MatchesKey(event.Raw, "left"):
		step = -1
	case tui.MatchesKey(event.Raw, "right"):
		step = 1
	case bindings.Matches(event.Raw, "tui.select.cancel"), bindings.Matches(event.Raw, "tui.select.confirm"), event.Raw == "q", event.Raw == " ":
		viewer.close()
		return
	}
	viewer.index = min(max(viewer.index+step, 0), len(viewer.content)-1)
	viewer.ui.RequestRender()
}

func (viewer *imageViewer) HandleMouse(event tui.MouseEvent) bool {
	if event.Type == tui.MouseRelease {
		viewer.close()
	}
	return event.Type == tui.MousePress || event.Type == tui.MouseRelease
}

// openImage shows an image large. A terminal that only draws images at the cursor has no room for one
// over the page, and keeps the thumbnail.
func (mode *InteractiveMode) openImage(content []*ai.ImageContent, index int) {
	if !tui.GetCapabilities().Placeholders {
		return
	}
	viewer := &imageViewer{content: content, index: index, ui: mode.ui, size: func() (int, int) {
		return mode.ui.Terminal().Columns(), mode.ui.Terminal().Rows()
	}}
	handle := mode.ui.ShowOverlay(viewer, tui.OverlayOptions{Width: tui.PercentSize(100), MaxHeight: tui.PercentSize(100), Anchor: tui.OverlayTopLeft})
	viewer.close = func() {
		handle.Hide()
		mode.ui.RequestRender()
	}
}

// draftImages shows the images the draft carries above the composer, at its right edge.
type draftImages struct {
	mode  *InteractiveMode
	strip *imageStrip
}

func (draft *draftImages) Invalidate() {
	if draft.strip != nil {
		draft.strip.Invalidate()
	}
}

func (draft *draftImages) Render(width int) []string {
	content := draft.mode.imagesIn(draft.mode.editor.GetText())
	if len(content) == 0 || !tui.GetCapabilities().Placeholders || !draft.mode.showImages() {
		draft.strip = nil
		return nil
	}
	if draft.strip == nil || !slices.Equal(draft.strip.content, content) {
		draft.strip = newImageStrip(content, 24, 5, 2, draft.mode.openImage)
		draft.strip.end, draft.strip.oneRow = true, true
	}
	return draft.strip.Render(width)
}

func (draft *draftImages) HandleMouse(event tui.MouseEvent) bool {
	return draft.strip != nil && draft.strip.HandleMouse(event)
}

// imagesIn are the draft's images text still mentions.
func (mode *InteractiveMode) imagesIn(text string) []*ai.ImageContent {
	mode.mu.Lock()
	defer mode.mu.Unlock()
	return mode.imagesInLocked(text)
}

func (mode *InteractiveMode) imagesInLocked(text string) []*ai.ImageContent {
	images := make([]*ai.ImageContent, 0, len(mode.pendingImages))
	for index, image := range mode.pendingImages {
		if image != nil && strings.Contains(text, fmt.Sprintf("[Image #%d]", index+1)) {
			images = append(images, image)
		}
	}
	return images
}
