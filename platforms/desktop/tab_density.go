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

// computeTabLayout packs tabs with a readable word floor, smart label trimming,
// adaptive padding/gaps, active-tab hero priority, and clean horizontal overflow once full.
func computeTabLayout(tabs []tabLayoutInput, stripWidth float32) tabLayoutResult {
	n := len(tabs)
	if n == 0 {
		return tabLayoutResult{gap: 3}
	}
	width := stripWidth
	if width <= 0 {
		width = 960
	}
	narrow := width < 500
	perTab := width / float32(n)
	crowded := perTab < map[bool]float32{true: 88, false: 118}[narrow]
	veryCrowded := perTab < map[bool]float32{true: 64, false: 90}[narrow]
	gap := float32(4)
	if veryCrowded {
		gap = 2
	} else if crowded {
		gap = 3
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
				pl, pr, ig := float32(7), float32(5), float32(4)
				if crowded {
					pl, pr, ig = 5, 4, 3
				}
				lbl := smartTabLabel(p.title, pTitles, !p.active || narrow)
				icoW := float32(7)
				if p.isFile {
					icoW = 12
				}
				xW := float32(0)
				if p.active {
					xW = 18
				}
				askW := float32(0)
				if p.asking {
					askW = map[bool]float32{true: 12, false: 28}[badgeMode == "compact"]
				}
				dirtyW := float32(0)
				if p.dirty {
					dirtyW = 8
				}
				ch := pl + pr + icoW + ig + xW + askW + dirtyW + 4
				nat := ch + float32(utf8.RuneCountInString(lbl))*desktopTabCharW
				minP := min(nat, map[bool]float32{true: 116, false: map[bool]float32{true: 62, false: 74}[crowded]}[p.active])
				maxP := min(nat, map[bool]float32{true: 168, false: map[bool]float32{true: 98, false: 132}[crowded]}[p.active])
				minP = max(52, minP)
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
		icoW := float32(7)
		if t.isFile {
			icoW = 12
		}
		dirtyW := float32(0)
		if t.dirty {
			dirtyW = 8
		}
		askW := float32(0)
		if isAsk {
			askW = map[bool]float32{true: 12, false: 28}[badgeMode == "compact"]
		}
		unrW := float32(0)
		if !isAct && !isAsk && t.unread > 0 {
			unrW = map[bool]float32{true: 12, false: 22}[badgeMode == "compact"]
		}

		if isAct {
			pl, pr, ig := float32(9), float32(5), float32(4)
			if crowded {
				pl, pr = 7, 4
			}
			lbl := t.title
			if narrow {
				lbl = smartTabLabel(t.title, allTitles, true)
			}
			ch := pl + pr + icoW + ig + 20 + askW + dirtyW + 4
			nat := ch + float32(utf8.RuneCountInString(lbl))*desktopTabCharW
			heroFloor := min(float32(180), max(float32(120), width*0.24))
			if narrow {
				heroFloor = min(float32(148), max(float32(96), width*0.52))
			}
			fl := max(float32(54), min(nat, heroFloor))
			cp := max(fl, min(nat, map[bool]float32{true: 184, false: 248}[narrow]))
			mins[i], wants[i], weights[i] = fl, cp, 2.4
			items[i] = tabLayoutItem{padL: pl, padR: pr, innerGap: ig, label: lbl, mode: "full", badgeMode: badgeMode}
		} else {
			pl, pr, ig := float32(8), float32(7), float32(4)
			if veryCrowded {
				pl, pr, ig = 5, 5, 3
			} else if crowded {
				pl, pr = 6, 6
			}
			lbl := smartTabLabel(t.title, allTitles, crowded)
			ch := pl + pr + icoW + ig + askW + unrW + dirtyW + 4
			nat := ch + float32(utf8.RuneCountInString(lbl))*desktopTabCharW
			// Every tab keeps a readable word floor (~8-11 chars on desktop, ~7-9 on narrow);
			// short titles (CLI, iOS, API) stay at natural width without wasting pixels.
			baseFloor := float32(82)
			if narrow {
				baseFloor = map[bool]float32{true: 78, false: 66}[isNear]
			} else if isNear {
				baseFloor = 104
			}
			baseCap := float32(176)
			if narrow {
				baseCap = map[bool]float32{true: 112, false: 96}[isNear]
			} else if isNear {
				baseCap = 156
			}
			fl := max(float32(34), min(nat, baseFloor+askW+unrW))
			cp := max(fl, min(nat, baseCap+askW+unrW))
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
