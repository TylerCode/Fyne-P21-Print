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
	// orientation is "Horizontal", "Vertical" or "" (auto-rotate), as in
	// library.CableLabel.
	orientation string
}

const cableAutoRotate = "Auto-rotate"

func (a *App) buildCableTab() fyne.CanvasObject {
	c := &a.cable
	c.diameterMM = cablePresets[0].mm

	c.entry = widget.NewMultiLineEntry()
	c.entry.SetPlaceHolder("Cable label text…")
	c.entry.SetMinRowsVisible(2)
	c.entry.OnChanged = func(string) { a.updateCablePreview() }

	diameter := widget.NewEntry()
	diameter.SetPlaceHolder("diameter in mm")
	diameter.SetText(strconv.FormatFloat(c.diameterMM, 'g', -1, 64))
	diameter.Hide()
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
			diameter.Show()
			diameter.OnChanged(diameter.Text)
			return
		}
		diameter.Hide()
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
	orientation := widget.NewSelect([]string{cableAutoRotate, "Horizontal", "Vertical"}, func(s string) {
		c.orientation = s
		if s == cableAutoRotate {
			c.orientation = ""
		}
		a.updateCablePreview()
	})
	orientation.SetSelected(cableAutoRotate)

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
		if l.Orientation == "" {
			orientation.SetSelected(cableAutoRotate)
		} else {
			orientation.SetSelected(l.Orientation)
		}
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
		widget.NewFormItem("Cable", container.NewVBox(cableType, diameter)),
		widget.NewFormItem("Style", container.NewVBox(mode, c.info)),
		widget.NewFormItem("Orientation", orientation),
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
	img, info, err := imaging.RenderCableLabel(c.label().Options(a.labelSize), a.labelSize.PixelW, a.labelSize.PixelH)
	if err != nil {
		a.sourceImg = nil
		a.clearPreview()
		c.setInfo(err.Error(), true)
		return
	}
	c.setInfo(info, false)
	a.sourceImg = img
	a.updatePreview()
	if a.currentPrinter() != nil {
		a.printBtn.Enable()
	}
}

// label is the Cable tab's current label and settings.
func (c *cableTab) label() library.CableLabel {
	return library.CableLabel{
		Text: c.entry.Text, Flag: c.mode == imaging.CableFlag, DiameterMM: c.diameterMM,
		Invert: c.invert, Orientation: c.orientation,
	}
}

// setInfo shows text under the Style setting: as a hint, or in the error
// colour when it stops the label from printing.
func (c *cableTab) setInfo(text string, isErr bool) {
	c.info.Set(text, isErr)
}
