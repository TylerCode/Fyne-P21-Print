package imaging

import (
	"image"
	"image/color"
	"image/draw"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"

	"nelko-print/internal/fonts"
)

type Orientation int

const (
	Horizontal Orientation = iota
	Vertical
)

// TextOptions configures text rendering
type TextOptions struct {
	FontName      string  // fonts.Regular, fonts.Bold or fonts.Mono ("" = Regular)
	FontSize      float64 // points; <= 0 picks the largest size that fits
	Orientation   Orientation
	Invert        bool // White text on black background
	WordBreakOnly bool // Only break lines on spaces, not mid-word
	// PaddingX is extra space in pixels kept clear at both ends of each
	// line, i.e. at the label's sides in reading direction. Text is fitted
	// and aligned in the remaining width.
	PaddingX int
	Align    TextAlign // how lines sit in that width; centered by default
}

// TextAlign is the horizontal alignment of text lines, in reading direction.
type TextAlign int

const (
	AlignCenter TextAlign = iota
	AlignLeft
	AlignRight
)

// TextAlignNamed maps "Left", "Center" or "Right" (as stored in labels and
// shown in the UI) to a TextAlign. Anything else is centered.
func TextAlignNamed(name string) TextAlign {
	switch name {
	case "Left":
		return AlignLeft
	case "Right":
		return AlignRight
	}
	return AlignCenter
}

// DotsPerMM converts millimetres to printer dots (203 dpi).
const DotsPerMM = textDPI / 25.4

const (
	textDPI     = 203 // printer resolution
	textMarginX = 5   // px kept clear at each end of a line
	textMarginY = 4   // px kept clear above and below the text block
	minFontSize = 4.0
)

// RenderTextWithOptions creates an image from text with full options. The
// text block is centered on its ink (not its line boxes), so auto-fitted text
// sits visually centered and uses the whole label.
func RenderTextWithOptions(text string, width, height int, opts TextOptions) (image.Image, error) {
	if _, err := fonts.Get(opts.FontName); err != nil {
		return nil, err
	}

	// For vertical, we swap dimensions for initial render, then rotate
	renderW, renderH := width, height
	if opts.Orientation == Vertical {
		renderW, renderH = height, width
	}

	// Lay the text out in the width left after side padding.
	pad := opts.PaddingX
	if maxPad := (renderW - 1) / 2; pad > maxPad {
		pad = maxPad
	}
	if pad < 0 {
		pad = 0
	}
	textW := renderW - 2*pad

	size := opts.FontSize
	if size <= 0 {
		size = FitFontSize(opts.FontName, text, textW, renderH, opts.WordBreakOnly)
	}
	block := layoutText(opts.FontName, text, textW, size, opts.WordBreakOnly)
	defer block.face.Close()

	// Set colors based on invert option
	bgColor := color.White
	fgColor := color.Black
	if opts.Invert {
		bgColor = color.Black
		fgColor = color.White
	}

	// Create background
	img := image.NewRGBA(image.Rect(0, 0, renderW, renderH))
	draw.Draw(img, img.Bounds(), &image.Uniform{bgColor}, image.Point{}, draw.Src)

	// The face mixes the text font with emoji (fonts.Face).
	d := font.Drawer{Dst: img, Src: &image.Uniform{fgColor}, Face: block.face}
	y := (renderH-block.inkH)/2 - block.inkTop
	for _, line := range block.lines {
		// Lines were wrapped to textW less a margin at each end, so that
		// margin stays clear whichever way they are aligned.
		w := measureString(block.face, line)
		x := pad + (textW-w)/2
		switch opts.Align {
		case AlignLeft:
			x = pad + textMarginX
		case AlignRight:
			x = pad + textW - textMarginX - w
		}
		d.Dot = fixed.P(x, y)
		d.DrawString(line)
		y += block.lineH
	}

	// Rotate if vertical
	if opts.Orientation == Vertical {
		return rotate90CW(img), nil
	}

	return img, nil
}

// textBlock is wrapped text at one font size, measured in pixels.
type textBlock struct {
	face   font.Face
	lines  []string
	lineH  int
	inkTop int // top of the ink relative to the first baseline (<= 0)
	inkH   int // ink height of the whole block
	maxW   int // widest line advance
}

// layoutText wraps and measures text in the named font (with emoji
// fallback) at size points. The caller closes b.face.
func layoutText(fontName, text string, renderW int, size float64, wordOnly bool) textBlock {
	face, err := fonts.Face(fontName, size, textDPI)
	if err != nil { // only if the bundled font is broken
		face = basicfont.Face7x13
	}
	b := textBlock{face: face, lineH: face.Metrics().Height.Ceil()}
	if wordOnly {
		b.lines = wrapTextWordOnly(text, face, renderW-2*textMarginX)
	} else {
		b.lines = wrapText(text, face, renderW-2*textMarginX)
	}

	top, bottom, inked := 0, 0, false
	for i, line := range b.lines {
		if w := measureString(face, line); w > b.maxW {
			b.maxW = w
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		bounds, _ := font.BoundString(face, line)
		lt, lb := i*b.lineH+bounds.Min.Y.Floor(), i*b.lineH+bounds.Max.Y.Ceil()
		if !inked || lt < top {
			top = lt
		}
		if !inked || lb > bottom {
			bottom = lb
		}
		inked = true
	}
	b.inkTop, b.inkH = top, bottom-top
	return b
}

// fits reports whether the block fits inside renderW x renderH with margins.
// In word-only mode a word that had to be split does not count as fitting,
// so auto-sizing shrinks the text instead of breaking words.
func (b textBlock) fits(text string, renderW, renderH int, wordOnly bool) bool {
	maxW := renderW - 2*textMarginX
	if b.maxW > maxW || b.inkH > renderH-2*textMarginY {
		return false
	}
	if wordOnly {
		for _, word := range strings.Fields(text) {
			if measureString(b.face, word) > maxW {
				return false
			}
		}
	}
	return true
}

// FitFontSize returns the largest font size (points, 0.25 pt steps) at which
// text fits the renderW x renderH area, or minFontSize if nothing fits.
func FitFontSize(fontName, text string, renderW, renderH int, wordOnly bool) float64 {
	fitsAt := func(size float64) bool {
		b := layoutText(fontName, text, renderW, size, wordOnly)
		defer b.face.Close()
		return b.fits(text, renderW, renderH, wordOnly)
	}
	// Ink of a single line is at most ~1.2 em tall, so this bounds the search.
	lo, hi := minFontSize, float64(renderH)*72/textDPI*1.25
	if !fitsAt(lo) {
		return lo
	}
	for hi-lo > 0.25 {
		mid := (lo + hi) / 2
		if fitsAt(mid) {
			lo = mid
		} else {
			hi = mid
		}
	}
	return lo
}

// wrapText splits text into lines that fit within maxWidth (breaks anywhere)
func wrapText(text string, face font.Face, maxWidth int) []string {
	var lines []string
	var currentLine string

	for _, char := range text {
		if char == '\n' {
			lines = append(lines, currentLine)
			currentLine = ""
			continue
		}
		testLine := currentLine + string(char)
		if measureString(face, testLine) > maxWidth && currentLine != "" {
			lines = append(lines, currentLine)
			currentLine = string(char)
		} else {
			currentLine = testLine
		}
	}

	if currentLine != "" {
		lines = append(lines, currentLine)
	}

	return lines
}

// wrapTextWordOnly splits text into lines, only breaking at word boundaries
func wrapTextWordOnly(text string, face font.Face, maxWidth int) []string {
	var lines []string

	// First split by explicit newlines
	paragraphs := strings.Split(text, "\n")

	for _, para := range paragraphs {
		words := strings.Fields(para)
		if len(words) == 0 {
			lines = append(lines, "")
			continue
		}

		currentLine := words[0]
		if measureString(face, currentLine) > maxWidth {
			currentLine = breakLongWord(currentLine, face, maxWidth, &lines)
		}
		for i := 1; i < len(words); i++ {
			word := words[i]
			testLine := currentLine + " " + word

			if measureString(face, testLine) > maxWidth {
				// Current line is full, start new line
				lines = append(lines, currentLine)

				// Check if single word is too long
				if measureString(face, word) > maxWidth {
					// Word itself is too long, we need to break it
					currentLine = breakLongWord(word, face, maxWidth, &lines)
				} else {
					currentLine = word
				}
			} else {
				currentLine = testLine
			}
		}

		if currentLine != "" {
			lines = append(lines, currentLine)
		}
	}

	return lines
}

// breakLongWord breaks a single word that's too long to fit
func breakLongWord(word string, face font.Face, maxWidth int, lines *[]string) string {
	var currentPart string
	for _, char := range word {
		testPart := currentPart + string(char)
		if measureString(face, testPart) > maxWidth && currentPart != "" {
			*lines = append(*lines, currentPart)
			currentPart = string(char)
		} else {
			currentPart = testPart
		}
	}
	return currentPart
}

// measureString returns the width of a string in pixels
func measureString(face font.Face, s string) int {
	var width fixed.Int26_6
	for _, r := range s {
		adv, ok := face.GlyphAdvance(r)
		if ok {
			width += adv
		}
	}
	return width.Ceil()
}

// rotate90CW rotates an image 90 degrees clockwise
func rotate90CW(src image.Image) image.Image {
	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()

	dst := image.NewRGBA(image.Rect(0, 0, h, w))

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.Set(h-1-y, x, src.At(bounds.Min.X+x, bounds.Min.Y+y))
		}
	}

	return dst
}

// rotate90CCW rotates an image 90 degrees counter-clockwise
func rotate90CCW(src image.Image) image.Image {
	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()

	dst := image.NewRGBA(image.Rect(0, 0, h, w))

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.Set(y, w-1-x, src.At(bounds.Min.X+x, bounds.Min.Y+y))
		}
	}

	return dst
}

// RotatePreviewForDisplay rotates a vertical-orientation image for on-screen display
// so the text reads correctly (counter-clockwise)
func RotatePreviewForDisplay(img image.Image) image.Image {
	return rotate90CCW(img)
}

// MeasureString returns the pixel width of s rendered with face.
func MeasureString(face font.Face, s string) int { return measureString(face, s) }

// WrapWordOnly wraps text to maxWidth, breaking only at spaces.
func WrapWordOnly(text string, face font.Face, maxWidth int) []string {
	return wrapTextWordOnly(text, face, maxWidth)
}

// RotateToFit turns img a quarter turn clockwise when its shape (landscape
// or portrait) doesn't match the label buffer's, so it fills the label
// instead of being shrunk to fit its narrow side. Square images and images
// that already match are returned unchanged.
func RotateToFit(img image.Image, labelW, labelH int) image.Image {
	b := img.Bounds()
	imgLandscape, labelLandscape := b.Dx() > b.Dy(), labelW > labelH
	if b.Dx() == b.Dy() || imgLandscape == labelLandscape {
		return img
	}
	return rotate90CW(img)
}
