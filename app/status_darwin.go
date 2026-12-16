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
	"time"
	"unsafe"

	"extrablocker/core"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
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

type shieldList struct{ ID, Name, Color, Status string }
type shieldMenu struct {
	Open, List, New, Active, Inactive, Add, About, Empty string
	Update, Uninstall                                    string
	On, Off                                              []shieldList
	Ready, Unlocked                                      bool
}

// Always use the wall clock, even when the schedule editor simulates another time.
func makeShieldMenu(p core.Policy, now time.Time, ready, unlocked bool, newer string) shieldMenu {
	m := shieldMenu{Open: T("tray.open"), List: T("tray.list"),
		New: T("list.new"), Active: T("tray.active"), Inactive: T("tray.inactive"), Add: T("tray.add"),
		About: T("tray.about"),
		On:    []shieldList{}, Off: []shieldList{}, Empty: T("tray.empty"), Ready: ready,
		Update: T("menu.update"), Uninstall: T("menu.uninstall"), Unlocked: ready && unlocked}
	if newer != "" {
		m.Update = T("update.available", "version", newer)
	}
	if !ready {
		m.Empty = T("msg.noPolicy")
		return m
	}
	minute := core.MinuteOfWeek(now)
	for _, l := range p.Lists {
		if l.Purpose == core.DNSPurpose {
			continue
		}
		summary := listSummaryAt(l, minute, now)
		item := shieldList{l.ID, listName(l), l.Color, summary.Status}
		if summary.Active {
			m.On = append(m.On, item)
		} else {
			m.Off = append(m.Off, item)
		}
	}
	return m
}

//export requestShieldMenu
func requestShieldMenu() {
	// Reading a development service must never block AppKit's main thread.
	go func() {
		a := shield.app
		a.mu.Lock()
		if a.st == nil {
			a.st = openStore()
		}
		p, err := a.load()
		unlocked := false
		if a.st != nil {
			unlocked, _ = a.st.Unlocked()
		}
		a.mu.Unlock()
		data, _ := json.Marshal(makeShieldMenu(p, time.Now(), err == nil, unlocked, a.found.get()))
		c := C.CString(string(data))
		defer C.free(unsafe.Pointer(c))
		C.showShieldMenu(c)
	}()
}

//export shieldAction
func shieldAction(action, id *C.char) {
	kind, key := C.GoString(action), C.GoString(id)
	go func() {
		ctx := shield.ctx
		showDesktop(ctx)
		if kind != "open" {
			wruntime.EventsEmit(ctx, "shield", kind, key)
		}
	}()
}
