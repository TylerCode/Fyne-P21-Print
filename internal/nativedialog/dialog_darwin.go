//go:build darwin

// Package nativedialog shows the system's own Open and Save panels on macOS.
// Fyne 2.4's file dialog lists Desktop, Documents, Downloads and other
// protected folders for its sidebar, which makes macOS ask for permission
// to each of them; a file chosen in the native panel needs no permission.
package nativedialog

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework UniformTypeIdentifiers
#import <Cocoa/Cocoa.h>
#import <UniformTypeIdentifiers/UniformTypeIdentifiers.h>
#include <pthread.h>
#include <stdlib.h>
#include <string.h>

// runPanel shows a modal NSSavePanel (save=1) or NSOpenPanel (save=0) on the
// main thread and returns the chosen path (malloc'd) or NULL if cancelled.
// exts is a comma-separated list of file extensions, or empty for any file.
static char *runPanel(int save, const char *title, const char *name, const char *exts) {
	__block char *result = NULL;
	NSString *nsTitle = [NSString stringWithUTF8String:title];
	NSString *nsName = [NSString stringWithUTF8String:name];
	NSString *nsExts = [NSString stringWithUTF8String:exts];
	void (^show)(void) = ^{
		@autoreleasepool {
			NSSavePanel *panel = save ? [NSSavePanel savePanel] : [NSOpenPanel openPanel];
			panel.title = nsTitle;
			panel.message = nsTitle;
			if (!save) {
				NSOpenPanel *open = (NSOpenPanel *)panel;
				open.canChooseFiles = YES;
				open.canChooseDirectories = NO;
				open.allowsMultipleSelection = NO;
			}
			if (save && nsName.length > 0) {
				panel.nameFieldStringValue = nsName;
			}
			if (nsExts.length > 0) {
				NSMutableArray<UTType *> *types = [NSMutableArray array];
				for (NSString *ext in [nsExts componentsSeparatedByString:@","]) {
					UTType *t = [UTType typeWithFilenameExtension:ext];
					if (t != nil) {
						[types addObject:t];
					}
				}
				if (types.count > 0) {
					panel.allowedContentTypes = types;
				}
			}
			[NSApp activateIgnoringOtherApps:YES];
			if ([panel runModal] == NSModalResponseOK) {
				NSURL *url = save ? panel.URL : ((NSOpenPanel *)panel).URLs.firstObject;
				if (url != nil) {
					result = strdup(url.path.UTF8String);
				}
			}
		}
	};
	if (pthread_main_np()) {
		show();
	} else {
		dispatch_sync(dispatch_get_main_queue(), show);
	}
	return result;
}
*/
import "C"

import (
	"strings"
	"unsafe"
)

// Supported reports whether native panels are available on this platform.
const Supported = true

func run(save bool, title, name string, exts []string) (string, bool) {
	cTitle, cName, cExts := C.CString(title), C.CString(name), C.CString(strings.Join(exts, ","))
	defer C.free(unsafe.Pointer(cTitle))
	defer C.free(unsafe.Pointer(cName))
	defer C.free(unsafe.Pointer(cExts))
	s := 0
	if save {
		s = 1
	}
	p := C.runPanel(C.int(s), cTitle, cName, cExts)
	if p == nil {
		return "", false
	}
	defer C.free(unsafe.Pointer(p))
	return C.GoString(p), true
}

// Save asks where to save a file. exts are extensions without dots (the
// first is used for the suggested name's type). ok is false if cancelled.
// Blocks until the panel closes; call it off the UI event goroutine.
func Save(title, defaultName string, exts []string) (path string, ok bool) {
	return run(true, title, defaultName, exts)
}

// Open asks for a file to open, limited to exts (empty = any file).
func Open(title string, exts []string) (path string, ok bool) {
	return run(false, title, "", exts)
}
