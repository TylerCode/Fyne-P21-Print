package main

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// caption is small, dimmed helper text (scale marks, tips). It is inset
// like a Label's text so it lines up with the labels and controls above.
func caption(text string, align fyne.TextAlign) fyne.CanvasObject {
	t := canvas.NewText(text, theme.Color(theme.ColorNamePlaceHolder))
	t.TextSize = theme.CaptionTextSize()
	t.Alignment = align
	return container.New(insetLayout{}, t)
}

// insetLayout indents its objects horizontally by the theme's inner padding,
// the same inset a widget.Label applies to its text.
type insetLayout struct{}

func (insetLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	pad := theme.InnerPadding()
	for _, o := range objs {
		o.Move(fyne.NewPos(pad, 0))
		o.Resize(fyne.NewSize(size.Width-2*pad, o.MinSize().Height))
	}
}

func (insetLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	pad := theme.InnerPadding()
	var min fyne.Size
	for _, o := range objs {
		min = min.Max(o.MinSize())
	}
	return fyne.NewSize(min.Width+2*pad, min.Height)
}

// sectionHeading is the bold title of a group of settings in the left panel.
func sectionHeading(text string) *widget.Label {
	return widget.NewLabelWithStyle(text, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
}

// disclosure is a collapsible section: a row with ▶ (collapsed) or ▼
// (expanded) before the title, and content shown only when expanded. It
// replaces widget.Accordion, whose down chevron on a collapsed item reads
// as "already open".
func disclosure(title string, content fyne.CanvasObject) fyne.CanvasObject {
	content.Hide()
	box := container.NewVBox()
	var toggle *widget.Button
	toggle = widget.NewButtonWithIcon(title, theme.MenuExpandIcon(), func() {
		if content.Visible() {
			content.Hide()
			toggle.SetIcon(theme.MenuExpandIcon())
		} else {
			content.Show()
			toggle.SetIcon(theme.MenuDropDownIcon())
		}
		box.Refresh()
	})
	toggle.Importance = widget.LowImportance
	toggle.Alignment = widget.ButtonAlignLeading
	box.Add(toggle)
	box.Add(content)
	return box
}
