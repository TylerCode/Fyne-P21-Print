//go:build !darwin

// Package selfspawn is only needed on macOS (see selfspawn_darwin.go).
package selfspawn

// Needed is false: other platforms have no per-app Bluetooth permission.
func Needed() bool { return false }

// Run is never called on other platforms.
func Run() (int, error) { return 0, nil }
