package main

import (
	"fmt"
	"image/color"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// valueSlider puts s's current value, formatted with format (e.g. "%.0f pt"),
// to its right, so every slider in the app shows what it is set to. Set
// s.OnChanged before calling it.
func valueSlider(s *widget.Slider, format string) fyne.CanvasObject {
	row, _ := valueSliderShow(s, format)
	return row
}

// valueSliderShow is valueSlider that also returns show, which moves the
// slider to v and shows v without calling OnChanged: for a value the app
// worked out, such as the fitted font size while the slider is disabled.
func valueSliderShow(s *widget.Slider, format string) (row fyne.CanvasObject, show func(v float64)) {
	value := widget.NewLabel(fmt.Sprintf(format, s.Value))
	value.Alignment = fyne.TextAlignTrailing
	onChanged := s.OnChanged
	s.OnChanged = func(v float64) {
		value.SetText(fmt.Sprintf(format, v))
		if onChanged != nil {
			onChanged(v)
		}
	}
	// Every value gets the same width, so the sliders in a form end in line.
	width := canvas.NewRectangle(color.Transparent)
	width.SetMinSize(fyne.NewSize(widget.NewLabel("888.8 mm").MinSize().Width, 0))
	show = func(v float64) {
		s.Value = v
		s.Refresh()
		value.SetText(fmt.Sprintf(format, v))
	}
	return container.NewBorder(nil, nil, nil, container.NewStack(width, value), s), show
}

// hint is small text in the placeholder colour (like the Lighter/Darker
// captions) explaining the setting above it, shown inside that setting's
// form row so it reads as part of it. An error shows in the error colour.
// Each line of the text is a paragraph of its own.
type hint struct {
	*widget.RichText
}

func newHint(text string) *hint {
	rt := widget.NewRichText()
	rt.Wrapping = fyne.TextWrapWord
	h := &hint{RichText: rt}
	// Register h as the widget, so a Refresh redraws what the window shows
	// (it draws h, not the embedded RichText).
	h.ExtendBaseWidget(h)
	h.Set(text, false)
	return h
}

// Set shows text, in the error colour if isErr.
func (h *hint) Set(text string, isErr bool) {
	if isErr {
		h.SetParts("", text)
	} else {
		h.SetParts(text, "")
	}
}

// SetParts shows info in the hint colour, then warning in the error colour.
func (h *hint) SetParts(info, warning string) {
	h.Segments = nil
	add := func(text string, color fyne.ThemeColorName) {
		if text == "" {
			return
		}
		for _, line := range strings.Split(text, "\n") {
			h.Segments = append(h.Segments, &widget.TextSegment{Text: line, Style: widget.RichTextStyle{
				ColorName: color, SizeName: theme.SizeNameCaptionText,
			}})
		}
	}
	add(info, theme.ColorNamePlaceHolder)
	add(warning, theme.ColorNameError)
	h.Refresh()
}

// narrowable lets o be laid out narrower than its minimum width, down to
// maxMin: long dropdown entries are cut off with "…" instead of making the
// whole window wider. Its height stays o's minimum height.
func narrowable(o fyne.CanvasObject, maxMin float32) fyne.CanvasObject {
	return container.New(narrowLayout{maxMin}, o)
}

type narrowLayout struct{ maxMin float32 }

func (l narrowLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	m := objects[0].MinSize()
	return fyne.NewSize(min(m.Width, l.maxMin), m.Height)
}

func (l narrowLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	objects[0].Move(fyne.NewPos(0, 0))
	objects[0].Resize(size)
}
