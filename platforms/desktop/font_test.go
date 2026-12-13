package main

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestBundledMonoGrid(t *testing.T) {
	registered := false
	for _, f := range ui.FontFamilies() {
		if f.Name == mono && f.Registered {
			registered = true
		}
	}
	if !registered {
		t.Fatalf("%s is not registered, text will silently use a system font", mono)
	}
	// Arrows and the ellipsis are two cells in the non-terminal cut.
	const line = "iMW01l éÀœç→⇧↩…╭─┬╮│▼!=->"
	for _, weight := range []int{400, 500, 600, 700} {
		for _, size := range []float32{12, 14, 16, 24, 32} {
			glyphs := ui.Shape(line, ui.Font{Family: makeTheme(false).Font, Size: size, Weight: weight})
			if len(glyphs) != len([]rune(line)) {
				t.Fatalf("weight %d at %g: %d glyphs for %q", weight, size, len(glyphs), line)
			}
			for i, g := range glyphs {
				if abs32(g.Advance-size/2) > 0.01 || abs32(g.X-float32(i)*size/2) > 0.01 {
					t.Fatalf("%q at %g, weight %d: x=%g advance=%g, want cell %d at width %g", []rune(line)[i], size, weight, g.X, g.Advance, i, size/2)
				}
			}
		}
	}
}

func TestBundledWeights(t *testing.T) {
	// Identical advances don't catch a backend resolving all four faces to regular.
	var last int
	for _, weight := range []int{400, 500, 600, 700} {
		tt := ui.NewTester(func() {
			theme()
			ui.Text("Écrire À Montréal 01").Style(style.FontSize(24), style.FontWeight(style.Weight(weight)), style.TextColor(style.RGB(0, 0, 0)), style.Background(style.RGB(255, 255, 255)), style.Width(style.Fill), style.Height(style.Fill))
		}, 300, 50)
		tt.SetScale(2)
		img := tt.Image()
		ink := 0
		for i := 0; i < len(img.Pix); i += 4 {
			ink += int(img.Pix[i+3]) - int(img.Pix[i])
		}
		if ink <= last {
			t.Fatalf("weight %d had %d ink, previous weight %d", weight, ink, last)
		}
		last = ink
	}
}

func TestPromptMonoCaret(t *testing.T) {
	for _, scale := range []float32{1, 1.25, 1.5, 2} {
		a, tt := searchTester(t)
		tt.SetScale(scale)
		if err := tt.Focus("Message…"); err != nil {
			t.Fatal(err)
		}
		x := func() float32 {
			t.Helper()
			r, ok := tt.TextCaret()
			if !ok {
				t.Fatal("no caret")
			}
			return r.X
		}
		tt.Type("i")
		start := x()
		tt.Type("Wé→e\u0301")
		if dx := x() - start; abs32(dx-4*size/2) > 0.01 {
			t.Fatalf("%gx: four cells moved the caret %g", scale, dx)
		}
		tt.Key(ui.Shift, ui.KeyLeft)
		tt.Type("!")
		if got := a.drafts["one"]; got != "iWé→!" {
			t.Fatalf("%gx: replacing the decomposed accent left %q", scale, got)
		}
	}
}
