package main

import (
	"cmp"
	"math"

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
	if a.sidebarWidth == 0 && prefs.SidebarWidth >= minSidebarWidth {
		a.sidebarWidth = min(prefs.SidebarWidth, maxSidebarWidth)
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
