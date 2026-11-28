package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"

	"nelko-print/internal/nativedialog"
)

// openFile asks for a file and passes its contents to read. On macOS it
// uses the native Open panel (Fyne's dialog makes macOS ask for access to
// Desktop, Documents, Downloads, ...); elsewhere Fyne's dialog. exts are
// extensions without the dot. Errors from read are shown to the user.
func (a *App) openFile(title string, exts []string, read func(r io.Reader) error) {
	if nativedialog.Supported {
		go func() { // the panel blocks; keep the UI event loop free
			path, ok := nativedialog.Open(title, exts)
			if !ok {
				return
			}
			// read updates the UI, so it runs on the main thread.
			fyne.Do(func() {
				f, err := os.Open(path)
				if err == nil {
					defer f.Close()
					err = read(f)
				}
				if err != nil {
					dialog.ShowError(err, a.window)
				}
			})
		}()
		return
	}
	fd := dialog.NewFileOpen(func(r fyne.URIReadCloser, err error) {
		if err != nil || r == nil {
			return
		}
		defer r.Close()
		if err := read(r); err != nil {
			dialog.ShowError(err, a.window)
		}
	}, a.window)
	fd.SetFilter(storage.NewExtensionFileFilter(dotted(exts)))
	fd.Show()
}

// saveFile asks where to save and lets write produce the contents; like
// openFile it uses the native panel on macOS.
func (a *App) saveFile(title, defaultName string, exts []string, write func(w io.Writer) error) {
	if nativedialog.Supported {
		// The native panel appends the extension itself ("label.nlbl.nlbl").
		name := strings.TrimSuffix(defaultName, filepath.Ext(defaultName))
		go func() {
			path, ok := nativedialog.Save(title, name, exts)
			if !ok {
				return
			}
			// write reads the label from the UI, so it runs on the main thread.
			fyne.Do(func() {
				f, err := os.Create(path)
				if err == nil {
					err = write(f)
					if cerr := f.Close(); err == nil {
						err = cerr
					}
				}
				if err != nil {
					dialog.ShowError(err, a.window)
				}
			})
		}()
		return
	}
	fd := dialog.NewFileSave(func(w fyne.URIWriteCloser, err error) {
		if err != nil || w == nil {
			return
		}
		defer w.Close()
		if err := write(w); err != nil {
			dialog.ShowError(err, a.window)
		}
	}, a.window)
	fd.SetFileName(defaultName)
	fd.Show()
}

func dotted(exts []string) []string {
	out := make([]string, len(exts))
	for i, e := range exts {
		out[i] = "." + strings.TrimPrefix(e, ".")
	}
	return out
}

// imageExts are the image formats the app can load.
var imageExts = []string{"png", "jpg", "jpeg", "gif", "bmp", "webp"}
