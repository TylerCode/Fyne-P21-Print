package main

import (
	"bytes"
	"fmt"
	"image/png"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nelko-print/internal/imaging"
	"nelko-print/internal/label"
	"nelko-print/internal/library"
)

// prefLibrary stores the label library (named saved labels). Missing means
// first start: the library begins with library.Starters().
const prefLibrary = "library.v1"

func (a *App) loadLibrary() library.Library {
	prefs := a.fyneApp.Preferences()
	data := prefs.StringWithFallback(prefLibrary, "\x00")
	if data == "\x00" {
		l := library.Starters()
		a.saveLibrary(l)
		return l
	}
	l, _ := library.Parse(data) // corrupt data: start empty
	return l
}

func (a *App) saveLibrary(l library.Library) {
	if s, err := l.Marshal(); err == nil {
		a.fyneApp.Preferences().SetString(prefLibrary, s)
	}
}

func textLabelFromEntry(e textHistoryEntry) *library.TextLabel {
	return &library.TextLabel{
		Text: e.Text, Orientation: e.Orientation, FontName: e.FontName, FitText: e.FitText,
		FontSize: e.FontSize, Invert: e.Invert, WordBreakOnly: e.WordBreakOnly, PaddingMM: e.PaddingMM,
		Align: e.Align,
	}
}

func entryFromTextLabel(t *library.TextLabel, size string) textHistoryEntry {
	return textHistoryEntry{
		Text: t.Text, LabelSize: size, Orientation: t.Orientation, FontName: t.FontName, FitText: t.FitText,
		FontSize: t.FontSize, Invert: t.Invert, WordBreakOnly: t.WordBreakOnly, PaddingMM: t.PaddingMM,
		Align: t.Align,
	}
}

// currentLibraryItem is the label on the active tab as a library item, or
// an error if there is nothing to save (e.g. no image loaded).
func (a *App) currentLibraryItem(name string) (library.Item, error) {
	switch a.activeTab {
	case "Designer":
		doc := *a.designDoc
		doc.LabelSize = a.labelSize.Name
		data, err := label.MarshalDocument(&doc)
		if err != nil {
			return library.Item{}, err
		}
		return library.Item{Name: name, Kind: library.KindDesign, LabelSize: a.labelSize.Name, Design: data}, nil
	case "Text":
		e := a.currentTextEntry()
		return library.Item{Name: name, Kind: library.KindText, LabelSize: a.labelSize.Name, Text: textLabelFromEntry(e)}, nil
	case "Image":
		if a.loadedImg == nil {
			return library.Item{}, fmt.Errorf("load an image first")
		}
		// Store at label resolution: it prints at 1 bit per dot anyway,
		// and a photo would make the preferences file huge.
		src := imaging.ResizeToFit(a.imageTabSource(), a.labelSize.PixelW, a.labelSize.PixelH)
		il, err := library.NewImageLabel(src, a.threshold, a.invert)
		if err != nil {
			return library.Item{}, err
		}
		return library.Item{Name: name, Kind: library.KindImage, LabelSize: a.labelSize.Name, Image: il}, nil
	case "Cable":
		c := a.cable
		return library.Item{Name: name, Kind: library.KindCable, LabelSize: a.labelSize.Name, Cable: &library.CableLabel{
			Text: c.entry.Text, Flag: c.mode == imaging.CableFlag, DiameterMM: c.diameterMM, Invert: c.invert,
		}}, nil
	}
	return library.Item{}, fmt.Errorf("labels from the %s tab can't be saved", a.activeTab)
}

// openLibraryItem shows a saved label in its tab for editing or printing.
func (a *App) openLibraryItem(it library.Item) error {
	switch it.Kind {
	case library.KindDesign:
		doc, err := it.Document()
		if err != nil {
			return err
		}
		a.tabs.Select(a.tabItems["Designer"])
		a.designDoc = doc
		a.designCanvas.SetDocument(doc)
		a.sizeSelect.SetSelected(it.Size(a.labelSize).Name)
		a.rebuildDesigner()
	case library.KindText:
		if it.Text == nil {
			return fmt.Errorf("%q has no text settings", it.Name)
		}
		a.tabs.Select(a.tabItems["Text"])
		a.applyTextEntry(entryFromTextLabel(it.Text, it.Size(a.labelSize).Name))
	case library.KindImage:
		if it.Image == nil {
			return fmt.Errorf("%q has no image", it.Name)
		}
		img, err := png.Decode(bytes.NewReader(it.Image.PNG))
		if err != nil {
			return err
		}
		a.sizeSelect.SetSelected(it.Size(a.labelSize).Name)
		a.loadedImg = img
		a.applyImageSettings(it.Image.Threshold, it.Image.Invert)
		a.tabs.Select(a.tabItems["Image"]) // renders the loaded image
		a.refreshActivePreview()
	case library.KindCable:
		if it.Cable == nil {
			return fmt.Errorf("%q has no cable settings", it.Name)
		}
		a.sizeSelect.SetSelected(it.Size(a.labelSize).Name)
		a.tabs.Select(a.tabItems["Cable"])
		a.cable.apply(*it.Cable)
	default:
		return fmt.Errorf("%q has an unknown kind", it.Name)
	}
	a.statusLabel.SetText("Opened saved label: " + it.Name)
	return nil
}

func libraryDetail(it library.Item) string {
	return fmt.Sprintf("%s · %s · %s", it.KindName(), it.LabelSize, it.SavedAt.Local().Format("2 Jan 2006"))
}

// showLibrary opens the label library: save the current label under a
// name, or open, rename or delete a saved one. Names also work as
// templates on the command line (nelko-print --template NAME).
func (a *App) showLibrary() {
	lib := a.loadLibrary()
	selected := -1
	var d dialog.Dialog

	nameEntry := widget.NewEntry()
	nameEntry.SetPlaceHolder("Name for the current label")
	var lst *widget.List
	refresh := func() {
		a.saveLibrary(lib)
		lst.UnselectAll()
		selected = -1
		lst.Refresh()
	}
	lst = widget.NewList(
		func() int { return len(lib.Items) },
		func() fyne.CanvasObject {
			name := widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
			name.Truncation = fyne.TextTruncateEllipsis
			return container.NewVBox(name, widget.NewLabel(""))
		},
		func(i widget.ListItemID, o fyne.CanvasObject) {
			box := o.(*fyne.Container)
			box.Objects[0].(*widget.Label).SetText(lib.Items[i].Name)
			box.Objects[1].(*widget.Label).SetText(libraryDetail(lib.Items[i]))
		},
	)
	lst.OnSelected = func(i widget.ListItemID) {
		selected = i
		nameEntry.SetText(lib.Items[i].Name) // so Save replaces it
	}

	save := widget.NewButtonWithIcon("Save current label", theme.DocumentSaveIcon(), func() {
		name := strings.TrimSpace(nameEntry.Text)
		it, err := a.currentLibraryItem(name)
		if err == nil {
			err = lib.Put(it)
		}
		if err != nil {
			dialog.ShowError(err, a.window)
			return
		}
		refresh()
		a.statusLabel.SetText("Saved label: " + name)
	})
	open := widget.NewButtonWithIcon("Open", theme.FolderOpenIcon(), func() {
		if selected < 0 {
			return
		}
		it := lib.Items[selected]
		d.Hide()
		if err := a.openLibraryItem(it); err != nil {
			dialog.ShowError(err, a.window)
		}
	})
	open.Importance = widget.HighImportance
	rename := widget.NewButton("Rename", func() {
		if selected < 0 {
			return
		}
		old := lib.Items[selected].Name
		entry := widget.NewEntry()
		entry.SetText(old)
		dialog.ShowForm("Rename saved label", "Rename", "Cancel",
			[]*widget.FormItem{widget.NewFormItem("Name", entry)}, func(ok bool) {
				if !ok {
					return
				}
				if err := lib.Rename(old, entry.Text); err != nil {
					dialog.ShowError(err, a.window)
					return
				}
				refresh()
			}, a.window)
	})
	del := widget.NewButtonWithIcon("Delete", theme.DeleteIcon(), func() {
		if selected < 0 {
			return
		}
		name := lib.Items[selected].Name
		dialog.ShowConfirm("Delete saved label", fmt.Sprintf("Delete %q? This can't be undone.", name), func(ok bool) {
			if ok && lib.Delete(name) == nil {
				refresh()
			}
		}, a.window)
	})

	hint := widget.NewLabel("Saves the label on the current tab. Saved names work as templates on the command line: nelko-print --template NAME --text \"…\"")
	hint.Wrapping = fyne.TextWrapWord
	top := container.NewVBox(container.NewBorder(nil, nil, nil, save, nameEntry), hint)
	bottom := container.NewHBox(open, rename, del)
	d = dialog.NewCustom("Label library", "Close", container.NewBorder(top, bottom, nil, nil, lst), a.window)
	d.Resize(fyne.NewSize(560, 480))
	d.Show()
}
