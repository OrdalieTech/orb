package view

import (
	"slices"
	"time"
)

// A trace samples a conversation's streamed output every samplePeriod, traceSamples of them
// making the last ten minutes. Periods are aligned on the clock, so every trace moves together.
const (
	samplePeriod = 10 * time.Second
	traceSamples = 60
)

// Trace is what a conversation streamed over the last ten minutes, in characters per second, one
// sample per period, oldest first; the newest ends at At. It begins where the view began following
// the conversation, so it holds fewer samples until it has followed it that long.
type Trace struct {
	At  int64 `json:"at"`  // Unix ms on this device's clock, a multiple of the period
	CPS []int `json:"cps"` // rounded up: a period with any output is at least 1
}

// output counts the characters a conversation streamed, by period, since the view first followed
// it: the last traceSamples complete periods and the current one.
type output struct {
	from, last int64 // the first and the latest period counted; from is 0 until it is followed
	chars      [traceSamples + 1]int
}

func period(now time.Time) int64 {
	return now.UnixMilli() / samplePeriod.Milliseconds()
}

// add counts n characters that arrived now; with none, it marks the conversation followed.
func (o *output) add(now time.Time, n int) {
	p := period(now)
	o.roll(p)
	if o.from == 0 {
		o.from = p
	}
	o.chars[p%int64(len(o.chars))] += n
}

// roll clears the periods that began since the latest one counted.
func (o *output) roll(p int64) {
	if o.from != 0 {
		for q := max(o.last+1, p-int64(len(o.chars))+1); q <= p; q++ {
			o.chars[q%int64(len(o.chars))] = 0
		}
	}
	o.last = max(o.last, p)
}

// trace is the periods completed before now since the conversation was followed, nil when none of
// them streamed anything.
func (o *output) trace(now time.Time) *Trace {
	if o.from == 0 {
		return nil
	}
	p := period(now)
	o.roll(p)
	tr := &Trace{At: p * samplePeriod.Milliseconds(), CPS: []int{}}
	for q := max(o.from, p-traceSamples); q < p; q++ {
		n := o.chars[q%int64(len(o.chars))]
		tr.CPS = append(tr.CPS, (n+int(samplePeriod/time.Second)-1)/int(samplePeriod/time.Second))
	}
	if !slices.ContainsFunc(tr.CPS, func(cps int) bool { return cps > 0 }) {
		return nil
	}
	return tr
}

// tick sends the state on each period's end while the app shows a trace, so its samples move on
// with nothing streaming; it stops once the last trace left, the state without it sent. Called
// with the lock held.
func (a *App) tick() {
	if a.ticking {
		return
	}
	a.ticking = true
	go func() {
		for {
			now := time.Now()
			select {
			case <-a.ctx.Done():
				return
			case <-time.After(now.Truncate(samplePeriod).Add(samplePeriod).Sub(now)):
			}
			a.mu.Lock()
			going := a.visible
			if going {
				a.flushWith(false) // which draws each tab's trace as of now
				going = slices.ContainsFunc(a.tabs, func(t *tab) bool { return t.Trace != nil })
			}
			a.ticking = going
			a.mu.Unlock()
			if !going {
				return
			}
		}
	}()
}
