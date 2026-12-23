package modes

import (
	"image"
	"image/color"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/OrdalieTech/orb/tui"

	theme "github.com/OrdalieTech/orb/agent/modes/theme"
)

// The run timeline of docs/DESIGN.md, one terminal row high: a node per step boundary spaced by how
// long the step took, the running step growing in amber and climbing once it outlasts the others.
// Terminals that show pictures in cells get it drawn in pixels, its nodes gliding to their places;
// the others get it in box-drawing characters.

// runningColor is what is under way, in every Orb app: amber.
const runningColor = "warning"

// timelineStep is a step's length, so far while it runs.
type timelineStep struct {
	length          time.Duration
	running, failed bool
}

// timelineCap is the most steps drawn; a longer run comes in as a dashed line.
const timelineCap = 10

type stepTimeline struct {
	picture *tui.Picture
	columns int
	nodes   []float64 // where each node stands now, in shares of the width, by step from first
	first   int
	rise    float64
	drawnAt time.Time
	settled bool
	drawn   []timelineStep
	palette *theme.Theme
}

// layTimeline spaces the last steps over [0,1]: each takes a floor and its share of the rest by length.
func layTimeline(steps []timelineStep, floor float64) []float64 {
	total := time.Duration(0)
	for _, step := range steps {
		total += step.length
	}
	floor = min(floor, 1/float64(max(len(steps), 1)))
	rest, at := 1-floor*float64(len(steps)), 0.0
	nodes := []float64{0}
	for _, step := range steps {
		share := 0.0
		if total > 0 {
			share = float64(step.length) / float64(total)
		}
		at += floor + rest*share
		nodes = append(nodes, at)
	}
	return nodes
}

// overrun is how far a running step has climbed, 0 to 1: nothing until it has taken twice the median
// of the finished ones, all of it at eight times.
func overrun(steps []timelineStep) float64 {
	var done []time.Duration
	live := time.Duration(0)
	for _, step := range steps {
		if step.running {
			live = max(live, step.length)
		} else {
			done = append(done, step.length)
		}
	}
	if live == 0 || len(done) == 0 {
		return 0
	}
	slices.Sort(done)
	ratio := float64(live) / float64(max(done[len(done)/2], time.Millisecond))
	return min(max((ratio-2)/6, 0), 1)
}

// render draws steps in columns cells; moving reports that a node is still gliding to its place.
func (timeline *stepTimeline) render(steps []timelineStep, columns int) (line string, moving bool) {
	cut := max(0, len(steps)-timelineCap)
	steps = steps[cut:]
	if len(steps) == 0 || columns < 4 {
		return "", false
	}
	if !tui.GetCapabilities().Placeholders {
		return textTimeline(steps, cut > 0, columns), false
	}
	if timeline.picture == nil || timeline.columns != columns {
		timeline.picture, timeline.columns = tui.NewPicture(tui.ImageCellSize{Columns: columns, Rows: 1}, nil), columns
		timeline.settled = false
	}
	palette := theme.Current().Palette()
	if timeline.settled && palette == timeline.palette && slices.Equal(steps, timeline.drawn) {
		return timeline.picture.Lines()[0], false
	}
	now := time.Now()
	target := layTimeline(steps, 1.6/float64(columns))
	climb := overrun(steps)
	// Nodes glide a share of what is left each frame: a new one leaves from the end of the line.
	glide := 1 - math.Exp(-now.Sub(timeline.drawnAt).Seconds()/.09)
	if timeline.drawnAt.IsZero() || cut != timeline.first {
		timeline.nodes, glide = nil, 1
	}
	if len(timeline.nodes) == 0 {
		timeline.nodes = slices.Clone(target)
	}
	for len(timeline.nodes) < len(target) {
		timeline.nodes = append(timeline.nodes, timeline.nodes[len(timeline.nodes)-1])
	}
	timeline.nodes = timeline.nodes[:len(target)]
	timeline.settled = true
	pixels := timeline.picture.Pixels()
	for index := range target {
		left := target[index] - timeline.nodes[index]
		timeline.nodes[index] += left * glide
		if math.Abs(left*(1-glide))*float64(pixels.X) > .25 {
			timeline.settled = false
		}
	}
	timeline.rise += (climb - timeline.rise) * glide
	timeline.settled = timeline.settled && math.Abs(climb-timeline.rise) < .01
	timeline.first, timeline.drawnAt, timeline.palette, timeline.drawn = cut, now, palette, slices.Clone(steps)
	timeline.picture.Draw(drawTimeline(steps, timeline.nodes, timeline.rise, cut > 0, pixels))
	return timeline.picture.Lines()[0], !timeline.settled
}

func drawTimeline(steps []timelineStep, nodes []float64, rise float64, more bool, size image.Point) image.Image {
	canvas := sketch{image.NewNRGBA(image.Rectangle{Max: size})}
	height := float64(size.Y)
	stroke, dot := max(height/20, 1), height/9
	line := height * .58
	left, right := dot+stroke, float64(size.X)-dot-stroke
	if more {
		run := height * .7
		for x := left; x < left+run-3*stroke; x += 4 * stroke {
			canvas.curve(x, x+1.6*stroke, func(float64) float64 { return line }, stroke, theme.Pixel("dim"))
		}
		left += run
	}
	at := func(index int) float64 { return left + nodes[index]*(right-left) }
	climb := rise * (line - dot - stroke)
	for index, step := range steps {
		from, to := at(index), at(index+1)
		ink, path := theme.Pixel("muted"), func(float64) float64 { return line }
		if step.running {
			// Flat out of the last node, then up: the curve of a step that outlasts the others.
			ink, path = theme.Pixel(runningColor), func(x float64) float64 {
				share := min(max((x-from)/max(to-from, 1), 0), 1)
				return line - climb*share*share*share
			}
		}
		canvas.curve(from, to, path, stroke, ink)
	}
	for index := range nodes {
		x, y := at(index), line
		switch last := index == len(nodes)-1; {
		case last && steps[len(steps)-1].running:
			canvas.disc(x, y-climb, dot*1.1, theme.Pixel(runningColor))
		case index > 0 && steps[index-1].failed:
			canvas.disc(x, y, dot, theme.Pixel("error"))
		case last:
			canvas.disc(x, y, dot*1.1, theme.Pixel("success"))
		default:
			canvas.ring(x, y, dot, stroke, theme.Pixel("text"))
		}
	}
	return canvas
}

func textTimeline(steps []timelineStep, more bool, columns int) string {
	nodes := layTimeline(steps, 1/float64(columns-1))
	cell := func(index int) int { return int(math.Round(nodes[index] * float64(columns-1))) }
	var line strings.Builder
	first := theme.FG("text", "○")
	if more {
		first = theme.FG("dim", "┄")
	}
	line.WriteString(first)
	for index, step := range steps {
		run := max(cell(index+1)-cell(index)-1, 0)
		last := index == len(steps)-1
		switch {
		case step.running:
			line.WriteString(theme.FG(runningColor, strings.Repeat("━", run)+"●"))
		case step.failed:
			line.WriteString(theme.FG("muted", strings.Repeat("─", run)) + theme.FG("error", "●"))
		case last:
			line.WriteString(theme.FG("muted", strings.Repeat("─", run)) + theme.FG("success", "●"))
		default:
			line.WriteString(theme.FG("muted", strings.Repeat("─", run)) + theme.FG("text", "○"))
		}
	}
	return tui.TruncateToWidth(line.String(), columns, "", false)
}

// sketch is a canvas of antialiased strokes.
type sketch struct{ *image.NRGBA }

// ink lays color over a pixel, cover of it.
func (canvas sketch) ink(x, y int, ink color.NRGBA, cover float64) {
	if cover <= 0 || !image.Pt(x, y).In(canvas.Rect) {
		return
	}
	under := canvas.NRGBAAt(x, y)
	over := min(cover, 1) * float64(ink.A) / 255
	base := float64(under.A) / 255 * (1 - over)
	alpha := over + base
	mix := func(a, b uint8) uint8 { return uint8((float64(a)*over+float64(b)*base)/alpha + .5) }
	canvas.SetNRGBA(x, y, color.NRGBA{mix(ink.R, under.R), mix(ink.G, under.G), mix(ink.B, under.B), uint8(alpha*255 + .5)})
}

// curve strokes y = path(x) between two x.
func (canvas sketch) curve(from, to float64, path func(x float64) float64, width float64, ink color.NRGBA) {
	for x := int(from); float64(x) < to; x++ {
		center := float64(x) + .5
		y, slope := path(center), path(center+.5)-path(center-.5)
		ends := min(center+.5, to) - max(center-.5, from)
		reach := (width/2 + 1) * math.Hypot(1, slope)
		for row := int(y - reach); row <= int(y+reach); row++ {
			distance := math.Abs(float64(row)+.5-y) / math.Hypot(1, slope)
			canvas.ink(x, row, ink, min(width/2+.5-distance, 1)*ends)
		}
	}
}

func (canvas sketch) disc(x, y, radius float64, ink color.NRGBA) {
	canvas.around(x, y, radius, func(column, row int, distance float64) {
		canvas.ink(column, row, ink, min(radius+.5-distance, 1))
	})
}

// ring is a hollow node: it clears what passes under it.
func (canvas sketch) ring(x, y, radius, width float64, ink color.NRGBA) {
	canvas.around(x, y, radius+width, func(column, row int, distance float64) {
		if image.Pt(column, row).In(canvas.Rect) {
			under := canvas.NRGBAAt(column, row)
			under.A = uint8(float64(under.A) * min(max(distance-radius+.5, 0), 1))
			canvas.SetNRGBA(column, row, under)
		}
		canvas.ink(column, row, ink, min(width/2+.5-math.Abs(distance-radius), 1))
	})
}

func (canvas sketch) around(x, y, radius float64, visit func(column, row int, distance float64)) {
	for row := int(y - radius - 1); row <= int(y+radius+1); row++ {
		for column := int(x - radius - 1); column <= int(x+radius+1); column++ {
			visit(column, row, math.Hypot(float64(column)+.5-x, float64(row)+.5-y))
		}
	}
}
