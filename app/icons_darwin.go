//go:build darwin

package main

// The system's own icon for an app, for apps whose icon lives only in an asset
// catalog (Assets.car), such as Calendar. NSWorkspace knows every icon Finder shows.

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework AppKit
#import <AppKit/AppKit.h>
#include <stdlib.h>
#include <string.h>

// The name Finder shows for a file, in the person's language.
static char *eb_display_name(const char *path) {
	@autoreleasepool {
		NSString *name = [[NSFileManager defaultManager] displayNameAtPath:[NSString stringWithUTF8String:path]];
		return name == nil ? NULL : strdup([name UTF8String]);
	}
}

static void *eb_icon_png(const char *path, int size, int *outLen) {
	*outLen = 0;
	@autoreleasepool {
		NSImage *icon = [[NSWorkspace sharedWorkspace] iconForFile:[NSString stringWithUTF8String:path]];
		if (icon == nil) return NULL;
		NSBitmapImageRep *rep = [[NSBitmapImageRep alloc] initWithBitmapDataPlanes:NULL
			pixelsWide:size pixelsHigh:size bitsPerSample:8 samplesPerPixel:4 hasAlpha:YES isPlanar:NO
			colorSpaceName:NSDeviceRGBColorSpace bytesPerRow:0 bitsPerPixel:0];
		if (rep == nil) return NULL;
		NSGraphicsContext *ctx = [NSGraphicsContext graphicsContextWithBitmapImageRep:rep];
		[NSGraphicsContext saveGraphicsState];
		[NSGraphicsContext setCurrentContext:ctx];
		[icon drawInRect:NSMakeRect(0, 0, size, size) fromRect:NSZeroRect operation:NSCompositingOperationCopy fraction:1.0];
		[NSGraphicsContext restoreGraphicsState];
		NSData *png = [rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
		if (png == nil || [png length] == 0) return NULL;
		void *buf = malloc([png length]);
		if (buf == NULL) return NULL;
		memcpy(buf, [png bytes], [png length]);
		*outLen = (int)[png length];
		return buf;
	}
}
*/
import "C"

import "unsafe"

func systemIcon(path string) ([]byte, bool) {
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	var n C.int
	buf := C.eb_icon_png(cpath, C.int(iconSize), &n)
	if buf == nil || n == 0 {
		return nil, false
	}
	defer C.free(buf)
	return C.GoBytes(buf, n), true
}

// displayName is the name Finder shows for a file, "" when there is none.
func displayName(path string) string {
	p := C.CString(path)
	defer C.free(unsafe.Pointer(p))
	name := C.eb_display_name(p)
	if name == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(name))
	return C.GoString(name)
}
