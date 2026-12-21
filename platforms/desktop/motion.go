package main

import (
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The motion of docs/DESIGN.md. Every curve eases out or in and out, never bounces, and every
// animation cuts to its end state under Reduce Motion: MyGo's transitions do so for pose, position
// and size, and the painted ones (dials, orbits, traces, the timeline) ask motion() first.
var (
	easeIn = ui.CubicBezier(0.42, 0, 1, 1)

	fadeQuick  = ui.Animation{Duration: 150 * time.Millisecond, Ease: easeOut} // stamps and previews cross-fade
	folding    = ui.Animation{Duration: 180 * time.Millisecond, Ease: easeOut} // a step list opening
	rowSlide   = ui.Animation{Duration: 180 * time.Millisecond, Ease: easeOut} // sidebar rows to their new place
	rosterRise = ui.Animation{Duration: 180 * time.Millisecond, Ease: easeOut} // overview rows, first opening
	wipeIn     = ui.Animation{Duration: 260 * time.Millisecond, Ease: drawer}  // the question takeover
	wipeOut    = ui.Animation{Duration: 200 * time.Millisecond, Ease: easeIn}  // and its leaving
	flashing   = ui.Animation{Duration: 100 * time.Millisecond, Ease: easeOut} // a chosen answer's flash
)

// The frequency gate: an action done often becomes instant. A use counts once per 400 ms (a sheet
// built twice in a frame is one opening); after three uses within a minute the action's motion is
// skipped until the pace drops, so what someone repeats stops animating.
var (
	gateMu sync.Mutex
	gate   = map[string][]time.Time{}
)

func often(key string) bool {
	gateMu.Lock()
	defer gateMu.Unlock()
	now := time.Now()
	seen := gate[key]
	for len(seen) > 0 && now.Sub(seen[0]) > time.Minute {
		seen = seen[1:]
	}
	if len(seen) == 0 || now.Sub(seen[len(seen)-1]) > 400*time.Millisecond {
		seen = append(seen, now)
	}
	gate[key] = seen
	return len(seen) > 3
}

// onceDone holds what animates once per session (the overview's first opening).
var (
	onceMu   sync.Mutex
	onceDone = map[string]bool{}
)

// once reports whether key comes for the first time this session, and marks it come.
func once(key string) bool {
	onceMu.Lock()
	defer onceMu.Unlock()
	if onceDone[key] {
		return false
	}
	onceDone[key] = true
	return true
}

// stillNow says the system asks for less motion: what animates cuts to its end state.
func stillNow() bool { return ui.Current().Preferences().ReduceMotion }

// sheetMotion is how menus, pickers and sheets come and go: from their anchor in 160 ms (scale 0.98
// and a fade), out in 120 ms; instant once opened often, and under Reduce Motion.
func sheetMotion() s.Attr {
	if stillNow() || often("sheet") {
		return s.Of()
	}
	return s.Of(
		s.Enter(s.Opacity(0), s.Scale(0.98)), s.Exit(s.Opacity(0), s.Scale(0.98)),
		ui.Animate(&ui.Transition{Animation: opening, Opacity: true, Pose: true, ExitDuration: 120 * time.Millisecond}),
	)
}

// crossFade is how a stamp or a preview line changes: the new one fades in over 150 ms.
func crossFade() s.Attr {
	if stillNow() {
		return s.Of()
	}
	return s.Of(s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)), ui.Animate(&ui.Transition{Animation: fadeQuick, Opacity: true, Colors: true}))
}

// stepIn is how a new row of the live step list comes: a 120 ms fade.
func stepIn() s.Attr {
	if stillNow() {
		return s.Of()
	}
	return s.Of(s.Enter(s.Opacity(0)), ui.Animate(&ui.Transition{Animation: hovering, Opacity: true}))
}
