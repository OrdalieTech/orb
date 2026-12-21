package main

import (
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestAppearanceKeyboardAndPreferencePatches(t *testing.T) {
	o := testOrb(State{Self: self, Up: true, Prefs: ClientPrefs{HiddenPeers: []string{"hidden"}}}, Home{}, nil)
	read := captureOrbMessages(t, o)
	a := testApp(t, o)
	a.stack = []screen{{kind: "general", peer: self}}
	tt := ui.NewTester(a.view, 1080, 760)
	if err := tt.Focus("auto"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyRight)
	tt.SetDark(true)
	if a.tileClock.Theme().Dark || !tt.Focused("light") {
		t.Fatal("Light did not stay selected and focused")
	}
	tt.Key(0, ui.KeyRight)
	a.bumpData()
	tt.Frame()
	tt.SetDark(false)
	if !a.tileClock.Theme().Dark || !tt.Focused("dark") {
		t.Fatal("background update reset Dark or stole keyboard focus")
	}
	tt.Key(0, ui.KeyHome)
	tt.SetDark(false)
	if a.tileClock.Theme().Dark {
		t.Fatal("System did not follow light appearance")
	}
	tt.SetDark(true)
	if !a.tileClock.Theme().Dark {
		t.Fatal("System did not follow dark appearance")
	}
	if err := tt.Click("Zoom in"); err != nil {
		t.Fatal(err)
	}
	if a.tileClock.Zoom() != 1.1 || !tt.HasText("110%") {
		t.Fatal("zoom did not apply immediately")
	}
	tt.Key(cmd, ui.Key0)
	if a.tileClock.Zoom() != 1 {
		t.Fatal("actual size shortcut did not work inside Settings")
	}
	if err := tt.Click("strong"); err != nil {
		t.Fatal(err)
	}
	if a.inactiveOpacity() != 0.65 {
		t.Fatal("inactive pane dimming did not change")
	}
	var got []map[string]any
	for _, msg := range read() {
		if msg["do"] == "prefs.set" {
			got = append(got, msg)
		}
	}
	want := []map[string]any{
		{"do": "prefs.set", "prefs": map[string]any{"theme": "light"}},
		{"do": "prefs.set", "prefs": map[string]any{"theme": "dark"}},
		{"do": "prefs.set", "prefs": map[string]any{"theme": "auto"}},
		{"do": "prefs.set", "prefs": map[string]any{"font_scale": 1.1}},
		{"do": "prefs.set", "prefs": map[string]any{"font_scale": 1.0}},
		{"do": "prefs.set", "prefs": map[string]any{"unfocused_dim": 0.65}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("preference writes = %v, want %v", got, want)
	}
}

func TestAppearanceRestoresAtStartupAndFitsNarrowSettings(t *testing.T) {
	o := testOrb(State{}, Home{}, nil)
	a := testApp(t, o)
	tt := ui.NewTester(a.view, 440, 860)
	dim := 1.0
	o.state = State{Up: true, Self: self, Prefs: ClientPrefs{Theme: "dark", FontScale: 1.25, UnfocusedDim: &dim}}
	a.bumpData()
	tt.Frame()
	if !a.tileClock.Theme().Dark || a.tileClock.Zoom() != 1.25 || a.inactiveOpacity() != 1 {
		t.Fatal("first state did not restore appearance")
	}
	a.settings()
	a.bump()
	tt.Frame()
	// Narrow, Settings opens on its nav, which pushes a section's page.
	if err := tt.Click("General"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, name := range []string{"Theme", "auto", "light", "dark", "125%", "actual size", "subtle", "strong"} {
		r, ok := tt.Find(name)
		if !ok || r.W <= 0 || r.H <= 0 || r.X < 0 || r.X+r.W > 440 || r.Y < 0 || r.Y+r.H > 860 {
			t.Fatalf("%q outside narrow window: %+v", name, r)
		}
	}
}

func TestAppearanceRepaintsMountedSplit(t *testing.T) {
	for _, width := range []float32{1000, 1440} {
		a := carouselTestFixture(t)
		a.o.state.Tabs = append(a.o.state.Tabs, Tab{ID: "other", Peer: self, Loaded: true})
		inactive := a.active
		a.insert(inactive, "right", &tile{tab: "other"})
		tt := ui.NewTesterWith(a.view, width, 760, ui.TesterOptions{ReduceMotion: true})
		frames(tt, a.o)
		if (a.carouselScroll != nil) != (width >= carouselMinWidth) || inactive == a.active {
			t.Fatalf("unexpected split layout at width %g", width)
		}
		pane := inactive.at
		// In the light theme, dimming blends even the darkest text towards paper.
		ink := func() uint8 {
			img, r := tt.Image(), pane.Bounds()
			lowest := uint8(255)
			for y := int(r.Y) + 6; y < int(r.Y+r.H)-6; y++ {
				for x := int(r.X) + 6; x < int(r.X+r.W)-6; x++ {
					lowest = min(lowest, img.RGBAAt(x, y).R)
				}
			}
			return lowest
		}
		a.setSplitOpacity(1)
		tt.Frame()
		full := ink()
		a.setSplitOpacity(0.65)
		tt.Frame()
		if dimmed := ink(); !pane.Valid() || dimmed <= full {
			t.Fatalf("width %g: retained=%v, darkest red %d -> %d", width, pane.Valid(), full, dimmed)
		}
	}
}

func TestAppBlursOnlyUnderAWindow(t *testing.T) {
	o := testOrb(State{Self: self, Up: true}, Home{}, nil)
	a := testApp(t, o)
	tt := ui.NewTester(a.view, 1080, 760)
	tt.Frame()
	if a.veils.Peek() != 0 {
		t.Fatalf("the app is veiled with nothing open: %d", a.veils.Peek())
	}
	a.settings()
	a.bump()
	tt.Frame()
	if a.veils.Peek() != 1 {
		t.Fatalf("Settings shows, veils = %d", a.veils.Peek())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if a.settingsOpen() || a.veils.Peek() != 0 {
		t.Fatalf("Settings closed, still open %v or veiled %d", a.settingsOpen(), a.veils.Peek())
	}
}
