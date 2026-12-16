package main

/*
#include <stdlib.h>
void installShield(void);
void leaveSwitcher(void);
void showShieldMenu(const char *json);
*/
import "C"

import (
	"context"
	"encoding/json"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"unsafe"
)

// There is one status item for the lifetime of the desktop process.
var shield struct {
	once sync.Once
	app  *App
	ctx  context.Context
}

func (a *App) installStatusMenu(ctx context.Context) {
	shield.once.Do(func() {
		shield.app, shield.ctx = a, ctx
		C.installShield()
		// kill still ends the app. Wails' own handler only asks, as Cmd+Q does.
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
		go func() { <-stop; a.leave() }()
	})
}

// onlyShield takes the app out of the Dock and the app switcher. It returns there by
// itself when it is shown again, see shown: in status_darwin.m.
func onlyShield() { C.leaveSwitcher() }

// shieldShows is always true on a Mac, which has a menu bar.
func shieldShows() bool { return true }

// quitEvent is another program asking the app to quit: the Dock, or macOS when the
// person logs out, restarts or shuts down. Only the latter ends it.
//
//export quitEvent
func quitEvent(loggingOut C.int) {
	if loggingOut != 0 {
		go shield.app.leave()
	} else {
		go shield.app.keepShield(shield.ctx)
	}
}

// shieldShown is the app being opened once more, from Finder or the Dock. macOS brings
// back a window that was closed, but not one that has not been on the screen since login.
//
//export shieldShown
func shieldShown() {
	go func() {
		if shield.app.window.waits() {
			shield.app.showDesktop()
		}
	}()
}

//export requestShieldMenu
func requestShieldMenu() {
	// Reading a development service must never block AppKit's main thread.
	go func() {
		data, _ := json.Marshal(shield.app.shieldMenu())
		c := C.CString(string(data))
		defer C.free(unsafe.Pointer(c))
		C.showShieldMenu(c)
	}()
}

//export shieldAction
func shieldAction(action, id *C.char) {
	kind, key := C.GoString(action), C.GoString(id)
	go func() {
		shield.app.shieldChoice(kind, key)
	}()
}
