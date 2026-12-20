package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// The sidebar's edge drags its width, in moves as a real pointer sends them: many small steps,
// the pointer running ahead of the edge between frames.
func TestSidebarEdgeDragsItsWidth(t *testing.T) {
	o := testOrb(State{Self: self, Up: true}, Home{}, nil)
	a := testApp(t, o)
	a.navMode = "sidebar"
	tt := ui.NewTesterWith(a.view, 1280, 820, ui.TesterOptions{})
	frames(tt, o)
	x, y := a.sidebarEffectiveWidth()-1, float32(400)
	tt.PressButton(ui.Point{X: x, Y: y}, 0, 1)
	for i := 1; i <= 10; i++ {
		tt.MoveTo(ui.Point{X: x + float32(i*8), Y: y})
	}
	tt.ReleaseButton(ui.Point{X: x + 80, Y: y}, 0)
	frames(tt, o)
	if got := a.sidebarEffectiveWidth(); got < defaultSidebarWidth+70 {
		t.Fatalf("dragging the edge 80 to the right left the sidebar at %v (from %v)", got, float32(defaultSidebarWidth))
	}
}
