//go:build !darwin

// Package nativedialog shows the system's own Open and Save panels; only
// implemented on macOS. Elsewhere callers use Fyne's dialog.
package nativedialog

// Supported reports whether native panels are available on this platform.
const Supported = false

// Save is not available on this platform.
func Save(title, defaultName string, exts []string) (string, bool) { return "", false }

// Open is not available on this platform.
func Open(title string, exts []string) (string, bool) { return "", false }

// ShowCharacterPalette is only available on macOS.
func ShowCharacterPalette(x, y, w, h float32) bool { return false }
