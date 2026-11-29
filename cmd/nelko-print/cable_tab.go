package main

import (
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"nelko-print/internal/imaging"
	"nelko-print/internal/library"
)

// cablePresets are typical outer diameters; the layout tolerates +-1 mm, so
// nobody has to measure a USB cable.
var cablePresets = []struct {
	name string
	mm   float64
}{
	{"USB cable (4 mm)", 4},
	{"Thin USB / earbuds (3 mm)", 3},
	{"Ethernet (6 mm)", 6},
	{"HDMI / power cord (7.5 mm)", 7.5},
}

const customCable = "Custom size…"

// cableTab holds the Cable tab's widgets and settings.
type cableTab struct {
	entry      *widget.Entry
	info       *hint
	apply      func(library.CableLabel) // restores a saved cable label
	mode       imaging.CableMode
	diameterMM float64
	invert     bool
	// orientation is "Horizontal", "Vertical" or library.AutoRotate, as in
	// library.CableLabel.
	orientation string
	fitText     bool    // fit the text to the space; else fontSize
	fontSize    float64 // points
	// showFontSize shows a size on the font slider (the fitted one while
	// fitting) without changing fontSize.
	showFontSize func(float64)
}

// defaultCableFontPt is the Cable tab's font size before the user picks
// one. The tape is only 12 mm wide, so useful sizes are small: about
// 4-9 pt for two lines, hence steps of 0.1 pt from 3 to 16 pt.
const defaultCableFontPt = 6

func (a *App) buildCableTab() fyne.CanvasObject {
	c := &a.cable
	c.diameterMM = cablePresets[0].mm
	c.fitText, c.fontSize = true, defaultCableFontPt

	c.entry = widget.NewMultiLineEntry()
	c.entry.SetPlaceHolder("Cable label text…")
	c.entry.SetMinRowsVisible(2)
	c.entry.OnChanged = func(string) { a.updateCablePreview() }

	diameter := widget.NewEntry()
	diameter.SetPlaceHolder("diameter")
	diameter.SetText(strconv.FormatFloat(c.diameterMM, 'g', -1, 64))
	// The unit stays visible next to the number (the placeholder goes once
	// there is text).
	diameterRow := container.NewBorder(nil, nil, nil, widget.NewLabel("mm"), diameter)
	diameterRow.Hide()
	diameter.OnChanged = func(s string) {
		d, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "mm")), 64)
		if err != nil || d <= 0 {
			d = 0 // RenderCableLabel reports it
		}
		c.diameterMM = d
		a.updateCablePreview()
	}

	names := make([]string, 0, len(cablePresets)+1)
	for _, p := range cablePresets {
		names = append(names, p.name)
	}
	cableType := widget.NewSelect(append(names, customCable), func(s string) {
		if s == customCable {
			diameterRow.Show()
			diameter.OnChanged(diameter.Text)
			return
		}
		diameterRow.Hide()
		for _, p := range cablePresets {
			if p.name == s {
				c.diameterMM = p.mm
				diameter.SetText(strconv.FormatFloat(p.mm, 'g', -1, 64))
			}
		}
		a.updateCablePreview()
	})
	cableType.SetSelected(cablePresets[0].name)

	mode := widget.NewRadioGroup([]string{"Wrap", "Flag"}, func(s string) {
		if s == "Flag" {
			c.mode = imaging.CableFlag
		} else {
			c.mode = imaging.CableWrap
		}
		a.updateCablePreview()
	})
	mode.Horizontal = true
	mode.Required = true
	mode.SetSelected("Wrap")

	// Auto-rotate turns a flag's text across the tape when it fits larger
	// there; Horizontal runs along the label, Vertical across the tape.
	orientation := widget.NewSelect([]string{library.AutoRotate, "Horizontal", "Vertical"}, func(s string) {
		c.orientation = s
		a.updateCablePreview()
	})
	orientation.SetSelected(library.AutoRotate)

	// Font size, as on the Text tab: the slider is off while the text is
	// fitted. A wrap label's repeats get longer for larger text.
	fontSize := widget.NewSlider(3, 16)
	fontSize.Step = 0.1
	fontSize.Value = c.fontSize
	fontSize.OnChanged = func(f float64) {
		c.fontSize = f
		a.updateCablePreview()
	}
	fontSizeRow, showFontSize := valueSliderShow(fontSize, "%.1f pt")
	c.showFontSize = showFontSize
	fitText := widget.NewCheck("Fit text size to label", func(b bool) {
		c.fitText = b
		if b {
			fontSize.Disable() // updateCablePreview shows the fitted size
		} else {
			fontSize.Enable()
			showFontSize(c.fontSize) // back to the chosen size
		}
		a.updateCablePreview()
	})
	fitText.SetChecked(true)

	invert := widget.NewCheck("Invert", func(b bool) {
		c.invert = b
		a.updateCablePreview()
	})

	// Restore a saved label through the widgets, so their callbacks keep
	// the settings and preview in sync.
	c.apply = func(l library.CableLabel) {
		preset := customCable
		for _, p := range cablePresets {
			if p.mm == l.DiameterMM {
				preset = p.name
			}
		}
		cableType.SetSelected(preset)
		if preset == customCable {
			diameter.SetText(strconv.FormatFloat(l.DiameterMM, 'g', -1, 64))
		}
		if l.Flag {
			mode.SetSelected("Flag")
		} else {
			mode.SetSelected("Wrap")
		}
		if l.Orientation == "Horizontal" || l.Orientation == "Vertical" {
			orientation.SetSelected(l.Orientation)
		} else {
			orientation.SetSelected(library.AutoRotate) // also "" from older labels
		}
		if l.FontSize > 0 {
			fontSize.SetValue(l.FontSize)
		}
		fitText.SetChecked(l.FontSize <= 0) // older labels: fitted
		invert.SetChecked(l.Invert)
		c.entry.SetText(l.Text)
	}

	// What the chosen style does, or how the label lays out once there is
	// text: shown right under Wrap/Flag, as part of the Style setting.
	c.info = newHint("")
	if a.savedCable != nil { // remembered from the last session
		c.apply(*a.savedCable)
	}

	form := widget.NewForm(
		widget.NewFormItem("Cable", container.NewVBox(cableType, diameterRow)),
		widget.NewFormItem("Style", container.NewVBox(mode, c.info)),
		widget.NewFormItem("Orientation", orientation),
		widget.NewFormItem("Font size", fontSizeRow),
		widget.NewFormItem("", fitText),
		widget.NewFormItem("", invert),
	)
	// Same layout as the Text tab: the text with its emoji picker, then the
	// settings in the shared order (kind, orientation, Invert last).
	return container.NewVBox(
		container.NewBorder(nil, nil, nil, a.emojiPickerButton(c.entry), c.entry),
		form)
}

func (a *App) updateCablePreview() {
	a.settingsChanged() // every Cable tab change comes through here
	if a.activeTab != "Cable" {
		return
	}
	c := &a.cable
	if strings.TrimSpace(c.entry.Text) == "" {
		a.sourceImg = nil
		a.clearPreview()
		c.setInfo("Wrap: text repeats around the cable. Flag: the ends stick together as a tab.", false)
		return
	}
	img, layout, err := imaging.RenderCableLayout(c.label().Options(a.labelSize), a.labelSize.PixelW, a.labelSize.PixelH)
	if err != nil {
		a.sourceImg = nil
		a.clearPreview()
		c.setInfo(err.Error(), true)
		return
	}
	if c.fitText && c.showFontSize != nil {
		c.showFontSize(layout.FontPt)
	}
	// A warning shows in the error colour under the layout; the label
	// still prints.
	c.info.SetParts(layout.Info, layout.Warning)
	a.sourceImg = img
	a.updatePreview()
	a.updatePrintButton()
}

// label is the Cable tab's current label and settings.
func (c *cableTab) label() library.CableLabel {
	return library.CableLabel{
		Text: c.entry.Text, Flag: c.mode == imaging.CableFlag, DiameterMM: c.diameterMM,
		Invert: c.invert, Orientation: c.orientation, FontSize: c.labelFontSize(),
	}
}

// labelFontSize is the font size to store and render: 0 while fitting.
func (c *cableTab) labelFontSize() float64 {
	if c.fitText {
		return 0
	}
	return c.fontSize
}

// setInfo shows text under the Style setting: as a hint, or in the error
// colour when it stops the label from printing.
func (c *cableTab) setInfo(text string, isErr bool) {
	c.info.Set(text, isErr)
}
