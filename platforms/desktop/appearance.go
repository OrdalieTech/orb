package main

import (
	"cmp"
	"fmt"
	"math"
	"runtime"
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const defaultSplitOpacity = 0.84

// State snapshots already in flight can predate a local edit. Seed the window once,
// leaving any choices made while the first state was arriving intact.
func (a *app) restoreAppearance(c *ui.Context) {
	if a.appearanceLoaded {
		return
	}
	prefs := a.o.state.Prefs
	if !a.o.state.Up && a.o.state.Self == "" && prefs.Theme == "" && prefs.FontScale == 0 && prefs.UnfocusedDim == nil {
		return
	}
	a.appearanceLoaded = true
	if a.themeMode == "" {
		switch prefs.Theme {
		case "light", "dark":
			a.themeMode = prefs.Theme
			applyTheme(c, a.themeMode)
		default:
			a.themeMode = "auto"
		}
	}
	if a.scale == 0 && prefs.FontScale > 0 {
		a.scale = float32(min(max(prefs.FontScale, 0.75), 1.6))
		c.SetZoom(a.scale)
	}
	if a.splitOpacity.Peek() == 0 && prefs.UnfocusedDim != nil {
		a.splitOpacity.Set(min(max(*prefs.UnfocusedDim, 0.50), 1))
	}
	if a.navMode == "" && (prefs.NavMode == "sidebar" || prefs.NavMode == "topbar") {
		a.navMode = prefs.NavMode
	}
	if a.sidebarSide == "" && (prefs.SidebarSide == "left" || prefs.SidebarSide == "right") {
		a.sidebarSide = prefs.SidebarSide
	}
	if a.sidebarWidth == 0 && prefs.SidebarWidth >= 190 {
		a.sidebarWidth = min(prefs.SidebarWidth, 360)
	}
	if prefs.SidebarRecent != nil {
		a.sidebarHideRecent = !*prefs.SidebarRecent
	}
}

func (a *app) inactiveOpacity() float64 {
	return cmp.Or(a.splitOpacity.Get(), defaultSplitOpacity)
}

// ClientPrefs omits unset fields, so edits never overwrite other client preferences.
func (a *app) saveAppearance(patch ClientPrefs) {
	if a.o != nil {
		a.o.send("prefs.set", "prefs", patch)
	}
}

func (a *app) setZoom(scale float32) {
	if cmp.Or(a.scale, 1) == scale {
		return
	}
	a.scale = scale
	if a.tileClock != nil {
		a.tileClock.SetZoom(scale)
	}
	a.saveAppearance(ClientPrefs{FontScale: math.Round(float64(scale)*100) / 100})
}

func (a *app) setSplitOpacity(opacity float64) {
	if a.inactiveOpacity() == opacity {
		return
	}
	a.splitOpacity.Set(opacity)
	a.saveAppearance(ClientPrefs{UnfocusedDim: &opacity})
}

func appearanceChoices(name string, labels []string, index *ui.Signal[int], choose func(int)) *ui.ChoiceElement {
	group := ui.Segmented(index, labels...).FillEqually()
	group.Label(name).OnChange(func() { choose(index.Peek()) })
	for i := range labels {
		group.Choice(i).Style(style.Padding(7, 2), style.Cursor(style.CursorPointer),
			style.Checked(style.Background(style.Palette.Accent), style.TextColor(style.Palette.AccentText), style.FontWeight(style.Weight(strong))))
	}
	return group
}

func (a *app) appearanceScreen() {
	c := ui.Current()
	heading := func(name string, detail func() string) {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Padding(10, 0, 0)).Children(func() {
			ui.Text(name).Style(style.Grow(1), style.FontSize(16), style.FontWeight(style.Weight(strong)))
			ui.Text(detail).Style(style.TextColor(style.Palette.TextMuted))
		})
	}
	page(func() {
		ui.Text("APPEARANCE").Role(ui.RoleHeading).Level(1).Style(style.FontWeight(style.Bold), style.Padding(6, margin, 8),
			style.FontSize(func() float32 { return min(48, c.Size().Get().Width*0.15) }), style.SingleLine(true))
	}, func() {
		modes := []string{"auto", "light", "dark"}
		mode := ui.NewSignal(slices.Index(modes, cmp.Or(a.themeMode, "auto")))
		heading("Theme", func() string {
			if mode.Get() != 0 {
				return ""
			}
			if runtime.GOOS == "darwin" {
				return "Follows macOS"
			}
			return "Follows system"
		})
		themes := appearanceChoices("Theme", []string{"System", "Light", "Dark"}, mode, func(i int) {
			a.themeMode = modes[i]
			applyTheme(c, a.themeMode)
			a.saveAppearance(ClientPrefs{Theme: a.themeMode})
		})
		themes.Choice(mode.Peek()).Focus(ui.FocusOptions{PreventScroll: true})

		heading("Text and interface", func() string { return fmt.Sprintf("%.0f%%", c.Zoom()*100) })
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(6)).Children(func() {
			ui.Button("−").Label("Zoom out").Disabled(func() bool { return c.Zoom() <= 0.75 }).OnClick(func() { a.zoomBy(-1) })
			ui.Button("+").Label("Zoom in").Disabled(func() bool { return c.Zoom() >= 1.6 }).OnClick(func() { a.zoomBy(1) })
			ui.Spacer()
			ui.Button("Actual size").Disabled(func() bool { return c.Zoom() == 1 }).OnClick(a.resetZoom)
		})

		heading("Dim inactive panes", func() string { return fmt.Sprintf("%.0f%%", (1-a.inactiveOpacity())*100) })
		opacities := []float64{1, defaultSplitOpacity, 0.65}
		dim := ui.NewSignal(slices.Index(opacities, cmp.Or(a.splitOpacity.Peek(), defaultSplitOpacity)))
		appearanceChoices("Dim inactive panes", []string{"Off", "Subtle", "Strong"}, dim, func(i int) {
			a.setSplitOpacity(opacities[i])
		})

		navModes := []string{"topbar", "sidebar"}
		navIdx := ui.NewSignal(slices.Index(navModes, cmp.Or(a.navMode, "topbar")))
		heading("Navigation", func() string { return "" })
		appearanceChoices("Navigation", []string{"Top bar", "Sidebar"}, navIdx, func(i int) {
			a.setNavMode(navModes[i])
		})

		ui.Show(func() bool { return navIdx.Get() == 1 }, func() {
			sides := []string{"left", "right"}
			sideIdx := ui.NewSignal(slices.Index(sides, cmp.Or(a.sidebarSide, "left")))
			heading("Sidebar side", func() string { return "" })
			appearanceChoices("Sidebar side", []string{"Left", "Right"}, sideIdx, func(i int) {
				a.setSidebarSide(sides[i])
			})

			widths := []int{210, defaultSidebarWidth, 310}
			curW := int(a.sidebarEffectiveWidth())
			wSel := 1
			if curW <= 225 {
				wSel = 0
			} else if curW >= 285 {
				wSel = 2
			}
			widthIdx := ui.NewSignal(wSel)
			heading("Sidebar width", func() string { return fmt.Sprintf("%dpx", widths[widthIdx.Get()]) })
			appearanceChoices("Sidebar width", []string{"Compact", "Normal", "Wide"}, widthIdx, func(i int) {
				a.setSidebarWidth(widths[i])
			})

			recIdx := ui.NewSignal(map[bool]int{true: 0, false: 1}[a.showSidebarRecent()])
			heading("Recent threads", func() string { return "" })
			appearanceChoices("Recent threads", []string{"Show", "Hide"}, recIdx, func(i int) {
				a.setSidebarRecent(i == 0)
			})
		})
	})
}
