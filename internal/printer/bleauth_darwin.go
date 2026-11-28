//go:build darwin

package printer

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework CoreBluetooth -framework Foundation
#import <CoreBluetooth/CoreBluetooth.h>

// 0 not determined, 1 restricted, 2 denied, 3 allowed (CBManagerAuthorization).
static int bleAuthorization(void) {
	if (@available(macOS 10.15, *)) {
		return (int)[CBManager authorization];
	}
	return 3; // older macOS has no per-app Bluetooth permission
}
*/
import "C"

// bleAuthorization reads macOS's Bluetooth permission for this app without
// asking (the BLE library's adapter triggers the prompt when it is created).
func bleAuthorization() BLEPermission {
	return BLEPermission(C.bleAuthorization())
}
