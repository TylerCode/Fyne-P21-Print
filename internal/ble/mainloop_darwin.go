//go:build darwin

package ble

/*
#cgo LDFLAGS: -framework CoreFoundation
#include <CoreFoundation/CoreFoundation.h>
*/
import "C"

import (
	"os"
	"runtime"
)

// RunWithMainLoop runs fn while the main thread runs the macOS event loop,
// then exits the process with fn's result. CoreBluetooth delivers its events
// (power state, permission, scan results) through the main queue, which only
// runs inside an event loop: the app has one, but command-line mode must
// start it, or Bluetooth waits forever. Call it from the main goroutine
// (which Fyne locks to the main thread). It does not return.
func RunWithMainLoop(fn func() int) {
	runtime.LockOSThread()
	go func() { os.Exit(fn()) }()
	C.CFRunLoopRun() // also drains the main dispatch queue
	os.Exit(1)       // not reached: CFRunLoopRun only returns if stopped
}
