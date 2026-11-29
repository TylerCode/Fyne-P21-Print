//go:build !darwin

package ble

import "os"

// RunWithMainLoop runs fn and exits with its result; only macOS needs an
// event loop for Bluetooth.
func RunWithMainLoop(fn func() int) {
	os.Exit(fn())
}
