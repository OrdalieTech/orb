package tui

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"
)

// A picture is text to everything but the terminal: its pixels go out once, scrolling it only moves
// its cells, new pixels go out alone, and the terminal is told to forget it at the end.
func TestPicturesScrollAsText(t *testing.T) {
	previous := GetCapabilities()
	SetCapabilities(TerminalCapabilities{Images: ImageProtocolKitty, TrueColor: true, Placeholders: true})
	t.Cleanup(func() { SetCapabilities(previous) })
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 200, 100))); err != nil {
		t.Fatal(err)
	}
	data := base64.StdEncoding.EncodeToString(encoded.Bytes())
	clicked := 0
	columns := 10
	photo := NewImage(data, "image/png", ImageTheme{}, &ImageOptions{MaxWidthCells: &columns, OnClick: func() { clicked++ }}, GetImageDimensions(data, "image/png"))
	live := NewPicture(ImageCellSize{Columns: 4, Rows: 1}, nil)
	live.Draw(image.NewRGBA(image.Rectangle{Max: live.Pixels()}))
	body := &mutableLines{lines: append(append([]string{"above"}, photo.Render(40)...), live.Lines()[0])}

	terminal := newFakeTerminal(40, 12)
	ui := NewTUI(terminal)
	ui.AddChild(body)
	if err := ui.Start(); err != nil {
		t.Fatal(err)
	}
	written := func() string {
		terminal.mu.Lock()
		defer terminal.mu.Unlock()
		return strings.Join(terminal.writes, "")
	}
	sent := func(picture *Picture) int { return strings.Count(written(), fmt.Sprintf("i=%d", picture.id)) }
	settle := func(what string, done func() bool) {
		t.Helper()
		for deadline := time.Now().Add(2 * time.Second); !done(); time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: wrote %q", what, written())
			}
		}
	}
	settle("first frame", func() bool { return sent(photo.picture) == 1 && sent(live) == 1 })
	if text := plainTerminalText(body.lines[1]); strings.TrimSpace(text) != "" {
		t.Fatalf("a picture copied as %q", text)
	}

	ui.renderMu.Lock()
	body.lines = append([]string{"one more"}, body.lines...)
	ui.renderMu.Unlock()
	ui.RequestRender()
	settle("scrolled frame", func() bool { return strings.Contains(written(), "one more") })
	if sent(photo.picture) != 1 || sent(live) != 1 {
		t.Fatal("scrolling sent the pixels again")
	}

	pixels := image.NewRGBA(image.Rectangle{Max: live.Pixels()})
	pixels.Set(1, 1, color.White)
	live.Draw(pixels)
	ui.RequestRender()
	settle("new pixels", func() bool { return sent(live) == 2 })

	photo.HandleMouse(MouseEvent{Type: MousePress})
	photo.HandleMouse(MouseEvent{Type: MouseRelease})
	if clicked != 1 {
		t.Fatalf("clicks = %d", clicked)
	}
	if err := ui.Stop(); err != nil {
		t.Fatal(err)
	}
	if output := written(); !strings.Contains(output, DeleteKittyImage(photo.picture.id)) || !strings.Contains(output, DeleteKittyImage(live.id)) {
		t.Fatal("the terminal kept the pictures")
	}
}
