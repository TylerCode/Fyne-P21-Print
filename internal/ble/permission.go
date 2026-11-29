package ble

import (
	"errors"
	"time"
)

// BLEPermission is the system's Bluetooth permission for this app (macOS
// CBManagerAuthorization values; other platforms always report allowed).
type BLEPermission int

const (
	BLEPermissionNotDetermined BLEPermission = iota // prompt not answered yet
	BLEPermissionRestricted
	BLEPermissionDenied
	BLEPermissionAllowed
)

// ErrBLEPermissionDenied means the user (or a policy) refused Bluetooth access.
var ErrBLEPermissionDenied = errors.New("Bluetooth access is not allowed for this app; allow it in System Settings > Privacy & Security > Bluetooth")

// promptGrace is how long macOS gets to report an already granted
// permission after the Bluetooth manager is created, before the user is
// told to answer a prompt.
const promptGrace = 3 * time.Second // measured: up to ~2 s after a rebuild

// WaitForBLEPermission blocks while the system's Bluetooth permission prompt
// is unanswered. It returns nil once access is allowed, or
// ErrBLEPermissionDenied. waiting is called once if the status is still
// undecided after promptGrace: the BLE library creates its Bluetooth manager
// lazily, and until one exists macOS reports "not decided" even when access
// was granted long ago. Usually that resolves at once; after an update
// macOS can take a few seconds to re-check, still without a prompt.
// Scanning before the user answers would make the BLE library time out.
func WaitForBLEPermission(waiting func()) error {
	requested, notified := false, false
	var since time.Time
	for {
		switch bleAuthorization() {
		case BLEPermissionAllowed:
			return nil
		case BLEPermissionDenied, BLEPermissionRestricted:
			return ErrBLEPermissionDenied
		}
		if !requested {
			// Nothing has asked yet: create a manager, which makes macOS
			// either confirm the permission or show the prompt.
			requestPrompt()
			requested, since = true, time.Now()
		} else if !notified && time.Since(since) >= promptGrace {
			if waiting != nil {
				waiting() // still undecided: a prompt is really showing
			}
			notified = true
		}
		time.Sleep(100 * time.Millisecond)
	}
}
