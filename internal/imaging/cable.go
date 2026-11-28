package imaging

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"
)

// CableMode selects how a cable label is laid out.
type CableMode int

const (
	// CableWrap: the label wraps around the cable. The text runs along the
	// cable (across the tape) and repeats around it, so it reads from any side.
	CableWrap CableMode = iota
	// CableFlag: the middle wraps the cable and both ends stick back to back
	// as a flag; the text is printed on each end.
	CableFlag
)

const (
	wrapCopiesAround = 3   // text copies around one turn of the cable
	minWrapPitchMM   = 3.0 // smallest repeat worth printing
	minWrapFontPt    = 6.0 // text along a wrap label gets longer repeats below this
	minFlagMM        = 6.0 // shortest useful flag half
	flagSlackMM      = 0.5 // extra wrap length so the ends meet around the cable
	foldTickDots     = 6
)

// CableLabel describes a cable label on a die-cut label whose print area
// (width x height dots, height along the label) is centred on its length.
type CableLabel struct {
	Text       string
	Mode       CableMode
	DiameterMM float64
	LabelLenMM float64
	Invert     bool
	TextDir    CableTextDir
	// FontSize in points; 0 fits the text to the space. A wrap label's
	// repeats get longer when the text needs more room at this size.
	FontSize float64
}

// CableTextDir is the direction of a cable label's text.
type CableTextDir int

const (
	// CableTextAuto: a flag takes whichever direction fits the text larger
	// (see AutoOrientation); a wrap label runs across the tape, along the
	// cable.
	CableTextAuto   CableTextDir = iota
	CableTextAlong               // along the label, like the Text tab's Horizontal
	CableTextAcross              // across the tape, like the Text tab's Vertical
)

// orientation is the text Orientation for dir, or auto if dir is Auto.
func (dir CableTextDir) orientation(auto func() Orientation) Orientation {
	switch dir {
	case CableTextAlong:
		return Vertical // imaging's Vertical runs along the label
	case CableTextAcross:
		return Horizontal
	}
	return auto()
}

// RenderCableLabel renders the label at print resolution (width dots across
// the print head, height dots along the label) and returns a one-line summary
// of the layout for the UI, followed by any warning.
func RenderCableLabel(c CableLabel, width, height int) (image.Image, string, error) {
	img, l, err := RenderCableLayout(c, width, height)
	if err != nil {
		return nil, "", err // not a nil *image.Gray in a non-nil interface
	}
	return img, strings.TrimSpace(l.Info + " " + l.Warning), nil
}

// CableLayout describes a rendered cable label.
type CableLayout struct {
	Info    string  // how the label lays out
	Warning string  // why it won't work as intended; "" if it will
	FontPt  float64 // the font size the text got (chosen or fitted)
}

// RenderCableLayout is RenderCableLabel with the layout details.
func RenderCableLayout(c CableLabel, width, height int) (img *image.Gray, l CableLayout, err error) {
	if c.DiameterMM <= 0 {
		return nil, l, errors.New("enter the cable diameter in mm")
	}
	circ := math.Pi * c.DiameterMM
	printLenMM := float64(height) / dotsPerMM
	offsetMM := (c.LabelLenMM - printLenMM) / 2 // label edge to print area

	bg, fg := color.Gray{255}, color.Gray{0}
	if c.Invert {
		bg, fg = fg, bg
	}
	img = image.NewGray(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), &image.Uniform{bg}, image.Point{}, draw.Src)
	opts := TextOptions{WordBreakOnly: true, Invert: c.Invert, FontSize: c.FontSize}

	switch c.Mode {
	case CableFlag:
		flagMM := (c.LabelLenMM - circ - flagSlackMM) / 2
		if flagMM < minFlagMM {
			maxD := (c.LabelLenMM - 2*minFlagMM - flagSlackMM) / math.Pi
			return nil, l, fmt.Errorf("too thick for a flag on a %.0f mm label (max %.1f mm cable); use Wrap or a longer label",
				c.LabelLenMM, maxD)
		}
		// Label-mm to dot row, clamped to the print area.
		row := func(mm float64) int {
			return max(0, min(height, int(math.Round((mm-offsetMM)*dotsPerMM))))
		}
		regions := [][2]int{{row(0), row(flagMM)}, {row(c.LabelLenMM - flagMM), row(c.LabelLenMM)}}
		tabH := regions[0][1] - regions[0][0]
		opts.Orientation = c.TextDir.orientation(func() Orientation {
			return AutoOrientation(c.Text, width, tabH, opts)
		})
		if whole, _ := textFit(c.Text, width, tabH, opts); !whole {
			if c.FontSize > 0 {
				l.Warning = tooLargeWarning
			} else {
				l.Warning = "The text doesn't fit the tab without splitting words; shorten it or add line breaks."
			}
		}
		for _, r := range regions {
			cell, err := RenderTextWithOptions(c.Text, width, r[1]-r[0], opts)
			if err != nil {
				return nil, l, err
			}
			draw.Draw(img, image.Rect(0, r[0], width, r[1]), cell, cell.Bounds().Min, draw.Src)
		}
		// Fold marks at both edges where the flag halves meet the cable.
		for _, y := range []int{regions[0][1], regions[1][0]} {
			for dy := -1; dy <= 0; dy++ {
				for dx := 0; dx < foldTickDots; dx++ {
					img.SetGray(dx, y+dy, fg)
					img.SetGray(width-1-dx, y+dy, fg)
				}
			}
		}
		across := ""
		if c.TextDir == CableTextAuto && opts.Orientation == Horizontal {
			across = " Text runs across the tab, where it fits larger."
		}
		l.Info = fmt.Sprintf("Flag: %.1f mm tab, %.1f mm wraps the %g mm cable. Fold at the edge marks.%s",
			flagMM, circ+flagSlackMM, c.DiameterMM, across)
		l.FontPt = FittedFontSize(c.Text, width, tabH, opts)
		return img, l, nil

	default:
		pitchMM := math.Max(minWrapPitchMM, math.Min(circ/wrapCopiesAround, printLenMM))
		pitch := int(math.Round(pitchMM * dotsPerMM))
		opts.Orientation = c.TextDir.orientation(func() Orientation {
			return Horizontal // across the tape = along the cable
		})
		// gap is the extra space between copies beyond the text margins,
		// so that larger text gets a wider gap (one em in all).
		gap := func(size float64) int {
			return min(pitch/2, max(0, int(math.Round(size*textDPI/72))-2*textMarginY))
		}
		// One repeat gets a third of the circumference. Text along the
		// label runs around the cable, so on a thin cable that splits words
		// between letters; text at a chosen font size may need more room in
		// either direction, and so may long text across the tape even at
		// the smallest size. Lengthen the repeat (fewer copies around) until
		// whole words fit (at a readable size when fitting along).
		step := int(math.Round(0.5 * dotsPerMM))
		for pitch < height {
			g := 0
			if c.FontSize > 0 {
				g = gap(c.FontSize)
			}
			whole, size := textFit(c.Text, width, pitch-g, opts)
			if whole && (c.FontSize > 0 || opts.Orientation == Horizontal || size >= minWrapFontPt) {
				break
			}
			pitch = min(height, pitch+step)
		}
		pitchMM = float64(pitch) / dotsPerMM
		n := max(1, height/pitch)
		size := c.FontSize
		if size <= 0 {
			size = FittedFontSize(c.Text, width, pitch, opts)
		}
		g := gap(size)
		cellH := pitch - g
		cell, err := RenderTextWithOptions(c.Text, width, cellH, opts)
		if err != nil {
			return nil, l, err
		}
		y0 := (height-n*pitch)/2 + g/2
		for i := 0; i < n; i++ {
			y := y0 + i*pitch
			draw.Draw(img, image.Rect(0, y, width, y+cellH), cell, cell.Bounds().Min, draw.Src)
		}
		l.FontPt = FittedFontSize(c.Text, width, cellH, opts)
		if whole, _ := textFit(c.Text, width, cellH, opts); !whole {
			if c.FontSize > 0 {
				l.Warning = tooLargeWarning
			} else {
				l.Warning = "The text doesn't fit even at the smallest size and gets cut off; shorten it or add line breaks."
			}
		}
		textMM, warning := wrapReadability(c, circ, offsetMM, cell, bg, y0, pitch, n, opts.Orientation)
		if l.Warning == "" {
			l.Warning = warning
		}
		// Text across the tape stacks its lines around the cable (its
		// height); text along the label runs around it (its length).
		extent := "high"
		if opts.Orientation == Vertical {
			extent = "long"
		}
		l.Info = fmt.Sprintf("Wrap the cable:\n"+
			"• one wrap needs %.1f mm of label\n"+
			"• the %.0f mm label wraps %.1f× around the %g mm cable\n"+
			"• from one side you see about %.1f mm of the cable's surface\n"+
			"• your text is %.1f mm %s and repeats every %.1f mm, so it shows %.1f× on the final wrap",
			circ, c.LabelLenMM, c.LabelLenMM/circ, c.DiameterMM, circ/2, textMM, extent, pitchMM, circ/pitchMM)
		return img, l, nil
	}
}

const tooLargeWarning = "The text is too large at this font size and gets cut off."

// wrapReadability checks that a wrapped label can be read on the cable. A
// label longer than the circumference covers itself, so only its final
// wrap (the last circumference at whichever end ends up outside) stays
// visible. It returns how far one copy of the text reaches around the cable
// and why the label won't work, if it won't: it must close around the
// cable, one copy must fit the side that faces you, and the final wrap must
// show a whole copy at either end. Copy i of the cell is drawn at row
// y0+i*pitch.
func wrapReadability(c CableLabel, circ, offsetMM float64, cell image.Image, bg color.Gray, y0, pitch, n int, o Orientation) (textMM float64, warning string) {
	top, bottom, ok := inkRows(cell, bg)
	if !ok {
		return 0, ""
	}
	textMM = float64(bottom-top) / dotsPerMM
	turn := circ * dotsPerMM
	off := offsetMM * dotsPerMM
	end := c.LabelLenMM*dotsPerMM - off
	visible := n
	for _, e := range [][2]float64{{-off, turn - off}, {end - turn, end}} {
		k := 0
		for i := 0; i < n; i++ {
			if a, b := float64(y0+i*pitch+top), float64(y0+i*pitch+bottom); a >= e[0] && b <= e[1] {
				k++
			}
		}
		visible = min(visible, k)
	}

	if c.LabelLenMM < circ {
		return textMM, fmt.Sprintf("The %.0f mm label is shorter than once around a %g mm cable (%.1f mm), so it can't close; use a longer label.",
			c.LabelLenMM, c.DiameterMM, circ)
	}
	if faceMM := circ / 2; textMM > faceMM {
		fix := "fewer lines"
		if o == Vertical {
			fix = "Vertical orientation"
		}
		return textMM, fmt.Sprintf("Looking at the cable, you only see about %.1f mm of a %g mm cable. You would have to turn the cable to read it. Use a smaller font size or %s.",
			faceMM, c.DiameterMM, fix)
	}
	if visible == 0 {
		return textMM, "The final wrap doesn't show your text in full at both ends of the label. Use a smaller font size."
	}
	return textMM, ""
}

// inkRows returns the first and one past the last row of img that has a
// pixel other than bg.
func inkRows(img image.Image, bg color.Gray) (top, bottom int, ok bool) {
	b := img.Bounds()
	top, bottom = b.Max.Y, b.Min.Y
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if color.GrayModel.Convert(img.At(x, y)).(color.Gray).Y != bg.Y {
				top, bottom, ok = min(top, y), y+1, true
				break
			}
		}
	}
	return top, bottom, ok
}
