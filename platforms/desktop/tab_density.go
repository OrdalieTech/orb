package main

import (
	"math"
	"strings"
	"unicode/utf8"
)

var tabStopWords = map[string]bool{
	"fix": true, "add": true, "update": true, "implement": true,
	"investigate": true, "refactor": true, "debug": true, "audit": true,
	"check": true, "test": true, "review": true, "optimize": true,
	"verify": true, "draft": true, "polish": true, "migrate": true,
	"benchmark": true, "the": true, "a": true, "an": true,
}

const desktopTabCharW float32 = 7.0

type tabPaneInput struct {
	title  string
	active bool
	asking bool
	dirty  bool
	isFile bool
}

type tabLayoutInput struct {
	title  string
	active bool
	asking bool
	unread int
	dirty  bool
	isFile bool
	panes  []tabPaneInput
}

type tabPaneLayout struct {
	w, padL, padR, innerGap float32
	label                   string
}

type tabLayoutItem struct {
	w, padL, padR, innerGap float32
	label                   string
	mode                    string // "full", "smart", "split"
	badgeMode               string // "text", "compact"
	panes                   []tabPaneLayout
}

type tabLayoutResult struct {
	gap         float32
	crowded     bool
	veryCrowded bool
	items       []tabLayoutItem
}

func firstMeaningfulTabWord(title string) string {
	words := strings.Fields(title)
	if len(words) >= 2 && tabStopWords[strings.ToLower(words[0])] {
		return strings.ToLower(words[1])
	}
	if len(words) == 0 {
		return ""
	}
	return strings.ToLower(words[0])
}

// smartTabLabel strips redundant leading action verbs and shared sibling prefixes when crowded.
func smartTabLabel(title string, allTitles []string, tight bool) string {
	clean := strings.TrimSpace(title)
	if !tight || utf8.RuneCountInString(clean) <= 8 {
		return clean
	}
	words := strings.Fields(clean)
	if len(words) >= 3 && tabStopWords[strings.ToLower(words[0])] {
		words = words[1:]
	}
	if len(words) >= 2 && len(allTitles) > 1 {
		lead := strings.ToLower(words[0])
		shared := 0
		for _, other := range allTitles {
			if firstMeaningfulTabWord(other) == lead {
				shared++
				if shared >= 2 {
					break
				}
			}
		}
		if shared >= 2 {
			words = words[1:]
		}
	}
	if len(words) == 0 {
		return clean
	}
	return strings.Join(words, " ")
}

func waterfillTabs(wants, mins, weights []float32, budget float32) []float32 {
	n := len(wants)
	w := append([]float32(nil), mins...)
	var used float32
	for _, v := range w {
		used += v
	}
	rem := budget - used
	if rem <= 0 {
		return w
	}
	caps := make([]float32, n)
	alive := make([]int, 0, n)
	for i := range n {
		if c := wants[i] - w[i]; c > 0.1 {
			caps[i] = c
			alive = append(alive, i)
		}
	}
	for rem > 0.5 && len(alive) > 0 {
		var tw float32
		for _, i := range alive {
			tw += weights[i]
		}
		next := alive[:0]
		var spent float32
		for _, i := range alive {
			add := min(caps[i], rem*(weights[i]/tw))
			w[i] += add
			caps[i] -= add
			spent += add
			if caps[i] > 0.1 {
				next = append(next, i)
			}
		}
		if spent <= 0.05 {
			break
		}
		rem -= spent
		alive = next
	}
	return w
}

// computeTabLayout packs pure-polarity tabs tightly: no prefix icons on chat tabs,
// tight padding/gaps, short titles at exact natural width, active/neighbor priority,
// and a readable word floor before horizontal scroll.
func computeTabLayout(tabs []tabLayoutInput, stripWidth float32) tabLayoutResult {
	n := len(tabs)
	if n == 0 {
		return tabLayoutResult{gap: 2}
	}
	width := stripWidth
	if width <= 0 {
		width = 960
	}
	narrow := width < 500
	perTab := width / float32(n)
	spacious := perTab >= map[bool]float32{true: 128, false: 160}[narrow]
	crowded := perTab < map[bool]float32{true: 82, false: 108}[narrow]
	veryCrowded := perTab < map[bool]float32{true: 60, false: 82}[narrow]
	gap := float32(3)
	switch {
	case veryCrowded:
		gap = 1
	case crowded:
		gap = 2
	case spacious:
		gap = map[bool]float32{true: 4, false: 5}[narrow]
	}
	avail := max(0, width-gap*float32(max(0, n-1)))
	activeIdx := -1
	allTitles := make([]string, n)
	for i, t := range tabs {
		allTitles[i] = t.title
		if t.active {
			activeIdx = i
		}
	}
	badgeMode := "text"
	if veryCrowded {
		badgeMode = "compact"
	}

	mins := make([]float32, n)
	wants := make([]float32, n)
	weights := make([]float32, n)
	items := make([]tabLayoutItem, n)
	type splitSpec struct {
		mins, maxs, weights []float32
		panes               []tabPaneLayout
		unsplitW            float32
	}
	splits := make([]*splitSpec, n)

	for i, t := range tabs {
		d := 99
		if activeIdx >= 0 {
			d = i - activeIdx
			if d < 0 {
				d = -d
			}
		}
		if len(t.panes) > 1 {
			pTitles := make([]string, len(t.panes))
			for pi, p := range t.panes {
				pTitles[pi] = p.title
			}
			sp := &splitSpec{
				mins:    make([]float32, len(t.panes)),
				maxs:    make([]float32, len(t.panes)),
				weights: make([]float32, len(t.panes)),
				panes:   make([]tabPaneLayout, len(t.panes)),
			}
			if t.active {
				sp.unsplitW = 24
			}
			var gMin, gMax float32 = 2 + sp.unsplitW, 2 + sp.unsplitW
			for pi, p := range t.panes {
				pl, pr, ig := float32(6), float32(5), float32(4)
				if crowded {
					pl, pr, ig = 4, 4, 3
				}
				lbl := smartTabLabel(p.title, pTitles, !p.active || narrow)
				icoW := float32(0)
				if p.isFile {
					icoW = 12 + ig
				}
				xW := float32(0)
				if p.active {
					xW = 18 + ig
				}
				dirtyW := float32(0)
				if p.dirty {
					dirtyW = 8 + ig
				}
				// +2 for 1px left/right border
				ch := pl + pr + 2 + icoW + xW + dirtyW + 2
				nat := ch + float32(utf8.RuneCountInString(lbl))*desktopTabCharW
				minP := min(nat, map[bool]float32{true: 108, false: map[bool]float32{true: 56, false: 68}[crowded]}[p.active])
				maxP := min(nat, map[bool]float32{true: 162, false: map[bool]float32{true: 92, false: 128}[crowded]}[p.active])
				minP = max(46, minP)
				maxP = max(minP, maxP)
				sp.mins[pi], sp.maxs[pi] = minP, maxP
				sp.weights[pi] = map[bool]float32{true: 1.8, false: 1.0}[p.active]
				sp.panes[pi] = tabPaneLayout{padL: pl, padR: pr, innerGap: ig, label: lbl}
				gMin += minP
				gMax += maxP
			}
			mins[i], wants[i] = gMin, max(gMin, gMax)
			weights[i] = map[bool]float32{true: 2.2, false: 1.0}[t.active]
			items[i] = tabLayoutItem{mode: "split", badgeMode: badgeMode}
			splits[i] = sp
			continue
		}

		isAct := t.active
		isAsk := t.asking
		isNear := d == 1 || isAsk
		ig := float32(4)
		if veryCrowded {
			ig = 3
		}
		icoW := float32(0)
		if t.isFile {
			icoW = 12 + ig
		}
		dirtyW := float32(0)
		if t.dirty {
			dirtyW = 8 + ig
		}
		unrW := float32(0)
		if !isAct && !isAsk && t.unread > 0 {
			unrW = map[bool]float32{true: 12, false: 20}[badgeMode == "compact"] + ig
		}

		if isAct {
			pl, pr := float32(8), float32(5)
			if spacious {
				pl, pr = 10, 6
			} else if crowded {
				pl, pr = 6, 4
			}
			lbl := t.title
			if narrow {
				lbl = smartTabLabel(t.title, allTitles, true)
			}
			// 1px border each side (2) + closeX (18) + gap (4) + 2px slack
			ch := pl + pr + 2 + icoW + 18 + ig + dirtyW + 2
			nat := ch + float32(utf8.RuneCountInString(lbl))*desktopTabCharW
			heroFloor := min(float32(174), max(float32(114), width*0.24))
			if narrow {
				heroFloor = min(float32(142), max(float32(92), width*0.52))
			}
			fl := max(float32(46), min(nat, heroFloor))
			cp := max(fl, min(nat, map[bool]float32{true: 180, false: 242}[narrow]))
			mins[i], wants[i], weights[i] = fl, cp, 2.4
			items[i] = tabLayoutItem{padL: pl, padR: pr, innerGap: ig, label: lbl, mode: "full", badgeMode: badgeMode}
		} else {
			pl, pr := float32(7), float32(7)
			if spacious {
				pl, pr = 9, 9
			} else if veryCrowded {
				pl, pr = 4, 4
			} else if crowded {
				pl, pr = 5, 5
			}
			lbl := smartTabLabel(t.title, allTitles, crowded)
			ch := pl + pr + 2 + icoW + unrW + dirtyW + 2
			nat := ch + float32(utf8.RuneCountInString(lbl))*desktopTabCharW
			baseFloor := float32(74)
			if narrow {
				baseFloor = map[bool]float32{true: 70, false: 58}[isNear]
			} else if isNear {
				baseFloor = 96
			}
			baseCap := float32(166)
			if narrow {
				baseCap = map[bool]float32{true: 108, false: 92}[isNear]
			} else if isNear {
				baseCap = 148
			}
			fl := max(float32(26), min(nat, baseFloor+unrW))
			cp := max(fl, min(nat, baseCap+unrW))
			mins[i], wants[i], weights[i] = fl, cp, map[bool]float32{true: 1.4, false: 1.0}[isNear]
			items[i] = tabLayoutItem{padL: pl, padR: pr, innerGap: ig, label: lbl, mode: "smart", badgeMode: badgeMode}
		}
	}

	widths := waterfillTabs(wants, mins, weights, avail)
	for i := range n {
		w := float32(math.Floor(float64(widths[i])))
		items[i].w = w
		if sp := splits[i]; sp != nil {
			innerAvail := max(0, w-2-sp.unsplitW)
			pWidths := waterfillTabs(sp.maxs, sp.mins, sp.weights, innerAvail)
			for pi := range sp.panes {
				sp.panes[pi].w = float32(math.Floor(float64(pWidths[pi])))
			}
			items[i].panes = sp.panes
		}
	}

	return tabLayoutResult{gap: gap, crowded: crowded, veryCrowded: veryCrowded, items: items}
}
