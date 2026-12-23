package modes

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/tui"
)

func waitUntil(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); !done(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for " + what)
		}
	}
}

func showPictures(t *testing.T) {
	previous := tui.GetCapabilities()
	tui.SetCapabilities(tui.TerminalCapabilities{Images: tui.ImageProtocolKitty, TrueColor: true, Placeholders: true})
	t.Cleanup(func() { tui.SetCapabilities(previous) })
}

func testImage(t *testing.T, width, height int) *ai.ImageContent {
	t.Helper()
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}
	return &ai.ImageContent{Data: base64.StdEncoding.EncodeToString(encoded.Bytes()), MimeType: "image/png"}
}

// Thumbnails sit beside each other, each opens its own image, and a narrow terminal stacks them.
func TestImageStripOpensTheOneClicked(t *testing.T) {
	initTestTheme(t)
	showPictures(t)
	content := []*ai.ImageContent{testImage(t, 400, 200), testImage(t, 200, 400)}
	opened := -1
	strip := newImageStrip(content, 20, 6, 3, func(_ []*ai.ImageContent, index int) { opened = index })
	click := func(row, column int) {
		opened = -1
		strip.HandleMouse(tui.MouseEvent{Type: tui.MousePress, Row: row, Column: column})
		strip.HandleMouse(tui.MouseEvent{Type: tui.MouseRelease, Row: row, Column: column})
	}
	wide := strip.Render(80)
	for _, line := range wide {
		if tui.VisibleWidth(line) != tui.VisibleWidth(wide[0]) {
			t.Fatalf("rows differ in width: %q", wide)
		}
	}
	second := strip.placed[1]
	if click(0, 4); opened != 0 {
		t.Fatalf("the first opened %d", opened)
	}
	if click(second.row, second.column); opened != 1 {
		t.Fatalf("the second opened %d", opened)
	}
	if click(0, 0); opened != -1 {
		t.Fatal("the margin opened an image")
	}
	if narrow := strip.Render(26); len(narrow) <= len(wide) || strip.placed[1].row == 0 {
		t.Fatal("a narrow terminal did not stack the thumbnails")
	}
	strip.oneRow = true
	if strip.Render(26); len(strip.placed) != 1 || strip.placed[0].view != strip.views[1] {
		t.Fatal("one row should keep the latest image")
	}
}

// The draft shows the images its markers name, and closing the large view gives the keys back.
func TestDraftImagesFollowTheMarkers(t *testing.T) {
	initTestTheme(t)
	showPictures(t)
	mode := newRestoreMode(t)
	mode.pendingImages = []*ai.ImageContent{testImage(t, 400, 200), nil}
	mode.ui.SetFocus(mode.editor)
	draft := &draftImages{mode: mode}
	if lines := draft.Render(80); len(lines) != 0 {
		t.Fatalf("an image no marker names shows: %q", lines)
	}
	mode.editor.SetText("[Image #1] and [Image #2]")
	if draft.Render(80); draft.strip == nil || len(draft.strip.content) != 1 {
		t.Fatal("the draft should show its one image that is ready")
	}
	mode.openImage(draft.strip.content, 0)
	if !mode.ui.HasOverlay() {
		t.Fatal("no large view")
	}
	viewer := &imageViewer{content: draft.strip.content, ui: mode.ui, size: func() (int, int) { return 80, 24 }, close: func() {}}
	if lines := viewer.Render(80); len(lines) != 24 || !strings.Contains(strings.Join(lines, "\n"), "400 × 200") {
		t.Fatalf("large view = %q", lines)
	}
}
