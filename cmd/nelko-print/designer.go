package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	xdraw "golang.org/x/image/draw"

	"nelko-print/internal/fonts"
	"nelko-print/internal/imaging"
	"nelko-print/internal/label"
	"nelko-print/internal/tspl"
)

func (a *App) buildDesignerTab() fyne.CanvasObject {
	a.designCanvas = newLabelCanvas(a.designDoc, a.labelSize, a.rebuildDesigner)
	a.designProps = container.NewVBox(widget.NewLabel("Select an element to edit"))

	// Delete/Backspace removes the selected element. The window only gets
	// keys no text field takes; the canvas drops text focus on a click.
	a.window.Canvas().SetOnTypedKey(func(ev *fyne.KeyEvent) {
		if a.activeTab != "Designer" || a.designCanvas.Selected() == nil {
			return
		}
		if ev.Name == fyne.KeyDelete || ev.Name == fyne.KeyBackspace {
			a.designCanvas.DeleteSelected()
		}
	})

	addText := widget.NewButton("+ Text", func() {
		a.designCanvas.Add(label.NewText("Text"))
		a.refreshDesignerProps()
		// Ready to type: focused, with the placeholder selected so typing
		// replaces it.
		if e := a.designTextEntry; e != nil {
			a.window.Canvas().Focus(e)
			e.TypedShortcut(&fyne.ShortcutSelectAll{})
		}
	})
	addBarcode := widget.NewButton("+ Barcode", func() {
		a.designCanvas.Add(label.NewBarcode(label.Aztec, "12345"))
		a.refreshDesignerProps()
	})
	addShape := widget.NewButton("+ Shape", func() {
		a.designCanvas.Add(label.NewShape(label.FilledRect))
		a.refreshDesignerProps()
	})
	addImage := widget.NewButton("+ Image", func() { a.designerLoadImage() })
	delBtn := widget.NewButtonWithIcon("", theme.DeleteIcon(), func() {
		a.designCanvas.DeleteSelected()
		a.refreshDesignerProps()
	})
	// "…" marks buttons that open a dialog, as everywhere in the app.
	saveBtn := widget.NewButton("Save…", func() { a.designerSave() })
	loadBtn := widget.NewButton("Load…", func() { a.designerLoad() })
	exportBtn := widget.NewButton("Export…", func() { a.designerExportPNG() })

	dupBtn := widget.NewButtonWithIcon("", theme.ContentCopyIcon(), func() {
		a.designCanvas.DuplicateSelected()
	})
	toolbar := container.NewHBox(addText, addImage, addBarcode, addShape, dupBtn, delBtn,
		widget.NewSeparator(), saveBtn, loadBtn, exportBtn)

	// The strip is as tall as its tallest content from the start, so
	// selecting an element doesn't shrink the canvas or move the split
	// above the preview.
	reserve := canvas.NewRectangle(color.Transparent)
	reserve.SetMinSize(fyne.NewSize(0, designPropsHeight()))
	return container.NewBorder(
		// Scrolls sideways when the window is too narrow for all buttons,
		// instead of setting the window's minimum width.
		container.NewHScroll(toolbar),
		container.NewStack(reserve, a.designProps),
		nil, nil,
		// Scales itself to the available space, no scrolling. Clipped, as
		// an element may reach past the label and the canvas; it was drawn
		// over the rest of the window.
		newClipKeepMin(a.designCanvas),
	)
}

// clipKeepMin is a container.Clip that keeps its content's minimum size;
// Clip's own is 1x1, which let the window shrink until the label was cut off.
type clipKeepMin struct {
	*container.Clip
}

func newClipKeepMin(content fyne.CanvasObject) *clipKeepMin {
	return &clipKeepMin{container.NewClip(content)}
}

func (c *clipKeepMin) MinSize() fyne.Size { return c.Content.MinSize() }

// renderDesignPreview re-renders the label into the shared preview without
// touching the property strip (so it is safe to call from a property's
// OnChanged handler while that widget has focus). The shared preview is shown
// in the same landscape orientation as the editor canvas so the two match;
// a.sourceImg keeps the portrait (print-ready) image for the Print button.
func (a *App) renderDesignPreview() {
	a.settingsChanged() // the design changed; remember it
	if a.designDoc == nil {
		return
	}
	a.sourceImg = label.Render(a.designDoc, a.labelSize)
	threshold, invert := a.monoSettings()
	mono := imaging.ToMonochrome(a.sourceImg, a.labelSize.PixelW, a.labelSize.PixelH, threshold, invert)
	prev := imaging.PreviewMonochrome(mono, a.labelSize.PixelW, a.labelSize.PixelH)
	// Rotate the portrait preview back to landscape to match the editor.
	prev = imaging.RotatePreviewForDisplay(prev)
	a.showPreview(prev)
	a.updatePrintButton()
}

// rebuildDesigner is the canvas onChange callback: a structural or selection
// change happened, so refresh both the preview and the property strip.
func (a *App) rebuildDesigner() {
	a.renderDesignPreview()
	a.refreshDesignerProps()
}

func (a *App) designerLoadImage() {
	a.openFile("Add image", imageExts, func(r io.Reader) error {
		img, err := imaging.Decode(r)
		if err != nil {
			return err
		}
		a.designCanvas.Add(newDesignerImage(img, a.labelSize))
		a.refreshDesignerProps()
		return nil
	})
}

// maxDesignerImagePx caps the longer side of an image kept in a design: a
// little more than the longest label (532 dots), as it prints at one dot
// per pixel. A full-size photo made the remembered design many megabytes,
// re-encoded on every change.
const maxDesignerImagePx = 600

// newDesignerImage makes an image element that fits the label, keeping the
// image's shape. Its box used to be the image's own pixel size, so a photo
// was many times larger than the label, with its resize handle off-canvas.
func newDesignerImage(img image.Image, size tspl.LabelSize) *label.ImageElement {
	b := img.Bounds()
	if long := max(b.Dx(), b.Dy()); long > maxDesignerImagePx {
		s := float64(maxDesignerImagePx) / float64(long)
		dst := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(b.Dx())*s+0.5)), max(1, int(float64(b.Dy())*s+0.5))))
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, xdraw.Src, nil)
		img = dst
	}
	el := label.NewImage(img)
	// The canvas is landscape: PixelH wide, PixelW high.
	w, h := float64(img.Bounds().Dx()), float64(img.Bounds().Dy())
	s := math.Min(float64(size.PixelH)/w, float64(size.PixelW)/h)
	r := el.Bounds()
	r.W, r.H = math.Max(8, math.Round(w*s)), math.Max(8, math.Round(h*s))
	el.SetBounds(r)
	return el
}

func (a *App) designerSave() {
	a.saveFile("Save label design", "label.nlbl", []string{"nlbl"}, func(w io.Writer) error {
		// Store the label size so loading the design restores it.
		a.designDoc.LabelSize = a.labelSize.Name
		data, err := label.MarshalDocument(a.designDoc)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	})
}

func (a *App) designerLoad() {
	a.openFile("Load label design", []string{"nlbl", "json"}, func(r io.Reader) error {
		data, err := io.ReadAll(r)
		if err != nil {
			return err
		}
		doc, err := label.UnmarshalDocument(data)
		if err != nil {
			return err
		}
		if doc.LabelSize != "" && !knownLabelSize(doc.LabelSize) {
			return fmt.Errorf("this design uses an unsupported label size: %s", doc.LabelSize)
		}
		a.designDoc = doc
		a.designCanvas.SetDocument(doc)
		if doc.LabelSize != "" {
			a.sizeSelect.SetSelected(doc.LabelSize) // older files keep the current size
		}
		a.rebuildDesigner()
		return nil
	})
}

func (a *App) designerExportPNG() {
	a.saveFile("Export label as PNG", "label.png", []string{"png"}, func(w io.Writer) error {
		return png.Encode(w, label.Render(a.designDoc, a.labelSize))
	})
}

// designPropsHeight is the height of the tallest property strip: a text
// element's form beside the position and size form. It is measured from the
// same widgets refreshDesignerProps uses, so the reserve matches exactly.
func designPropsHeight() float32 {
	noop := func(float64) {}
	text := widget.NewForm(
		widget.NewFormItem("Text", container.NewBorder(nil, nil, nil,
			widget.NewButtonWithIcon("", iconResource('🏷'), nil), widget.NewEntry())),
		widget.NewFormItem("Font", widget.NewSelect(fonts.Names, nil)),
		widget.NewFormItem("Font size", valueSlider(widget.NewSlider(6, 72), "%.0f pt")),
		widget.NewFormItem("Align", widget.NewSelect([]string{label.AlignLeft}, nil)),
		widget.NewFormItem("", widget.NewCheck("Invert", nil)),
	)
	bounds := widget.NewForm(
		widget.NewFormItem("Element", widget.NewSelect(nil, nil)),
		widget.NewFormItem("X (px)", numberEntry(0, 0, 1, noop)),
		widget.NewFormItem("Y (px)", numberEntry(0, 0, 1, noop)),
		widget.NewFormItem("Width (px)", numberEntry(0, 0, 1, noop)),
		widget.NewFormItem("Height (px)", numberEntry(0, 0, 1, noop)),
	)
	return container.NewGridWithColumns(2, text, bounds).MinSize().Height
}

// refreshDesignerProps rebuilds the property strip for the selected element.
func (a *App) refreshDesignerProps() {
	sel := a.designCanvas.Selected()
	a.designTextEntry = nil
	if sel == nil {
		hint := widget.NewLabel("Select an element to edit")
		if len(a.designDoc.Elements) > 0 {
			a.designProps.Objects = []fyne.CanvasObject{
				container.NewBorder(nil, nil, hint, nil, a.elementSelector(nil)),
			}
			a.designProps.Refresh()
			return
		}
		a.designProps.Objects = []fyne.CanvasObject{hint}
		a.designProps.Refresh()
		return
	}
	var content fyne.CanvasObject
	switch el := sel.(type) {
	case *label.TextElement:
		entry := widget.NewEntry()
		entry.SetText(el.Text)
		entry.OnChanged = func(s string) { el.Text = s; a.designCanvas.Rebuild(); a.renderDesignPreview() }
		a.designTextEntry = entry
		fontSlider := widget.NewSlider(6, 72)
		fontSlider.Value = el.FontSize
		fontSlider.OnChanged = func(f float64) { el.FontSize = f; a.designCanvas.Rebuild(); a.renderDesignPreview() }
		inv := widget.NewCheck("Invert", func(b bool) { el.Invert = b; a.designCanvas.Rebuild(); a.renderDesignPreview() })
		inv.SetChecked(el.Invert)
		fontSel := widget.NewSelect(fonts.Names, nil)
		fontSel.SetSelected(fontOrDefault(el.FontName))
		fontSel.OnChanged = func(s string) { el.FontName = s; a.designCanvas.Rebuild(); a.renderDesignPreview() }
		alignSel := widget.NewSelect([]string{label.AlignLeft, label.AlignCenter, label.AlignRight}, nil)
		alignSel.SetSelected(alignOrDefault(el.Alignment))
		alignSel.OnChanged = func(s string) { el.Alignment = s; a.designCanvas.Rebuild(); a.renderDesignPreview() }
		content = widget.NewForm(
			widget.NewFormItem("Text", container.NewBorder(nil, nil, nil, a.emojiPickerButton(entry), entry)),
			widget.NewFormItem("Font", fontSel),
			widget.NewFormItem("Font size", valueSlider(fontSlider, "%.0f pt")),
			widget.NewFormItem("Align", alignSel),
			widget.NewFormItem("", inv),
		)
	case *label.BarcodeElement:
		data := widget.NewEntry()
		data.SetText(el.Data)
		data.OnChanged = func(s string) { el.Data = s; a.designCanvas.Rebuild(); a.renderDesignPreview() }
		kinds := widget.NewSelect([]string{"Aztec", "QR", "DataMatrix", "Code128"}, func(s string) {
			switch s {
			case "Aztec":
				el.Kind = label.Aztec
			case "QR":
				el.Kind = label.QR
			case "DataMatrix":
				el.Kind = label.DataMatrix
			case "Code128":
				el.Kind = label.Code128
			}
			a.designCanvas.Rebuild()
			a.renderDesignPreview()
		})
		kinds.SetSelected(barcodeKindName(el.Kind))
		content = widget.NewForm( // content first, as on every tab
			widget.NewFormItem("Data", data),
			widget.NewFormItem("Type", kinds),
		)
	case *label.ImageElement:
		thr := widget.NewSlider(0, 255)
		thr.Value = float64(el.Threshold)
		thr.OnChanged = func(f float64) { el.Threshold = uint8(f); a.designCanvas.Rebuild(); a.renderDesignPreview() }
		inv := widget.NewCheck("Invert", func(b bool) { el.Invert = b; a.designCanvas.Rebuild(); a.renderDesignPreview() })
		inv.SetChecked(el.Invert)
		content = widget.NewForm(
			widget.NewFormItem("Threshold", valueSlider(thr, "%.0f")),
			widget.NewFormItem("", inv),
		)
	case *label.ShapeElement:
		kinds := widget.NewSelect([]string{"Line", "Rectangle", "Filled rectangle"}, func(s string) {
			switch s {
			case "Line":
				el.Kind = label.Line
			case "Rectangle":
				el.Kind = label.Rectangle
			case "Filled rectangle":
				el.Kind = label.FilledRect
			}
			a.designCanvas.Rebuild()
			a.renderDesignPreview()
		})
		kinds.SetSelected(shapeKindName(el.Kind))
		content = widget.NewForm(widget.NewFormItem("Type", kinds))
	default:
		content = widget.NewLabel("No properties")
	}
	// Typed-in position and size (from 7DSMeliodas's fork), next to the
	// element's own properties.
	a.designProps.Objects = []fyne.CanvasObject{
		container.NewGridWithColumns(2, content, a.boundsForm(sel)),
	}
	a.designProps.Refresh()
}

// boundsForm edits an element's position and size in label pixels.
func (a *App) boundsForm(el label.Element) fyne.CanvasObject {
	field := func(value, min, max float64, set func(r *label.Rect, v float64)) *widget.Entry {
		return numberEntry(value, min, max, func(v float64) {
			r := el.Bounds()
			set(&r, v)
			el.SetBounds(r)
			a.designCanvas.Rebuild()
			a.renderDesignPreview()
		})
	}
	b := el.Bounds()
	return widget.NewForm(
		widget.NewFormItem("Element", a.elementSelector(el)),
		widget.NewFormItem("X (px)", field(b.X, -1000, 1000, func(r *label.Rect, v float64) { r.X = v })),
		widget.NewFormItem("Y (px)", field(b.Y, -1000, 1000, func(r *label.Rect, v float64) { r.Y = v })),
		widget.NewFormItem("Width (px)", field(b.W, 8, 1200, func(r *label.Rect, v float64) { r.W = v })),
		widget.NewFormItem("Height (px)", field(b.H, 8, 1200, func(r *label.Rect, v float64) { r.H = v })),
	)
}

// elementSelector lists all elements, so ones hidden under others can be
// selected (from 7DSMeliodas's fork). sel is preselected (nil for none).
func (a *App) elementSelector(sel label.Element) *widget.Select {
	els := a.designDoc.Elements
	options := make([]string, len(els))
	for i, el := range els {
		options[i] = fmt.Sprintf("%d · %s", i+1, label.Describe(el))
	}
	s := widget.NewSelect(options, nil)
	s.PlaceHolder = "Choose an element"
	for i, el := range els {
		if el == sel {
			s.SetSelected(options[i])
		}
	}
	s.OnChanged = func(_ string) {
		if i := s.SelectedIndex(); i >= 0 && i < len(els) {
			a.designCanvas.selectElement(els[i])
		}
	}
	return s
}

// numberEntry is a text field for a number in [min, max] (from
// 7DSMeliodas's fork). Incomplete or invalid input stays visible and is
// flagged, but is not applied.
func numberEntry(value, min, max float64, apply func(float64)) *widget.Entry {
	e := widget.NewEntry()
	e.SetText(strconv.FormatFloat(math.Round(value*10)/10, 'f', -1, 64))
	parse := func(s string) (float64, error) {
		v, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(s), ",", "."), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < min || v > max {
			return 0, fmt.Errorf("enter a number between %g and %g", min, max)
		}
		return v, nil
	}
	e.Validator = func(s string) error { _, err := parse(s); return err }
	e.OnChanged = func(s string) {
		if v, err := parse(s); err == nil {
			apply(v)
		}
	}
	return e
}

func knownLabelSize(name string) bool {
	for _, s := range tspl.AllSizes {
		if s.Name == name {
			return true
		}
	}
	return false
}

func fontOrDefault(name string) string {
	if name == "" {
		return fonts.Regular
	}
	return name
}

func alignOrDefault(a string) string {
	if a == label.AlignLeft || a == label.AlignRight {
		return a
	}
	return label.AlignCenter
}
func barcodeKindName(k label.BarcodeKind) string {
	switch k {
	case label.QR:
		return "QR"
	case label.DataMatrix:
		return "DataMatrix"
	case label.Code128:
		return "Code128"
	default:
		return "Aztec"
	}
}

func shapeKindName(k label.ShapeKind) string {
	switch k {
	case label.Line:
		return "Line"
	case label.Rectangle:
		return "Rectangle"
	default:
		return "Filled rectangle"
	}
}
