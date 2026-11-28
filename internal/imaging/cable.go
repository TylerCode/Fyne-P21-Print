package imaging

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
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
}

// CableTextDir is the direction of a cable label's text.
type CableTextDir int

const (
	// CableTextAuto: a flag takes whichever direction fits the text larger
	// (see flagOrientation); a wrap label runs across the tape, along the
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
// of the layout for the UI.
func RenderCableLabel(c CableLabel, width, height int) (image.Image, string, error) {
	if c.DiameterMM <= 0 {
		return nil, "", errors.New("enter the cable diameter in mm")
	}
	circ := math.Pi * c.DiameterMM
	printLenMM := float64(height) / dotsPerMM
	offsetMM := (c.LabelLenMM - printLenMM) / 2 // label edge to print area

	bg, fg := color.Gray{255}, color.Gray{0}
	if c.Invert {
		bg, fg = fg, bg
	}
	img := image.NewGray(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), &image.Uniform{bg}, image.Point{}, draw.Src)
	opts := TextOptions{WordBreakOnly: true, Invert: c.Invert}

	switch c.Mode {
	case CableFlag:
		flagMM := (c.LabelLenMM - circ - flagSlackMM) / 2
		if flagMM < minFlagMM {
			maxD := (c.LabelLenMM - 2*minFlagMM - flagSlackMM) / math.Pi
			return nil, "", fmt.Errorf("too thick for a flag on a %.0f mm label (max %.1f mm cable); use Wrap or a longer label",
				c.LabelLenMM, maxD)
		}
		// Label-mm to dot row, clamped to the print area.
		row := func(mm float64) int {
			return max(0, min(height, int(math.Round((mm-offsetMM)*dotsPerMM))))
		}
		regions := [][2]int{{row(0), row(flagMM)}, {row(c.LabelLenMM - flagMM), row(c.LabelLenMM)}}
		opts.Orientation = c.TextDir.orientation(func() Orientation {
			return flagOrientation(c.Text, opts.FontName, width, regions[0][1]-regions[0][0])
		})
		for _, r := range regions {
			cell, err := RenderTextWithOptions(c.Text, width, r[1]-r[0], opts)
			if err != nil {
				return nil, "", err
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
		return img, fmt.Sprintf("Flag: %.1f mm tab, %.1f mm wraps the %g mm cable. Fold at the edge marks.%s",
			flagMM, circ+flagSlackMM, c.DiameterMM, across), nil

	default:
		pitchMM := math.Max(minWrapPitchMM, math.Min(circ/wrapCopiesAround, printLenMM))
		pitch := int(math.Round(pitchMM * dotsPerMM))
		n := max(1, height/pitch)
		opts.Orientation = c.TextDir.orientation(func() Orientation {
			return Horizontal // across the tape = along the cable
		})
		// Text along the label runs around the cable, so one repeat only
		// gets a third of the circumference: on a thin cable that splits
		// words between letters. Lengthen the repeat (fewer copies around)
		// until whole words fit at a readable size.
		if opts.Orientation == Vertical {
			step := int(math.Round(0.5 * dotsPerMM))
			for pitch < height {
				whole, size := textFit(c.Text, width, pitch, opts)
				if whole && size >= minWrapFontPt {
					break
				}
				pitch = min(height, pitch+step)
			}
			pitchMM = float64(pitch) / dotsPerMM
			n = max(1, height/pitch)
		}
		cell, err := RenderTextWithOptions(c.Text, width, pitch, opts)
		if err != nil {
			return nil, "", err
		}
		y0 := (height - n*pitch) / 2
		for i := 0; i < n; i++ {
			y := y0 + i*pitch
			draw.Draw(img, image.Rect(0, y, width, y+pitch), cell, cell.Bounds().Min, draw.Src)
		}
		around := circ / pitchMM
		return img, fmt.Sprintf("Wrap: goes %.1f× around a %g mm cable, text every %.1f mm (%.1f× around).",
			c.LabelLenMM/circ, c.DiameterMM, pitchMM, around), nil
	}
}

// flagOrientation picks the text direction for a flag tab of w dots across
// the tape by h dots along it. Text runs along the label, like the Text tab,
// unless running across the tape keeps whole words where along can't, or
// fits a larger size. The printable part of a tab is often short (the print
// area starts about 2 mm into the label), so across can be much roomier.
func flagOrientation(text, fontName string, w, h int) Orientation {
	return AutoOrientation(text, w, h, TextOptions{FontName: fontName, WordBreakOnly: true})
}
