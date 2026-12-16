package main

/*
#cgo LDFLAGS: -framework Cocoa -framework CoreGraphics
#import <Cocoa/Cocoa.h>

typedef struct { int x, y, w, h; } frame;

static frame flipped(NSRect r) {
	CGFloat top = NSMaxY(NSScreen.screens.firstObject.frame);
	return (frame){ r.origin.x, top - NSMaxY(r), r.size.width, r.size.height };
}

// The app's own window, not the menu bar's.
static NSWindow *ownWindow(void) {
	for (NSWindow *w in NSApp.windows) if (w.isVisible && w.canBecomeMainWindow) return w;
	return nil;
}

// settingsWindow finds System Settings' window on the screen. Its place needs no permission.
static int settingsWindow(frame *found) {
	NSRunningApplication *app = [NSRunningApplication runningApplicationsWithBundleIdentifier:@"com.apple.systempreferences"].firstObject;
	if (!app) return 0;
	NSArray *all = CFBridgingRelease(CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements, kCGNullWindowID));
	for (NSDictionary *w in all) {
		CGRect r;
		if ([w[(id)kCGWindowOwnerPID] intValue] != app.processIdentifier || [w[(id)kCGWindowLayer] intValue] != 0) continue;
		if (!CGRectMakeWithDictionaryRepresentation((CFDictionaryRef)w[(id)kCGWindowBounds], &r) || r.size.width < 400) continue;
		*found = (frame){ r.origin.x, r.origin.y, r.size.width, r.size.height };
		return 1;
	}
	return 0;
}

// quitSettings asks System Settings to quit, as Cmd+Q does, and gives its process.
static int quitSettings(void) {
	NSRunningApplication *app = [NSRunningApplication runningApplicationsWithBundleIdentifier:@"com.apple.systempreferences"].firstObject;
	if (!app) return 0;
	int pid = app.processIdentifier;
	return [app terminate] ? pid : 0;
}

// around gives the app's own window and the part of the screen that windows may use,
// where the other window is.
static int around(frame other, frame *own, frame *screen, int *minWidth) {
	__block int ok = 0;
	dispatch_sync(dispatch_get_main_queue(), ^{
		NSWindow *w = ownWindow();
		if (!w || (w.styleMask & NSWindowStyleMaskFullScreen)) return;
		for (NSScreen *s in NSScreen.screens) {
			frame f = flipped(s.frame);
			int x = other.x + other.w / 2, y = other.y + other.h / 2;
			if (x < f.x || x >= f.x + f.w || y < f.y || y >= f.y + f.h) continue;
			*own = flipped(w.frame);
			*screen = flipped(s.visibleFrame);
			*minWidth = w.minSize.width;
			ok = 1;
		}
	});
	return ok;
}

// place moves the window and shows it above the other one, which stays the active one.
static void place(frame to) {
	dispatch_async(dispatch_get_main_queue(), ^{
		NSWindow *w = ownWindow();
		CGFloat top = NSMaxY(NSScreen.screens.firstObject.frame);
		[w setFrame:NSMakeRect(to.x, top - to.y - to.h, to.w, to.h) display:YES animate:YES];
		[w orderFrontRegardless];
	});
}
*/
import "C"

import (
	"syscall"
	"time"
)

// closeSettings quits System Settings, which reads the list of downloaded profiles only
// when it opens that page. One that is already open would not show the new profile. If it
// does not want to quit, everything goes on without that.
func closeSettings() {
	pid := int(C.quitSettings())
	for end := time.Now().Add(3 * time.Second); pid != 0 && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if syscall.Kill(pid, 0) != nil {
			return
		}
	}
}

func toRect(f C.frame) rect { return rect{int(f.x), int(f.y), int(f.w), int(f.h)} }

// besideSettings puts the app's window next to System Settings once that has opened and
// stands still. It says whether there was a window to stand beside.
func besideSettings() bool {
	var last, now C.frame
	for end := time.Now().Add(6 * time.Second); ; time.Sleep(250 * time.Millisecond) {
		if time.Now().After(end) {
			return false // on another desktop, or never opened
		}
		if C.settingsWindow(&now) != 0 && now == last {
			break
		}
		last = now
	}
	var own, screen C.frame
	var minWidth C.int
	if C.around(now, &own, &screen, &minWidth) == 0 {
		return true
	}
	to := beside(toRect(own), toRect(now), toRect(screen), int(minWidth))
	C.place(C.frame{C.int(to.X), C.int(to.Y), C.int(to.W), C.int(to.H)})
	return true
}
