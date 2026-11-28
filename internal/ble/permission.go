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

// WaitForBLEPermission blocks while the system's Bluetooth permission prompt
// is unanswered, calling waiting once if it has to wait. It returns nil once
// access is allowed, or ErrBLEPermissionDenied. Scanning before the user
// answers would make the BLE library time out after 10 s, and it cannot
// retry after that.
func WaitForBLEPermission(waiting func()) error {
	notified := false
	for {
		switch bleAuthorization() {
		case BLEPermissionAllowed:
			return nil
		case BLEPermissionDenied, BLEPermissionRestricted:
			return ErrBLEPermissionDenied
		}
		if !notified {
			// Nothing has asked yet (the BLE library creates its Bluetooth
			// manager lazily), so show the macOS prompt now.
			requestPrompt()
			if waiting != nil {
				waiting()
			}
			notified = true
		}
		time.Sleep(250 * time.Millisecond)
	}
}
