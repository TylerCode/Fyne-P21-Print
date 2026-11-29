package main

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"

	"nelko-print/internal/nativedialog"
)

// buildEditMenu returns a standard Edit menu. On macOS it also has
// "Emoji & Symbols" (Ctrl+Cmd+Space): AppKit only adds that item itself to
// Edit menus built from its standard actions, which Fyne's menus are not.
func (a *App) buildEditMenu() *fyne.Menu {
	// send passes a shortcut to the focused widget (e.g. a text field).
	send := func(s fyne.Shortcut) func() {
		return func() {
			if f, ok := a.window.Canvas().Focused().(fyne.Shortcutable); ok {
				f.TypedShortcut(s)
			}
		}
	}
	clip := a.window.Clipboard()
	item := func(label string, s fyne.Shortcut, key fyne.KeyName) *fyne.MenuItem {
		it := fyne.NewMenuItem(label, send(s))
		it.Shortcut = &desktop.CustomShortcut{KeyName: key, Modifier: fyne.KeyModifierShortcutDefault}
		return it
	}
	menu := fyne.NewMenu("Edit",
		item("Cut", &fyne.ShortcutCut{Clipboard: clip}, fyne.KeyX),
		item("Copy", &fyne.ShortcutCopy{Clipboard: clip}, fyne.KeyC),
		item("Paste", &fyne.ShortcutPaste{Clipboard: clip}, fyne.KeyV),
		item("Select All", &fyne.ShortcutSelectAll{}, fyne.KeyA),
	)
	if nativedialog.Supported {
		// Opens the system viewer; the emoji goes into the focused field.
		emoji := fyne.NewMenuItem("Emoji & Symbols", func() {
			var near fyne.CanvasObject
			if f, ok := a.window.Canvas().Focused().(fyne.CanvasObject); ok {
				near = f
			}
			a.showCharacterPalette(near)
		})
		emoji.Shortcut = &desktop.CustomShortcut{KeyName: fyne.KeySpace, Modifier: fyne.KeyModifierControl | fyne.KeyModifierSuper}
		menu.Items = append(menu.Items, fyne.NewMenuItemSeparator(), emoji)
	}
	return menu
}
