package main

import (
	"cmp"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// overviewAnim is the crisp ease-out curve shared by the Overview grid and workspace handoff.
var overviewAnim = ui.Animation{Duration: 220 * time.Millisecond, Ease: easeOut}

// onPinch handles continuous macOS/Wayland trackpad magnification.
// Pinching inward shrinks the workspace 1:1 into the Agent Overview grid; pinching outward in
// Overview zooms back into the active conversation.
func (a *app) onPinch(scale float32) {
	if scale <= 0 {
		return
	}
	// Ignore pinches while a blocking modal, viewer, terminal, or settings screen is open.
	if a.picker != nil || a.palette || a.launcher.open || a.exploring != "" || a.model != "" || a.rename != nil || a.viewing[0] != "" || len(a.stack) > 0 {
		return
	}
	if a.active != nil && a.active.shell {
		return
	}
	if len(a.o.state.Tabs) == 0 && !a.overview {
		return
	}
	now := time.Now()
	if now.Before(a.pinchCool) {
		return
	}
	if a.pinchScale == 0 || now.Sub(a.pinchAt) > 220*time.Millisecond {
		a.pinchScale = 1
	}
	a.pinchScale = min(max(a.pinchScale*scale, 0.55), 1.55)
	a.pinchAt = now

	if !a.overview && a.pinchScale <= 0.78 {
		a.overview = true
		a.pinchScale = 1
		a.pinchCool = now.Add(380 * time.Millisecond)
		a.bump()
		return
	}
	if a.overview && a.pinchScale >= 1.24 {
		a.overview = false
		a.pinchScale = 1
		a.pinchCool = now.Add(380 * time.Millisecond)
		a.bump()
	}
}

// settlePinch springs an uncommitted pinch smoothly back to 1.0 once the user lifts their fingers.
func (a *app) settlePinch() float32 {
	c := ui.Current()
	if a.pinchScale == 0 {
		a.pinchScale = 1
	}
	if a.pinchScale != 1 {
		const idle = 150 * time.Millisecond
		if elapsed := time.Since(a.pinchAt); elapsed >= idle {
			a.pinchScale = 1
		} else {
			c.After(idle-elapsed+10*time.Millisecond, func() { a.bump() })
		}
	}
	return a.pinchScale
}

// overviewCardHeight scales tile height adaptively as the number of open tabs grows.
func overviewCardHeight(count int) float32 {
	switch {
	case count <= 4:
		return 220
	case count <= 8:
		return 176
	default:
		return 148
	}
}

// formatTokens formats a token count compactly: 850, 14.2k, 1.2M.
func formatTokens(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1_000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

// orderedTabs are the conversations the view keeps loaded, in its order: no app orders them.
func (a *app) orderedTabs() []Tab {
	if a.o == nil {
		return nil
	}
	return a.o.state.Tabs // the view's order: activity
}

// overviewTurnInfo extracts key operational signals from a tab's latest turn without extra RPCs.
type overviewTurnInfo struct {
	finished   bool   // latest turn completed with assistant output or actions
	failed     int    // failed tool count in the latest turn
	work       string // the last run's sentence, as the view words it
	liveStep   string // active tool/subagent target when running
	answer     string // final assistant answer excerpt
	hasContent bool
}

func overviewTurn(t Tab, rows []Row) overviewTurnInfo {
	var info overviewTurnInfo
	if len(rows) > 0 {
		info.hasContent = true
	}
	// Scan from the last user message forward so work/failed/answer describe the latest turn.
	turnStart := 0
	for i := len(rows) - 1; i >= 0; i-- {
		if rows[i].Kind == "you" {
			turnStart = i + 1
			break
		}
	}
	var answerParts []string
	for _, r := range rows[turnStart:] {
		switch r.Kind {
		case "run":
			info.failed += r.Failed
			if say := said(r.Say); say != "" {
				info.work = say
			}
			if r.Live && r.Now != "" {
				info.liveStep = r.Now
			}
		case "md":
			if r.Block != nil {
				if txt := strings.TrimSpace(blockToMarkdown(*r.Block)); txt != "" {
					answerParts = append(answerParts, txt)
				}
			}
		case "note":
			if txt := strings.TrimSpace(r.Text); txt != "" {
				answerParts = append(answerParts, txt)
			}
		case "peer":
			if r.Exchange != nil && r.Exchange.Live && r.Exchange.Who != "" {
				info.liveStep = r.Exchange.Who
			}
		}
	}
	if len(answerParts) > 0 {
		info.answer = excerptText(strings.Join(answerParts, "\n"), 360)
	}
	if !t.Busy && !t.Streaming && t.Ask == nil && !t.Asleep {
		if t.Unread > 0 || len(answerParts) > 0 || info.work != "" {
			info.finished = true
		}
	}
	if t.Busy || t.Streaming {
		if info.liveStep == "" {
			if act := collectTabActivity(&t, rows); len(act.Processes) > 0 {
				if len(act.Processes) > 1 {
					info.liveStep = fmt.Sprintf("%d running · %s", len(act.Processes), cmp.Or(act.Processes[0].Target, act.Processes[0].Verb))
				} else {
					p0 := act.Processes[0]
					info.liveStep = strings.Join(nonEmpty(p0.Verb, p0.Target), " · ")
				}
			} else if s := strings.TrimSpace(t.Status); s != "" {
				info.liveStep = s
			}
		}
	}
	return info
}

func shortOverviewModel(raw string) string {
	if raw == "" {
		return ""
	}
	if _, id, ok := strings.Cut(raw, "/"); ok {
		return id
	}
	return raw
}

func overviewFolder(cwd string) string {
	clean := strings.TrimRight(strings.TrimSpace(cwd), "/")
	if clean == "" || clean == "/" {
		return ""
	}
	return path.Base(clean)
}

func overviewState(t Tab) string {
	if t.Ask != nil {
		return "Needs you"
	}
	if t.Busy || t.Streaming {
		return "Running"
	}
	return "Idle"
}

func overviewStateWithRows(t Tab, rows []Row) string {
	if s := overviewState(t); s != "Idle" {
		return s
	}
	if overviewTurn(t, rows).finished {
		return "Done"
	}
	return "Idle"
}

func overviewCounts(tabs []Tab) map[string]int {
	counts := map[string]int{"": len(tabs)}
	for _, t := range tabs {
		counts[overviewState(t)]++
	}
	return counts
}

func overviewCountsWithRows(tabs []Tab, rowsByTab map[string][]Row) map[string]int {
	counts := map[string]int{"": len(tabs)}
	for _, t := range tabs {
		counts[overviewStateWithRows(t, rowsByTab[t.ID])]++
	}
	return counts
}

// overviewTail builds a multi-line excerpt of the latest activity in a conversation.
func overviewTail(rows []Row) string {
	start := max(0, len(rows)-8)
	var out []string
	for _, r := range rows[start:] {
		switch r.Kind {
		case "you":
			if s := strings.TrimSpace(r.Text); s != "" {
				line, _, _ := strings.Cut(s, "\n")
				out = append(out, "› "+excerptText(line, 160))
			}
		case "md":
			if r.Block != nil {
				if s := strings.TrimSpace(blockToMarkdown(*r.Block)); s != "" {
					out = append(out, excerptText(s, 420))
				}
			}
		case "run":
			if say := said(r.Say); say != "" {
				out = append(out, say)
			} else if len(r.Actions) == 1 {
				a := r.Actions[0]
				out = append(out, excerptText(strings.TrimSpace(a.Did+" "+a.Target), 140))
			}
		case "note":
			if s := strings.TrimSpace(r.Text); s != "" {
				out = append(out, excerptText(s, 200))
			}
		}
	}
	return strings.Join(out, "\n")
}

func excerptText(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > maxRunes {
		return string(r[:maxRunes]) + "…"
	}
	return s
}

// The nine cells fill in attention order: requests, active agents, then idle tabs.
func (a *app) overviewButton() {
	pal := p()
	counts := overviewCounts(a.o.state.Tabs)
	waiting, running := counts["Needs you"], counts["Running"]
	btn := hover(ui.Row().Style(style.Width(28), style.Height(28), style.Radius(6), style.Justify(style.Center), style.Align(style.Center)), pal.hover)
	if a.overview {
		btn.Style(style.Background(pal.recessed))
	}
	btn.Children(func() {
		ui.Box().Style(style.Width(16), style.Height(16)).Draw(func(pt *ui.Painter, r ui.Rect) {
			for i := range 9 {
				ink := pal.rule
				switch {
				case i < waiting:
					ink = pal.amber
				case i < waiting+running:
					ink = pal.active
				case i < counts[""]:
					ink = pal.meta
				}
				pt.Fill(ui.Rect{X: r.X + float32(i%3)*6, Y: r.Y + float32(i/3)*6, W: 4, H: 4}, ink, 0)
			}
		})
	})
	if press(btn.Tooltip(fmt.Sprintf("Overview  %s · %d running · %d need input", keys("G"), running, waiting))) {
		a.overview = !a.overview
		a.pinchScale = 1
	}
}
