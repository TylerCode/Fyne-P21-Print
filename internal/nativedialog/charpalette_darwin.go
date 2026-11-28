//go:build darwin

package nativedialog

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>

// showCharacterPalette opens the system Emoji & Symbols viewer. Characters
// chosen there are inserted into the focused text field (GLFW's view
// implements NSTextInputClient).
static void showCharacterPalette(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		[NSApp orderFrontCharacterPalette:nil];
	});
}
*/
import "C"

// ShowCharacterPalette opens the macOS Emoji & Symbols viewer and reports
// whether it is available. Focus the target text field first.
func ShowCharacterPalette() bool {
	C.showCharacterPalette()
	return true
}
