package tui

import (
	"fmt"
	"math"
)

type ImageTheme struct {
	FallbackColor StyleFunc
}

type ImageOptions struct {
	MaxWidthCells  *int
	MaxHeightCells *int
	Filename       string
	ImageID        *uint32
	// OnClick runs when the image is clicked.
	OnClick func()
}

type Image struct {
	base64Data string
	mimeType   string
	dimensions ImageDimensions
	theme      ImageTheme
	options    ImageOptions
	imageID    *uint32
	picture    *Picture
	cached     []string
	cacheWidth int
}

func NewImage(base64Data, mimeType string, theme ImageTheme, options *ImageOptions, dimensions *ImageDimensions) *Image {
	resolvedOptions := ImageOptions{}
	if options != nil {
		resolvedOptions = *options
	}
	resolvedDimensions := dimensions
	if resolvedDimensions == nil {
		resolvedDimensions = GetImageDimensions(base64Data, mimeType)
	}
	if resolvedDimensions == nil {
		resolvedDimensions = &ImageDimensions{WidthPx: 800, HeightPx: 600}
	}
	return &Image{
		base64Data: base64Data,
		mimeType:   mimeType,
		dimensions: *resolvedDimensions,
		theme:      theme,
		options:    resolvedOptions,
		imageID:    resolvedOptions.ImageID,
		cacheWidth: -1,
	}
}

func (image *Image) Invalidate() {
	image.cached = nil
	image.cacheWidth = -1
}

// HandleMouse opens the image on a click of its own cells.
func (image *Image) HandleMouse(event MouseEvent) bool {
	if image.options.OnClick == nil || event.Row < 0 || len(image.cached) == 0 || event.Column >= VisibleWidth(image.cached[0]) {
		return false
	}
	switch event.Type {
	case MousePress:
		return event.Button == 0
	case MouseRelease:
		image.options.OnClick()
		return true
	}
	return false
}

func (image *Image) Render(width int) []string {
	if image.cached != nil && image.cacheWidth == width {
		return append([]string(nil), image.cached...)
	}
	configuredWidth := 60
	if image.options.MaxWidthCells != nil {
		configuredWidth = *image.options.MaxWidthCells
	}
	maxWidth := max(1, min(width-2, configuredWidth))
	cell := GetCellDimensions()
	defaultMaxHeight := max(1, int(math.Ceil(float64(maxWidth*max(1, cell.WidthPx))/float64(max(1, cell.HeightPx)))))
	maxHeight := image.options.MaxHeightCells
	if maxHeight == nil {
		maxHeight = &defaultMaxHeight
	}
	capabilities := GetCapabilities()
	var lines []string
	if capabilities.Images != "" && capabilities.Placeholders {
		// An icon stays an icon: nothing is drawn larger than its own pixels.
		natural := (image.dimensions.WidthPx + cell.WidthPx - 1) / max(1, cell.WidthPx)
		size := CalculateImageCellSize(image.dimensions, max(1, min(maxWidth, natural)), maxHeight, cell)
		if image.picture == nil || image.picture.size != size {
			image.picture = NewPicture(size, photo(image.base64Data))
		}
		lines = image.picture.Lines()
	} else if capabilities.Images != "" {
		if capabilities.Images == ImageProtocolKitty && image.imageID == nil {
			allocated := AllocateImageID()
			image.imageID = &allocated
		}
		moveCursor := false
		result := RenderImage(image.base64Data, image.dimensions, ImageRenderOptions{
			MaxWidthCells: &maxWidth, MaxHeightCells: maxHeight, ImageID: image.imageID, MoveCursor: &moveCursor,
		})
		if result != nil {
			if result.ImageID != nil {
				image.imageID = result.ImageID
			}
			if capabilities.Images == ImageProtocolKitty {
				lines = []string{result.Sequence}
				for range result.Rows - 1 {
					lines = append(lines, "")
				}
			} else {
				lines = make([]string, max(0, result.Rows-1))
				moveUp := ""
				if result.Rows > 1 {
					moveUp = fmt.Sprintf("\x1b[%dA", result.Rows-1)
				}
				lines = append(lines, moveUp+result.Sequence)
			}
		}
	}
	if lines == nil {
		fallback := ImageFallback(image.mimeType, &image.dimensions, image.options.Filename)
		if image.theme.FallbackColor != nil {
			fallback = image.theme.FallbackColor(fallback)
		}
		lines = []string{TruncateToWidth(fallback, width, "...", false)}
	}
	image.cached, image.cacheWidth = append([]string(nil), lines...), width
	return lines
}
