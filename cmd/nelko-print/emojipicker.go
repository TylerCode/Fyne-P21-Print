package main

import (
	"bytes"
	"image"
	"image/png"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"

	"nelko-print/internal/fonts"
	"nelko-print/internal/nativedialog"
)

// labelIcons are emoji picked for typical labels: rooms, tools, storage,
// power and status. All are single characters that Noto Emoji has.
var labelIcons = []rune{
	'🏠', '🍳', '🛁', '🛏', '🚗', '🌱', '🎁', '🏷',
	'🔧', '🔨', '🪛', '🔩', '🧰', '✂', '📎', '🖊',
	'📦', '🗑', '🧊', '❄', '🔥', '💧', '⚡', '🔌',
	'🔋', '💡', '⚠', '✅', '❌', '⭐', '❤', '📅',
}

var (
	iconResMu sync.Mutex
	iconRes   = map[rune]fyne.Resource{}
)

// iconResource draws an emoji with the label emoji font in the theme's
// text colour. Fyne's own UI font has no emoji, so a plain text button
// would show an empty box.
func iconResource(r rune) fyne.Resource {
	iconResMu.Lock()
	defer iconResMu.Unlock()
	if res, ok := iconRes[r]; ok {
		return res
	}
	const px = 64
	img := image.NewNRGBA(image.Rect(0, 0, px, px))
	if face, err := fonts.Face(fonts.Regular, 34, 144); err == nil {
		defer face.Close()
		d := font.Drawer{Dst: img, Src: image.NewUniform(theme.Color(theme.ColorNameForeground)), Face: face}
		b, adv := font.BoundString(face, string(r))
		x := (fixed.I(px) - adv) / 2
		y := (fixed.I(px)-(b.Max.Y-b.Min.Y))/2 - b.Min.Y
		d.Dot = fixed.Point26_6{X: x, Y: y}
		d.DrawString(string(r))
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	res := fyne.NewStaticResource("icon-"+string(r)+".png", buf.Bytes())
	iconRes[r] = res
	return res
}

// showCharacterPalette opens the macOS Emoji & Symbols viewer next to near
// (the text field it types into), or next to the window if near is nil.
func (a *App) showCharacterPalette(near fyne.CanvasObject) {
	var pos fyne.Position
	size := a.window.Canvas().Size()
	if near != nil {
		pos = fyne.CurrentApp().Driver().AbsolutePositionForObject(near)
		size = near.Size()
	}
	s := a.window.Canvas().Scale() // Fyne units times this are macOS points
	nativedialog.ShowCharacterPalette(pos.X*s, pos.Y*s, size.Width*s, size.Height*s)
}

// emojiPickerButton returns a button for inserting emoji into entry. On
// macOS it opens the system Emoji & Symbols viewer (all emoji, with search);
// elsewhere a grid of labelIcons. Either way the emoji goes in at the cursor.
func (a *App) emojiPickerButton(entry *widget.Entry) *widget.Button {
	var btn *widget.Button
	btn = widget.NewButtonWithIcon("", iconResource('🏷'), func() {
		if nativedialog.Supported {
			a.window.Canvas().Focus(entry)
			a.showCharacterPalette(entry)
			return
		}
		var pop *widget.PopUp
		grid := container.NewGridWithColumns(8)
		for _, r := range labelIcons {
			r := r
			b := widget.NewButtonWithIcon("", iconResource(r), func() {
				pop.Hide()
				entry.TypedRune(r) // inserts at the cursor, fires OnChanged
				a.window.Canvas().Focus(entry)
			})
			b.Importance = widget.LowImportance
			grid.Add(b)
		}
		pop = widget.NewPopUp(container.NewPadded(grid), a.window.Canvas())
		// Open below the button, kept inside the window.
		pos := fyne.CurrentApp().Driver().AbsolutePositionForObject(btn).Add(fyne.NewPos(0, btn.Size().Height))
		if win := a.window.Canvas().Size(); pos.X+pop.MinSize().Width > win.Width {
			pos.X = win.Width - pop.MinSize().Width
		}
		pop.ShowAtPosition(pos)
	})
	return btn
}
