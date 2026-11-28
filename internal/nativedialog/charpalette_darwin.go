//go:build darwin

package nativedialog

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>
#import <objc/runtime.h>

// The Emoji & Symbols viewer opens next to the rectangle the text field's
// view reports from firstRectForCharacterRange:, which must be in screen
// coordinates. GLFW's view returns its own origin (0,0) instead, so the
// viewer opened in the corner of the primary display, often on another
// screen. paletteTarget is the text field's rectangle in the view, in points
// from the top left; the replacement method converts it to the screen.
static NSRect paletteTarget;
static BOOL paletteTargetSet;

static NSRect nelkoFirstRect(id self, SEL _cmd, NSRange range, NSRangePointer actual) {
	NSView *view = (NSView *)self;
	NSRect r = [view bounds];
	if (paletteTargetSet) {
		r = paletteTarget;
		if (![view isFlipped]) {
			r.origin.y = [view bounds].size.height - r.origin.y - r.size.height;
		}
	}
	NSWindow *win = [view window];
	if (win == nil) {
		return NSZeroRect;
	}
	return [win convertRectToScreen:[view convertRect:r toView:nil]];
}

static void installFirstRect(void) {
	static dispatch_once_t once;
	dispatch_once(&once, ^{
		Class c = NSClassFromString(@"GLFWContentView");
		SEL sel = @selector(firstRectForCharacterRange:actualRange:);
		Method m = c ? class_getInstanceMethod(c, sel) : NULL;
		if (m != NULL) {
			class_replaceMethod(c, sel, (IMP)nelkoFirstRect, method_getTypeEncoding(m));
		}
	});
}

// showCharacterPalette opens the system Emoji & Symbols viewer next to the
// given rectangle. Characters chosen there are inserted into the focused
// text field (GLFW's view implements NSTextInputClient).
static void showCharacterPalette(double x, double y, double w, double h) {
	dispatch_async(dispatch_get_main_queue(), ^{
		installFirstRect();
		paletteTarget = NSMakeRect(x, y, w, h);
		paletteTargetSet = YES;
		[NSApp orderFrontCharacterPalette:nil];
	});
}
*/
import "C"

// ShowCharacterPalette opens the macOS Emoji & Symbols viewer next to the
// text field at x, y (top left, in points within the window's content) of
// size w × h, and reports whether it is available. Focus the field first.
func ShowCharacterPalette(x, y, w, h float32) bool {
	C.showCharacterPalette(C.double(x), C.double(y), C.double(w), C.double(h))
	return true
}
