package imaging

import (
	"image"
	"image/color"
	"image/draw"
	"math"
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
	WordBreakOnly bool // Shrink rather than split a word between letters
	// PaddingX is extra space in pixels kept clear at both ends of each
	// line, i.e. at the label's sides in reading direction. Text is fitted
	// and aligned in the remaining width.
	PaddingX int
	Align    TextAlign // how lines sit in that width; centered by default
	// AutoRotate ignores Orientation and takes whichever direction fits the
	// text larger (see AutoOrientation).
	AutoRotate bool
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
	minFontSize = 3.0
)

// RenderTextWithOptions creates an image from text with full options. The
// text block is centered on its ink (not its line boxes), so auto-fitted text
// sits visually centered and uses the whole label.
func RenderTextWithOptions(text string, width, height int, opts TextOptions) (image.Image, error) {
	if _, err := fonts.Get(opts.FontName); err != nil {
		return nil, err
	}

	if opts.AutoRotate {
		opts.Orientation = AutoOrientation(text, width, height, opts)
	}
	renderW, renderH, pad := textArea(width, height, opts)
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

// textArea is the area text is laid out in for opts.Orientation: the
// render size (lines run along renderW; for Vertical the label buffer is
// swapped, and the result rotated afterwards) and the side padding,
// limited to leave at least a pixel.
func textArea(width, height int, opts TextOptions) (renderW, renderH, pad int) {
	renderW, renderH = width, height
	if opts.Orientation == Vertical {
		renderW, renderH = height, width
	}
	pad = min(max(opts.PaddingX, 0), (renderW-1)/2)
	return renderW, renderH, pad
}

// AutoOrientation returns the direction in which text fits a width x height
// label buffer better: whole words before split ones, then the larger size
// (fitted, or opts.FontSize if set). Ties keep the text along the label
// (Vertical), the usual way to read a label.
func AutoOrientation(text string, width, height int, opts TextOptions) Orientation {
	try := func(o Orientation) (wholeWords bool, size float64) {
		opts.Orientation = o
		return textFit(text, width, height, opts)
	}
	alongOK, along := try(Vertical)
	acrossOK, across := try(Horizontal)
	if acrossOK && (!alongOK || across > along) {
		return Horizontal
	}
	return Vertical
}

// FittedFontSize is the font size RenderTextWithOptions uses for text in a
// width x height buffer: opts.FontSize if set, else the fitted size.
func FittedFontSize(text string, width, height int, opts TextOptions) float64 {
	if opts.FontSize > 0 {
		return opts.FontSize
	}
	if opts.AutoRotate {
		opts.Orientation = AutoOrientation(text, width, height, opts)
	}
	_, size := textFit(text, width, height, opts)
	return size
}

// textFit reports whether text keeps whole words (no word split between
// letters) in a width x height label buffer with opts, and the font size it
// gets (fitted, or opts.FontSize if set).
func textFit(text string, width, height int, opts TextOptions) (wholeWords bool, size float64) {
	renderW, renderH, pad := textArea(width, height, opts)
	textW := renderW - 2*pad
	size = opts.FontSize
	if size <= 0 {
		size = FitFontSize(opts.FontName, text, textW, renderH, opts.WordBreakOnly)
	}
	b := layoutText(opts.FontName, text, textW, size, opts.WordBreakOnly)
	defer b.face.Close()
	return b.fits(text, textW, renderH, true), size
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
// In word-only mode a piece (word, or part of a word after "-" or "/") that
// had to be split between letters does not count as fitting, so auto-sizing
// shrinks the text instead.
func (b textBlock) fits(text string, renderW, renderH int, wordOnly bool) bool {
	maxW := renderW - 2*textMarginX
	if b.maxW > maxW || b.inkH > renderH-2*textMarginY {
		return false
	}
	if wordOnly {
		for _, para := range strings.Split(text, "\n") {
			pieces, _ := breakPieces(para)
			for _, piece := range pieces {
				if measureString(b.face, piece) > maxW {
					return false
				}
			}
		}
	}
	return true
}

// FitFontSize returns the largest font size (points, 0.1 pt steps) at which
// text fits the renderW x renderH area, or minFontSize if nothing fits.
func FitFontSize(fontName, text string, renderW, renderH int, wordOnly bool) float64 {
	fitsAt := func(size float64) bool {
		b := layoutText(fontName, text, renderW, size, wordOnly)
		defer b.face.Close()
		return b.fits(text, renderW, renderH, wordOnly)
	}
	// Search whole tenths of a point, so the size shown is the size used.
	// Ink of a single line is at most ~1.2 em tall, so this bounds it.
	lo := int(math.Round(minFontSize * 10))
	hi := int(math.Ceil(float64(renderH)*72/textDPI*1.25*10)) + 1
	if !fitsAt(float64(lo) / 10) {
		return float64(lo) / 10
	}
	for hi-lo > 1 { // fits at lo, not at hi
		mid := (lo + hi) / 2
		if fitsAt(float64(mid) / 10) {
			lo = mid
		} else {
			hi = mid
		}
	}
	return float64(lo) / 10
}

// Lines break at natural points: between words, and after "-" or "/"
// inside a word ("Wohn-|zimmer", "Ein|/Aus"). Only a piece that is wider
// than a whole line is split between letters. In word-only mode the text
// is shrunk instead, so that this last resort is avoided (see fits).

// breakPieces splits a paragraph into the pieces a line may break between.
// glue[i] joins piece i to the one before it on the same line: a space
// between words, nothing after "-" or "/".
func breakPieces(para string) (pieces, glue []string) {
	for _, word := range strings.Fields(para) {
		sep := " "
		if len(pieces) == 0 {
			sep = ""
		}
		start := 0
		for i, r := range word {
			if (r != '-' && r != '/') || i+1 == len(word) {
				continue
			}
			// Break after the divider, unless the piece would be dividers only
			// ("--", a leading "/"): those stay with what follows.
			if piece := word[start : i+1]; strings.Trim(piece, "-/") != "" {
				pieces, glue = append(pieces, piece), append(glue, sep)
				sep, start = "", i+1
			}
		}
		pieces, glue = append(pieces, word[start:]), append(glue, sep)
	}
	return pieces, glue
}

// wrapNatural wraps text to maxWidth at natural break points, splitting a
// piece between letters only if it is wider than a line on its own.
func wrapNatural(text string, face font.Face, maxWidth int) []string {
	var lines []string
	for _, para := range strings.Split(text, "\n") {
		pieces, glue := breakPieces(para)
		if len(pieces) == 0 {
			lines = append(lines, "")
			continue
		}
		line := ""
		for i, piece := range pieces {
			if line != "" && measureString(face, line+glue[i]+piece) <= maxWidth {
				line += glue[i] + piece
				continue
			}
			if line != "" {
				lines = append(lines, line)
			}
			line = piece
			if measureString(face, piece) > maxWidth {
				line = breakLongWord(piece, face, maxWidth, &lines)
			}
		}
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// wrapText and wrapTextWordOnly wrap the same way; the modes differ only in
// how the font size is fitted (see fits).
func wrapText(text string, face font.Face, maxWidth int) []string {
	return wrapNatural(text, face, maxWidth)
}

func wrapTextWordOnly(text string, face font.Face, maxWidth int) []string {
	return wrapNatural(text, face, maxWidth)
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

// WrapWordOnly wraps text to maxWidth at spaces, "-" and "/"; only a piece
// wider than a line is split between letters.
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
