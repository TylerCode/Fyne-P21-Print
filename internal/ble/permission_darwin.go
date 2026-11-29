//go:build darwin

package ble

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework CoreBluetooth -framework Foundation
#import <CoreBluetooth/CoreBluetooth.h>
#include <stdlib.h>
#include <string.h>

// 0 not determined, 1 restricted, 2 denied, 3 allowed (CBManagerAuthorization).
static int bleAuthorization(void) {
	if (@available(macOS 10.15, *)) {
		return (int)[CBManager authorization];
	}
	return 3; // older macOS has no per-app Bluetooth permission
}

// requestBLEPermission creates a Bluetooth manager, which makes macOS show
// the permission prompt if the permission is undecided.
static void requestBLEPermission(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		static CBCentralManager *probe;
		probe = [[CBCentralManager alloc] initWithDelegate:nil queue:nil];
	});
}

// bundleID returns this app's bundle identifier ("" when not a bundle).
static const char *bundleID(void) {
	NSString *s = [[NSBundle mainBundle] bundleIdentifier];
	return s ? strdup(s.UTF8String) : strdup("");
}
*/
import "C"

import (
	"fmt"
	"os/exec"
	"unsafe"
)

// bleAuthorization reads macOS's Bluetooth permission for this app without
// asking (the BLE library's adapter triggers the prompt when it is created).
func bleAuthorization() BLEPermission {
	return BLEPermission(C.bleAuthorization())
}

// requestPrompt makes macOS show the Bluetooth permission prompt if the
// permission is undecided.
func requestPrompt() { C.requestBLEPermission() }

// AskBLEPermissionAgain resets this app's Bluetooth permission to
// "not decided" (tccutil only touches this app's own entry) and shows the
// macOS prompt again. Use WaitForBLEPermission afterwards for the answer.
// tccutil is called by its full path so a PATH entry cannot replace it.
func AskBLEPermissionAgain() error {
	cid := C.bundleID()
	id := C.GoString(cid)
	C.free(unsafe.Pointer(cid))
	if id == "" {
		return fmt.Errorf("not running as an app bundle")
	}
	if out, err := exec.Command("/usr/bin/tccutil", "reset", "BluetoothAlways", id).CombinedOutput(); err != nil {
		return fmt.Errorf("could not reset the Bluetooth permission: %v: %s", err, out)
	}
	C.requestBLEPermission()
	return nil
}

// BLEPrivacySettingsURL opens System Settings at the Bluetooth privacy list.
const BLEPrivacySettingsURL = "x-apple.systempreferences:com.apple.preference.security?Privacy_Bluetooth"
