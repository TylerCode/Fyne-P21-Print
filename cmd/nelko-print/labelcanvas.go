package main

import (
	"fmt"
	"image"
	"image/color"
	"math"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"

	"nelko-print/internal/label"
	"nelko-print/internal/tspl"
)

// Margins around the label inside the canvas: the label is drawn at
// (canvasPadX, canvasPadTop), leaving room for the caption above it.
const (
	canvasPadX     = 20.0
	canvasPadTop   = 30.0
	canvasMarginW  = 2 * canvasPadX      // total horizontal margin
	canvasMarginH  = canvasPadTop + 20.0 // total vertical margin
	canvasMinW     = 260.0               // smallest label width shown
	canvasMaxScale = 6.0
)

type labelCanvas struct {
	widget.BaseWidget
	doc      *label.Document
	size     tspl.LabelSize
	scale    float64
	selected label.Element
	onChange func()
	objects  *fyne.Container

	// Built by Rebuild; while dragging, these are moved in place instead
	// of rebuilding everything on every mouse movement.
	widgets map[label.Element]*draggableImage
	border  *canvas.Rectangle
	resizeH *draggableHandle
	rotateH *draggableHandle
}

func newLabelCanvas(doc *label.Document, size tspl.LabelSize, onChange func()) *labelCanvas {
	c := &labelCanvas{doc: doc, size: size, onChange: onChange}
	c.setScale()
	c.objects = container.NewWithoutLayout()
	c.ExtendBaseWidget(c)
	c.Rebuild()
	return c
}

// setScale fits the label into the canvas's current size, so the Designer
// never needs scrollbars. Before the first layout it uses the minimum scale.
func (c *labelCanvas) setScale() {
	s := c.Size()
	scale := c.minScale()
	if s.Width > 0 && s.Height > 0 {
		fitW := (float64(s.Width) - canvasMarginW) / float64(c.size.PixelH)
		fitH := (float64(s.Height) - canvasMarginH) / float64(c.size.PixelW)
		scale = math.Min(fitW, fitH)
	}
	c.scale = math.Max(c.minScale(), math.Min(scale, canvasMaxScale))
}

// minScale keeps the label at least canvasMinW points wide, but never
// larger than actual pixel size requires.
func (c *labelCanvas) minScale() float64 {
	return math.Min(1, canvasMinW/float64(c.size.PixelH))
}

// Resize rescales the label to fill the new space.
func (c *labelCanvas) Resize(s fyne.Size) {
	if s == c.Size() {
		return
	}
	c.BaseWidget.Resize(s)
	c.setScale()
	c.Rebuild()
}

func (c *labelCanvas) SetSize(size tspl.LabelSize) {
	c.size = size
	c.setScale()
	c.Rebuild()
	c.fire()
}

func (c *labelCanvas) Selected() label.Element { return c.selected }

// SetDocument replaces the document (e.g. after loading from disk).
func (c *labelCanvas) SetDocument(doc *label.Document) {
	c.doc = doc
	c.selected = nil
	c.Rebuild()
}

func (c *labelCanvas) Add(el label.Element) {
	// place at landscape center
	b := el.Bounds()
	b.X = float64(c.size.PixelH)/2 - b.W/2
	b.Y = float64(c.size.PixelW)/2 - b.H/2
	el.SetBounds(b)
	c.doc.Elements = append(c.doc.Elements, el)
	c.selected = el
	c.Rebuild()
	c.fire()
}

// DuplicateSelected adds a copy of the selected element, offset slightly so
// it is visible, and selects it (from 7DSMeliodas's fork, for all types).
func (c *labelCanvas) DuplicateSelected() {
	if c.selected == nil {
		return
	}
	el := label.Clone(c.selected)
	if el == nil {
		return
	}
	b := el.Bounds()
	b.X += 8
	b.Y += 8
	el.SetBounds(b)
	c.doc.Elements = append(c.doc.Elements, el)
	c.selected = el
	c.Rebuild()
	c.fire()
}

func (c *labelCanvas) DeleteSelected() {
	if c.selected == nil {
		return
	}
	for i, e := range c.doc.Elements {
		if e == c.selected {
			c.doc.Elements = append(c.doc.Elements[:i], c.doc.Elements[i+1:]...)
			break
		}
	}
	c.selected = nil
	c.Rebuild()
	c.fire()
}

// unfocus takes keyboard focus away from text fields (e.g. the property
// strip), so Delete/Backspace reach the window and delete the selection.
func (c *labelCanvas) unfocus() {
	if cv := fyne.CurrentApp().Driver().CanvasForObject(c); cv != nil {
		cv.Unfocus()
	}
}

func (c *labelCanvas) selectElement(el label.Element) {
	c.unfocus()
	if c.selected == el {
		return
	}
	c.selected = el
	c.Rebuild()
	c.fire()
}

func (c *labelCanvas) fire() {
	if c.onChange != nil {
		c.onChange()
	}
}

// Rebuild lays out backdrop, label area, element images, and selection handles.
func (c *labelCanvas) Rebuild() {
	objs := []fyne.CanvasObject{}

	labW := float32(float64(c.size.PixelH) * c.scale)
	labH := float32(float64(c.size.PixelW) * c.scale)

	backdrop := canvas.NewRectangle(color.NRGBA{0xDD, 0xDD, 0xDD, 0xFF})
	backdrop.Resize(fyne.NewSize(
		float32(math.Max(float64(labW)+canvasMarginW, float64(c.Size().Width))),
		float32(math.Max(float64(labH)+canvasMarginH, float64(c.Size().Height)))))
	backdrop.Move(fyne.NewPos(0, 0))
	objs = append(objs, backdrop)

	labelRect := canvas.NewRectangle(color.White)
	labelRect.StrokeColor = color.NRGBA{0x33, 0x33, 0x33, 0xFF}
	labelRect.StrokeWidth = 1
	labelRect.Resize(fyne.NewSize(labW, labH))
	labelRect.Move(fyne.NewPos(canvasPadX, canvasPadTop))
	objs = append(objs, labelRect)

	caption := canvas.NewText(fmt.Sprintf("%s  (%d x %d px)", c.size.Name, c.size.PixelH, c.size.PixelW), color.Black)
	caption.TextSize = 11
	caption.Move(fyne.NewPos(canvasPadX, 8))
	objs = append(objs, caption)

	c.widgets = make(map[label.Element]*draggableImage, len(c.doc.Elements))
	for _, el := range c.doc.Elements {
		ci := canvas.NewImageFromImage(nil)
		ci.FillMode = canvas.ImageFillStretch
		di := newDraggableImage(c, el, ci)
		c.widgets[el] = di
		c.renderWidget(el)
		objs = append(objs, di)
	}

	c.border, c.resizeH, c.rotateH = nil, nil, nil
	if c.selected != nil {
		objs = append(objs, c.selectionOverlay()...)
	}

	c.objects.Objects = objs
	c.objects.Refresh()
}

func (c *labelCanvas) selectionOverlay() []fyne.CanvasObject {
	c.border = canvas.NewRectangle(color.Transparent)
	c.border.StrokeColor = color.NRGBA{0x00, 0x77, 0xCC, 0xFF}
	c.border.StrokeWidth = 1
	c.resizeH = newDraggableHandle(c, handleResize, color.NRGBA{0x00, 0x77, 0xCC, 0xFF})
	c.resizeH.Resize(fyne.NewSize(12, 12))
	c.rotateH = newDraggableHandle(c, handleRotate, color.NRGBA{0xCC, 0x55, 0x00, 0xFF})
	c.rotateH.Resize(fyne.NewSize(12, 12))
	c.layoutOverlay()
	return []fyne.CanvasObject{c.border, c.resizeH, c.rotateH}
}

// layoutOverlay positions the selection border and handles on the
// selected element's box.
func (c *labelCanvas) layoutOverlay() {
	if c.selected == nil || c.border == nil {
		return
	}
	b := c.selected.Bounds()
	x := canvasPadX + float32(b.X*c.scale)
	y := canvasPadTop + float32(b.Y*c.scale)
	w := float32(b.W * c.scale)
	h := float32(b.H * c.scale)
	c.border.Resize(fyne.NewSize(w, h))
	c.border.Move(fyne.NewPos(x, y))
	c.resizeH.Move(fyne.NewPos(x+w-6, y+h-6))
	c.rotateH.Move(fyne.NewPos(x+w/2-6, y-18))
	canvas.Refresh(c.border)
}

// renderWidget redraws one element's image (after a resize or rotation)
// and places it.
func (c *labelCanvas) renderWidget(el label.Element) {
	di := c.widgets[el]
	if di == nil {
		return
	}
	img, x, y := label.Place(el, c.scale)
	di.img.Image = img
	di.img.Refresh()
	di.Resize(fyne.NewSize(float32(img.Bounds().Dx()), float32(img.Bounds().Dy())))
	di.Move(fyne.NewPos(canvasPadX+float32(x), canvasPadTop+float32(y)))
}

// moveWidget places an element's existing image after a move; its image
// is unchanged, so nothing is redrawn.
func (c *labelCanvas) moveWidget(el label.Element) {
	di := c.widgets[el]
	if di == nil {
		return
	}
	b := el.Bounds()
	sz := di.Size()
	x := float32((b.X+b.W/2)*c.scale) - sz.Width/2
	y := float32((b.Y+b.H/2)*c.scale) - sz.Height/2
	di.Move(fyne.NewPos(canvasPadX+x, canvasPadTop+y))
	canvas.Refresh(di)
}

// endDrag does the full update once a drag finishes: canvas, preview,
// property strip and the remembered design.
func (c *labelCanvas) endDrag() {
	c.Rebuild()
	c.fire()
}

func (c *labelCanvas) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(c.objects)
}

// MinSize is the label at its minimum scale, so the surrounding layout can
// shrink the canvas instead of overflowing; Resize scales it back up.
func (c *labelCanvas) MinSize() fyne.Size {
	s := c.minScale()
	labW := float32(float64(c.size.PixelH) * s)
	labH := float32(float64(c.size.PixelW) * s)
	return fyne.NewSize(labW+canvasMarginW, labH+canvasMarginH)
}

// Tapped on empty canvas deselects.
func (c *labelCanvas) Tapped(_ *fyne.PointEvent) {
	c.unfocus()
	if c.selected == nil {
		return
	}
	c.selected = nil
	c.Rebuild()
	c.fire()
}

var _ fyne.Tappable = (*labelCanvas)(nil)
var _ desktop.Mouseable = (*labelCanvas)(nil)

func (c *labelCanvas) MouseDown(_ *desktop.MouseEvent) {}
func (c *labelCanvas) MouseUp(_ *desktop.MouseEvent)   {}

// draggableImage wraps an element's canvas.Image to handle select + move.
type draggableImage struct {
	widget.BaseWidget
	c   *labelCanvas
	el  label.Element
	img *canvas.Image
}

func newDraggableImage(c *labelCanvas, el label.Element, img *canvas.Image) *draggableImage {
	d := &draggableImage{c: c, el: el, img: img}
	d.ExtendBaseWidget(d)
	return d
}

func (d *draggableImage) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(d.img)
}
func (d *draggableImage) Tapped(_ *fyne.PointEvent) { d.c.selectElement(d.el) }
func (d *draggableImage) Dragged(e *fyne.DragEvent) {
	d.c.selectElement(d.el)
	b := d.el.Bounds()
	b.X += float64(e.Dragged.DX) / d.c.scale
	b.Y += float64(e.Dragged.DY) / d.c.scale
	d.el.SetBounds(b)
	d.c.moveWidget(d.el) // cheap: the full update waits for DragEnd
	d.c.layoutOverlay()
}
func (d *draggableImage) DragEnd() { d.c.endDrag() }

var _ fyne.Tappable = (*draggableImage)(nil)
var _ fyne.Draggable = (*draggableImage)(nil)

type handleKind int

const (
	handleResize handleKind = iota
	handleRotate
)

// draggableHandle is a small square/circle handle for resize/rotate.
type draggableHandle struct {
	widget.BaseWidget
	c    *labelCanvas
	kind handleKind
	col  color.Color

	// free is the size the resize drag has reached without the Shift
	// constraint, so letting go of Shift mid-drag resizes freely again.
	free     label.Rect
	dragging bool
}

func newDraggableHandle(c *labelCanvas, kind handleKind, col color.Color) *draggableHandle {
	h := &draggableHandle{c: c, kind: kind, col: col}
	h.ExtendBaseWidget(h)
	return h
}

func (h *draggableHandle) CreateRenderer() fyne.WidgetRenderer {
	if h.kind == handleRotate {
		circle := canvas.NewCircle(h.col)
		return widget.NewSimpleRenderer(circle)
	}
	rect := canvas.NewRectangle(h.col)
	return widget.NewSimpleRenderer(rect)
}

func (h *draggableHandle) Dragged(e *fyne.DragEvent) {
	el := h.c.selected
	if el == nil {
		return
	}
	b := el.Bounds()
	if h.kind == handleResize {
		if !h.dragging {
			h.free, h.dragging = b, true
		}
		h.free.W += float64(e.Dragged.DX) / h.c.scale
		h.free.H += float64(e.Dragged.DY) / h.c.scale
		b.W, b.H = h.free.W, h.free.H
		if img, ok := el.(*label.ImageElement); ok && shiftHeld() {
			b.W, b.H = keepAspect(b.W, b.H, img.Src.Bounds().Size())
		}
		if b.W < 8 {
			b.W = 8
		}
		if b.H < 8 {
			b.H = 8
		}
		el.SetBounds(b)
	} else {
		// rotate: angle from element center to current pointer
		cx := canvasPadX + float32((b.X+b.W/2)*h.c.scale)
		cy := canvasPadTop + float32((b.Y+b.H/2)*h.c.scale)
		px := h.Position().X + e.Position.X
		py := h.Position().Y + e.Position.Y
		ang := label.SnapAngle(int(degAtan2(float64(py-cy), float64(px-cx))) + 90)
		if ang == el.Angle() {
			return // same 45° step: nothing to redraw
		}
		el.SetAngle(ang)
	}
	// Redraw only this element; the full update waits for DragEnd.
	h.c.renderWidget(el)
	h.c.layoutOverlay()
}
func (h *draggableHandle) DragEnd() {
	h.dragging = false
	h.c.endDrag()
}

// shiftHeld reports whether a Shift key is down right now.
func shiftHeld() bool {
	d, ok := fyne.CurrentApp().Driver().(desktop.Driver)
	return ok && d.CurrentKeyModifiers()&fyne.KeyModifierShift != 0
}

// keepAspect is the size with the shape of src that the pointer would
// reach: the larger of the two scales, so the box follows whichever side
// the drag has moved further.
func keepAspect(w, h float64, src image.Point) (float64, float64) {
	if src.X <= 0 || src.Y <= 0 {
		return w, h
	}
	s := max(w/float64(src.X), h/float64(src.Y))
	return s * float64(src.X), s * float64(src.Y)
}

var _ fyne.Draggable = (*draggableHandle)(nil)

func degAtan2(y, x float64) float64 { return math.Atan2(y, x) * 180 / math.Pi }
