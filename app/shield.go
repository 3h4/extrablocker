package main

// What the shield in the menu bar on a Mac, and in the panel on Linux, has in its menu.
// status_darwin.go and status_linux.go draw it.

import (
	"time"

	"extrablocker/core"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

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
		item := shieldList{l.ID, summary.Name, l.Color, summary.Status}
		if summary.Active {
			m.On = append(m.On, item)
		} else {
			m.Off = append(m.Off, item)
		}
	}
	return m
}

// shieldMenu reads the lists as they are now.
func (a *App) shieldMenu() shieldMenu {
	a.findSource()
	p, err := a.load()
	return makeShieldMenu(p, time.Now(), err == nil, a.unlocked(), a.found.get())
}

// shieldChoice opens the window and does what was chosen there.
func (a *App) shieldChoice(kind, key string) {
	a.showDesktop()
	switch kind {
	case "open":
	case "layout": // on Linux, where the window has no menu
		wruntime.EventsEmit(a.ctx, "layout", key)
	default:
		wruntime.EventsEmit(a.ctx, "shield", kind, key)
	}
}
