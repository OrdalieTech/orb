package tui

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"maps"
	"math"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"weak"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// Picture shows pixels in terminal cells through Kitty's Unicode placeholders: the terminal holds the
// pixels under an id, and text cells colored with that id say which part of them they show. So a
// picture scrolls, clips and sits under overlays as text does.
type Picture struct {
	id    uint32
	size  ImageCellSize
	lines []string

	mu      sync.Mutex
	load    func(size image.Point) image.Image // slow to run; nil for a picture drawn with Draw
	loading bool
	version int    // of data; 0 before there is any
	data    string // the transmission that shows it
}

const placeholder = "\U0010EEEE"

// placeholderMarks are the combining marks that number a placeholder's row and column, as ranges
// (kitty's rowcolumn-diacritics.txt).
var placeholderMarks = func() []string {
	var marks []string
	for _, span := range [][2]rune{{0x0305, 0x0305}, {0x030d, 0x030e}, {0x0310, 0x0310}, {0x0312, 0x0312}, {0x033d, 0x033f}, {0x0346, 0x0346}, {0x034a, 0x034c}, {0x0350, 0x0352}, {0x0357, 0x0357}, {0x035b, 0x035b}, {0x0363, 0x036f}, {0x0483, 0x0487}, {0x0592, 0x0595}, {0x0597, 0x0599}, {0x059c, 0x05a1}, {0x05a8, 0x05a9}, {0x05ab, 0x05ac}, {0x05af, 0x05af}, {0x05c4, 0x05c4}, {0x0610, 0x0617}, {0x0657, 0x065b}, {0x065d, 0x065e}, {0x06d6, 0x06dc}, {0x06df, 0x06e2}, {0x06e4, 0x06e4}, {0x06e7, 0x06e8}, {0x06eb, 0x06ec}, {0x0730, 0x0730}, {0x0732, 0x0733}, {0x0735, 0x0736}, {0x073a, 0x073a}, {0x073d, 0x073d}, {0x073f, 0x0741}, {0x0743, 0x0743}, {0x0745, 0x0745}, {0x0747, 0x0747}, {0x0749, 0x074a}, {0x07eb, 0x07f1}, {0x07f3, 0x07f3}, {0x0816, 0x0819}, {0x081b, 0x0823}, {0x0825, 0x0827}, {0x0829, 0x082d}, {0x0951, 0x0951}, {0x0953, 0x0954}, {0x0f82, 0x0f83}, {0x0f86, 0x0f87}, {0x135d, 0x135f}, {0x17dd, 0x17dd}, {0x193a, 0x193a}, {0x1a17, 0x1a17}, {0x1a75, 0x1a7c}, {0x1b6b, 0x1b6b}, {0x1b6d, 0x1b73}, {0x1cd0, 0x1cd2}, {0x1cda, 0x1cdb}, {0x1ce0, 0x1ce0}, {0x1dc0, 0x1dc1}, {0x1dc3, 0x1dc9}, {0x1dcb, 0x1dcc}, {0x1dd1, 0x1de6}, {0x1dfe, 0x1dfe}, {0x20d0, 0x20d1}, {0x20d4, 0x20d7}, {0x20db, 0x20dc}, {0x20e1, 0x20e1}, {0x20e7, 0x20e7}, {0x20e9, 0x20e9}, {0x20f0, 0x20f0}, {0x2cef, 0x2cf1}, {0x2de0, 0x2dff}, {0xa66f, 0xa66f}, {0xa67c, 0xa67d}, {0xa6f0, 0xa6f1}, {0xa8e0, 0xa8f1}, {0xaab0, 0xaab0}, {0xaab2, 0xaab3}, {0xaab7, 0xaab8}, {0xaabe, 0xaabf}, {0xaac1, 0xaac1}, {0xfe20, 0xfe26}, {0x10a0f, 0x10a0f}, {0x10a38, 0x10a38}, {0x1d185, 0x1d189}, {0x1d1aa, 0x1d1ad}, {0x1d242, 0x1d244}} {
		for mark := span[0]; mark <= span[1]; mark++ {
			marks = append(marks, string(mark))
		}
	}
	return marks
}()

// pictures finds a picture by the id its cells carry, for as long as a component holds it.
var pictures sync.Map // uint32 → weak.Pointer[Picture]

// NewPicture is size cells whose pixels come from Draw, or from load, run off the render path once
// the picture is on screen.
func NewPicture(size ImageCellSize, load func(size image.Point) image.Image) *Picture {
	size.Columns, size.Rows = min(max(size.Columns, 1), len(placeholderMarks)), min(max(size.Rows, 1), len(placeholderMarks))
	picture := &Picture{size: size, load: load}
	for {
		// A truecolor foreground holds 24 bits of id.
		picture.id = AllocateImageID()&0xffffff | 1<<16
		if _, taken := pictures.LoadOrStore(picture.id, weak.Make(picture)); !taken {
			break
		}
	}
	runtime.AddCleanup(picture, func(id uint32) { pictures.Delete(id) }, picture.id)
	paint := fmt.Sprintf("\x1b[38;2;%d;%d;%dm", picture.id>>16, picture.id>>8&0xff, picture.id&0xff)
	for row := range size.Rows {
		var line strings.Builder
		line.WriteString(paint)
		for column := range size.Columns {
			line.WriteString(placeholder + placeholderMarks[row] + placeholderMarks[column])
		}
		line.WriteString("\x1b[39m")
		picture.lines = append(picture.lines, line.String())
	}
	return picture
}

// Lines are the picture's cells.
func (picture *Picture) Lines() []string { return slices.Clone(picture.lines) }

// Pixels is how many the picture's cells cover.
func (picture *Picture) Pixels() image.Point {
	cell := GetCellDimensions()
	return image.Pt(picture.size.Columns*max(1, cell.WidthPx), picture.size.Rows*max(1, cell.HeightPx))
}

// Draw replaces the pixels; the next frame shows them.
func (picture *Picture) Draw(pixels image.Image) {
	var data bytes.Buffer
	if pixels == nil || (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&data, pixels) != nil {
		return
	}
	encoded := base64.StdEncoding.EncodeToString(data.Bytes())
	picture.mu.Lock()
	picture.version++
	picture.data = encodeKitty(encoded, "a=T", "U=1", "f=100", "q=2", "c="+strconv.Itoa(picture.size.Columns), "r="+strconv.Itoa(picture.size.Rows), "i="+strconv.FormatUint(uint64(picture.id), 10))
	picture.mu.Unlock()
}

// transmission is what shows the latest pixels, "" while they load; ready runs once they have.
func (picture *Picture) transmission(ready func()) (string, int) {
	picture.mu.Lock()
	defer picture.mu.Unlock()
	if picture.data == "" && picture.load != nil && !picture.loading {
		picture.loading = true
		go guarded(func() {
			pixels := picture.load(picture.Pixels())
			picture.Draw(pixels)
			picture.mu.Lock()
			picture.loading = pixels == nil // one that cannot load is not tried again
			picture.mu.Unlock()
			ready()
		})()
	}
	return picture.data, picture.version
}

// forget drops loaded pixels the terminal no longer holds; they load again when next on screen.
func (picture *Picture) forget() {
	picture.mu.Lock()
	if picture.load != nil {
		picture.data = ""
	}
	picture.mu.Unlock()
}

// picturesOn are the ids of the pictures whose cells are on line.
func picturesOn(line string, visit func(id uint32)) {
	for {
		at := strings.Index(line, placeholder)
		if at < 0 {
			return
		}
		if start := strings.LastIndex(line[:at], "\x1b[38;2;"); start >= 0 {
			var r, g, b uint32
			if _, err := fmt.Sscanf(line[start:at], "\x1b[38;2;%d;%d;%dm", &r, &g, &b); err == nil {
				visit(r<<16 | g<<8 | b)
			}
		}
		next := strings.IndexByte(line[at:], '\x1b')
		if next < 0 {
			return
		}
		line = line[at+next:]
	}
}

// blankPictures leaves spaces where a line shows a picture, for text drawn without its colors.
func blankPictures(line string) string {
	if !strings.Contains(line, placeholder) {
		return line
	}
	var output strings.Builder
	forEachGrapheme(line, func(grapheme string) bool {
		if strings.HasPrefix(grapheme, placeholder) {
			grapheme = " "
		}
		output.WriteString(grapheme)
		return true
	})
	return output.String()
}

// maxHeldPictures bounds what the terminal keeps: past it, those off screen go.
const maxHeldPictures = 48

// sendPictures is what the terminal needs before it shows lines: the pixels of pictures it does not
// hold yet, or holds an older version of.
func (ui *TUI) sendPictures(lines []string) string {
	var output strings.Builder
	shown := map[uint32]bool{}
	for _, line := range lines {
		picturesOn(line, func(id uint32) {
			if shown[id] {
				return
			}
			shown[id] = true
			value, _ := pictures.Load(id)
			pointer, _ := value.(weak.Pointer[Picture])
			picture := pointer.Value()
			if picture == nil {
				return
			}
			if data, version := picture.transmission(ui.RequestRender); data != "" && ui.heldPictures[id] != version {
				output.WriteString(data)
				if ui.heldPictures == nil {
					ui.heldPictures = map[uint32]int{}
				}
				ui.heldPictures[id] = version
			}
		})
	}
	if len(ui.heldPictures) > maxHeldPictures {
		for id := range ui.heldPictures {
			if !shown[id] {
				output.WriteString(ui.dropPicture(id))
			}
		}
	}
	return output.String()
}

func (ui *TUI) dropPicture(id uint32) string {
	delete(ui.heldPictures, id)
	if value, ok := pictures.Load(id); ok {
		if picture := value.(weak.Pointer[Picture]).Value(); picture != nil {
			picture.forget()
		}
	}
	return DeleteKittyImage(id)
}

// dropPictures frees what the terminal holds, before it is handed back.
func (ui *TUI) dropPictures() string {
	var output strings.Builder
	for _, id := range slices.Sorted(maps.Keys(ui.heldPictures)) {
		output.WriteString(ui.dropPicture(id))
	}
	return output.String()
}

// photo loads an encoded image scaled into size, its corners rounded and its edge a hairline, so a dark
// screenshot reads as a picture on a dark page.
func photo(data string) func(image.Point) image.Image {
	return func(size image.Point) image.Image {
		source, _, err := image.Decode(base64.NewDecoder(base64.StdEncoding, strings.NewReader(data)))
		if err != nil {
			return nil
		}
		from := source.Bounds()
		scale := min(float64(size.X)/float64(from.Dx()), float64(size.Y)/float64(from.Dy()), 1)
		area := image.Rect(0, 0, max(1, int(math.Round(float64(from.Dx())*scale))), max(1, int(math.Round(float64(from.Dy())*scale))))
		canvas := image.NewRGBA(image.Rectangle{Max: size})
		draw.CatmullRom.Scale(canvas, area, source, from, draw.Src, nil)
		frame(canvas, area, float64(GetCellDimensions().WidthPx)*.7)
		return canvas
	}
}

// frame rounds area's corners and draws its hairline.
func frame(canvas *image.RGBA, area image.Rectangle, radius float64) {
	radius = min(radius, float64(area.Dx())/2, float64(area.Dy())/2)
	const hairline, strength = 1.5, .3
	reach := int(radius) + 2
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			if edgeRow := y-area.Min.Y < reach || area.Max.Y-y <= reach; !edgeRow && x-area.Min.X == reach && area.Dx() > 2*reach {
				x = area.Max.X - reach // nothing to change between the sides
			}
			// How far inside the rounded edge the pixel's center is.
			dx := max(float64(area.Min.X)+radius-float64(x)-.5, float64(x)+.5-float64(area.Max.X)+radius)
			dy := max(float64(area.Min.Y)+radius-float64(y)-.5, float64(y)+.5-float64(area.Max.Y)+radius)
			inside := radius - math.Hypot(max(dx, 0), max(dy, 0)) - min(max(dx, dy), 0)
			if inside >= hairline+.5 {
				continue
			}
			cover := min(max(inside+.5, 0), 1)
			line := min(max(hairline+.5-inside, 0), 1) * strength
			pixel := canvas.RGBAAt(x, y)
			blend := func(value uint8) uint8 { return uint8((float64(value)*(1-line) + 128*line) * cover) }
			canvas.SetRGBA(x, y, color.RGBA{blend(pixel.R), blend(pixel.G), blend(pixel.B), uint8((float64(pixel.A)*(1-line) + 255*line) * cover)})
		}
	}
}
