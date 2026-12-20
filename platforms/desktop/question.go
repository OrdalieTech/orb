package main

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// questionLook is a takeover's title card: its kanji and its plain word.
func questionLook(owner string) (kanjiText, word string) {
	switch owner {
	case "permissions":
		return "承認", "Approval"
	case "mitosis":
		return "接続", "Pairing"
	}
	return "質問", "Question"
}

// interrupt is the question takeover (質問): the one full-vermilion page. White kanji with its
// word, the device and the conversation, the question in Orb Sans 26, its detail in Term Curly,
// the choices as rows with square number keys (the suggested one white with red text), and the
// keys at the bottom right. It wipes in from the top over 260 ms on the drawer curve, its content
// fading in over the last 120 ms; a choice flashes inverted, then the page wipes away downward
// over 200 ms. esc puts the question off for later (a pairing request is declined); the dock
// keeps it until it is answered.
func (a *app) interrupt(ask Ask, source string, answer func(*string, []string)) {
	a.interruptFor(ask, source, "", answer, nil)
}

func (a *app) interruptFor(ask Ask, source, title string, answer func(*string, []string), later func()) {
	c := ui.Current()
	paper, ink := rupture, texte
	k, word := questionLook(ask.Owner)
	// Keep input on the mounted question, not its ID: a series shares one ID.
	armed := c.Now().Add(800 * time.Millisecond)
	draft := ui.NewSignal("")
	replying := ui.NewSignal(ask.Free && (len(ask.Choices) == 0 || ask.Multi))
	flash := ui.NewSignal(-1)
	var checked []*ui.Signal[bool]
	if ask.Multi {
		for range ask.Choices {
			checked = append(checked, ui.NewSignal(false))
		}
	}
	open := watchDialog(nil, func() {
		if later != nil {
			later()
		} else {
			answer(nil, nil)
		}
		a.bump()
	})
	still := c.Preferences().ReduceMotion || often("question")
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.Transparent))
		panel.Style(s.Direction(s.Vertical), s.Width(s.Fill), s.Height(s.Fill), s.Background(paper))
		if !still {
			panel.Style(
				s.Enter(s.ClipInset(s.Inset{Bottom: 100, Percent: true})),
				s.Exit(s.ClipInset(s.Inset{Top: 100, Percent: true})),
				ui.Animate(&ui.Transition{Animation: wipeIn, ClipInset: true, ExitDuration: wipeOut.Duration, ExitEase: wipeOut.Ease}),
			)
		}
		bar := c.TitleBar().Get().Height
		var field *ui.TextInputElement
		// The detail gives way first, so the choices stay in reach in a small window.
		height := c.Size().Get().Height
		ksize, top := float32(76), max(64, bar+24)
		if height < 640 {
			ksize, top = 44, max(24, bar+12)
		}
		content := ui.Column().Key("request:"+ask.ID).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Overflow(s.Clip))
		if !still {
			content.Style(s.Enter(s.Opacity(0)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Delay: 140 * time.Millisecond, Ease: easeOut}, Opacity: true}))
		}
		content.Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(620+48), s.MinHeight(0), s.Shrink(1), s.Margin(0, s.AutoMargin), s.Padding(top, 24, 24, 24), s.Gap(22)).Children(func() {
				ui.Row().Style(s.Align(s.End), s.Gap(16), s.NoShrink(true)).Children(func() {
					kanji(k, ksize, ink)
					ui.Text(word).Style(s.FontSize(17), s.TextColor(ink.Alpha(0.9)), s.SingleLine(true), s.Margin(0, 0, 7, 0))
				})
				if src := strings.Join(nonEmpty(source, title), " · "); src != "" {
					ui.Row().Style(s.Gap(9), s.Align(s.Center), s.Margin(-6, 0, 0, 0)).Children(func() {
						diamond(ink, 8)
						ui.Text(src).Style(s.FontSize(14), s.TextColor(ink.Alpha(0.88)), s.SingleLine(true), s.Ellipsis("…"))
					})
				}
				first, rest, _ := strings.Cut(ask.Title, "\n")
				ui.Text(cmp.Or(first, word)).Style(s.Width(s.Fill), s.FontSize(26), s.FontWeight(s.Weight(strong)), s.LineHeight(1.3), s.TextColor(ink)).Selectable()
				if detail := strings.TrimSpace(strings.Join(nonEmpty(strings.TrimSpace(rest), strings.TrimSpace(ask.Message)), "\n")); detail != "" {
					ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(260), s.MinHeight(0), s.Shrink(1), s.Radius(rowR), s.Background(paper.Mix(s.Hex("#000000"), 0.18))).Children(func() {
						ui.Text(detail).Style(s.Font(machine), s.Width(s.Fill), s.Padding(12, 14), s.FontSize(13.5), s.LineHeight(1.6), s.TextColor(ink)).Selectable()
					})
				}
				if len(ask.Choices) > 0 {
					ui.Column().Style(s.Width(s.Fill), s.Gap(4), s.NoShrink(true)).Children(func() {
						for i, choice := range ask.Choices {
							// Orb's own prompts lead with their key ("y approve once"); others get one.
							key, text := "", choice
							if len(choice) > 2 && choice[1] == ' ' && choice[0] >= 'a' && choice[0] <= 'z' {
								key, text = choice[:1], choice[2:]
							} else {
								key = map[string]string{"allow": "y", "deny": "n"}[choice]
								if key == "" && i < 9 {
									key = fmt.Sprint(i + 1)
								}
							}
							suggested := i == 0 && !ask.Multi && ask.Owner != "mitosis"
							pick := func() {
								if ask.Multi {
									checked[i].Set(!checked[i].Peek())
									return
								}
								flash.Set(i)
								answer(&choice, nil)
							}
							row := ui.Row().Key(i).Style(
								s.Width(s.Fill), s.Height(52), s.Padding(0, 14), s.Gap(14), s.Radius(bubbleR), s.Align(s.Center), s.Cursor(s.CursorPointer),
								s.Dynamic(func() s.Attr {
									if suggested != (flash.Get() == i) {
										return s.Of(s.Background(ink), s.Hover(s.Background(ink)))
									}
									return s.Of(s.Background(paper.Mix(ink, 0.13)), s.Hover(s.Background(paper.Mix(ink, 0.2))))
								}),
								s.Pressed(s.Scale(0.97)),
								ui.Animate(&ui.Transition{Animation: flashing, Colors: true, Pose: true}),
							).Children(func() {
								fg := func() s.Color {
									if suggested != (flash.Get() == i) {
										return paper
									}
									return ink
								}
								if ask.Owner != "mitosis" && key != "" || ask.Multi {
									ui.Row().Style(s.Height(20), s.MinWidth(20), s.Padding(0, 5), s.Radius(soft), s.Justify(s.Center), s.Align(s.Center),
										s.Background(func() s.Color {
											if suggested != (flash.Get() == i) {
												return paper
											}
											return s.RGBA(0, 0, 0, 0.2)
										})).Children(func() {
										ui.Text(func() string {
											if ask.Multi && checked[i].Get() {
												return "✓"
											}
											return key
										}).Style(s.Font(machine), s.FontSize(12), s.FontWeight(s.Weight(strong)), s.TextColor(ink), s.SingleLine(true))
									})
								}
								w := s.Weight(400)
								if suggested {
									w = s.Weight(strong)
								}
								ui.Text(text).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(16), s.FontWeight(w), s.TextColor(fg), s.SingleLine(true), s.Ellipsis("…"))
							})
							onPress(row, pick)
							if ask.Owner != "mitosis" {
								bindHotkey(panel, key, func() {
									if !c.Now().Before(armed) && (field == nil || !field.Focused()) {
										pick()
									}
								})
							}
						}
					})
				}
				if ask.Free {
					ui.Show(replying.Get, func() {
						ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
							submit := func() {
								val := strings.TrimSpace(draft.Peek())
								var ticked []string
								for i, check := range checked {
									if check.Peek() {
										ticked = append(ticked, ask.Choices[i])
									}
								}
								if val != "" || len(ticked) > 0 {
									answer(&val, ticked)
								}
							}
							hint := "Type a reply"
							if ask.Multi {
								hint = "Optional note"
							}
							field = ui.TextInputBase(draft).Placeholder(hint).OnSubmit(submit)
							field.Style(s.Grow(1), s.MinWidth(0), s.Height(44), s.Padding(0, 14), s.Radius(bubbleR), s.FontSize(16), s.Background(paper.Mix(s.Hex("#000000"), 0.18)), s.TextColor(ink), s.PlaceholderColor(ink.Alpha(0.75)), s.CaretColor(ink))
							if len(ask.Choices) == 0 || !ask.Multi {
								field.AutoFocus()
							}
							send := ui.Row().Style(s.Height(44), s.Padding(0, 18), s.Radius(bubbleR), s.Background(ink), s.Align(s.Center)).Children(func() {
								ui.Text("Send").Style(s.FontSize(15), s.FontWeight(s.Weight(strong)), s.TextColor(paper))
							})
							onPress(send, submit)
						})
					})
					panel.OverlayShortcut(0, ui.KeyTab, func() {
						replying.Set(true)
						if field != nil {
							field.Focus(ui.FocusOptions{})
						}
					})
				}
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(18), s.Padding(0, 28, 22, 28), s.NoShrink(true)).Children(func() {
			keyOn := func(k string) ui.Element { return keyCap(k, s.RGBA(0, 0, 0, 0.2), ink) }
			hintText := func(t string) {
				ui.Text(t).Style(s.FontSize(secondary), s.TextColor(ink.Alpha(0.85)), s.SingleLine(true))
			}
			if n := len(ask.Choices); n > 0 && ask.Owner != "mitosis" {
				ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
					if n == 1 {
						keyOn("1")
					} else {
						keyOn("1")
						hintText("–")
						keyOn(fmt.Sprint(min(n, 9)))
					}
					hintText("answer")
				})
			}
			if ask.Free && len(ask.Choices) > 0 && !ask.Multi {
				ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
					keyOn("tab")
					hintText("type a reply")
				})
			}
			esc := ui.Row().Style(s.Gap(7), s.Align(s.Center), s.Cursor(s.CursorPointer)).Children(func() {
				keyOn("esc")
				hintText(map[bool]string{true: "dismiss", false: "later"}[later == nil])
			})
			onPress(esc, func() { open.Set(false) })
		})
	})
}

// bindHotkey binds the key of a choice while the panel shows: a letter or a digit.
func bindHotkey(panel ui.Element, key string, fn func()) {
	if len(key) != 1 {
		return
	}
	switch k := key[0]; {
	case k >= 'a' && k <= 'z':
		panel.OverlayShortcut(0, ui.KeyA+ui.Key(k-'a'), fn)
	case k >= '1' && k <= '9':
		panel.OverlayShortcut(0, ui.Key1+ui.Key(k-'1'), fn)
	}
}
