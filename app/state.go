package main

// State is what every page starts from: the status of the service or practice mode,
// the padlock, the lists in short and the DNS protection.

import (
	"runtime"
	"time"

	"extrablocker/core"
	"extrablocker/protect"
	"extrablocker/store"
)

type State struct {
	NeedsSetup    bool   // there are no lists to show, and Service says why
	Service       string // missing, starting or stopped, see service.go
	Mode          string
	Protecting    bool
	Detail        string
	Engine        string
	Queries       uint64
	Blocked       uint64
	Problems      []string
	AppsNote      string // why the apps in a list are not closed here, if they are not
	Santa         string // whether Santa stops the apps from starting: missing, waiting or running
	Unlocked      bool
	DevAdmin      bool // the app asks for an administrator itself and accepts any answer
	UnlockMinutes int
	Setup         bool // a new installation, unlocked without a time limit until the first lock
	Simulating    bool // the lists are shown at a simulated time, see simulate.go
	Time          string
	SimMinute     int // Time as a minute of the week
	Lists         []ListSummary
	DNS           *ListSummary
	Checks        []protect.Check
	ProfilesPlace string // where System Settings keeps profiles, for the browser profile guide
}

type ListSummary struct {
	ID, Name, Color, Status, Purpose string
	Active, Paused                   bool
	Blocks, Exceptions, Apps         int
}

func (a *App) State() State {
	a.mu.Lock()
	defer a.mu.Unlock()
	from := a.findSource()
	var s State
	p, err := a.load()
	if err != nil {
		s.NeedsSetup, s.Service = true, a.whyDown(time.Now())
		return s
	}
	a.down = time.Time{}
	st := from.Status()
	s.Mode, s.Protecting, s.Detail = st.Mode, st.Protecting, st.Detail
	s.Engine, s.Queries, s.Blocked, s.Problems = st.Engine, st.Queries, st.Blocked, st.Problems
	s.DevAdmin = a.devAdmin()
	if ok, until := from.Unlocked(); ok {
		s.Unlocked = true
		if !until.IsZero() {
			s.UnlockMinutes = int(time.Until(until).Minutes()) + 1
		} else {
			s.Setup = true
		}
	}
	a.followPadlock(s.Unlocked)
	m, simulating := a.minute(time.Now())
	s.Simulating, s.Time, s.SimMinute = simulating, DayAndClock(m), m
	for _, l := range p.Lists {
		sum := listSummary(l, m)
		if l.Purpose == core.DNSPurpose {
			s.DNS = &sum
		} else {
			s.Lists = append(s.Lists, sum)
		}
	}
	s.Checks = protect.Status(st.Firewall)
	if runtime.GOOS == "darwin" {
		s.ProfilesPlace = profilesPlace()
	}
	s.AppsNote = appsNote(runtime.GOOS, st.Mode)
	if s.AppsNote == "" {
		s.Santa = a.santa.get()
		a.santa.setLeft(st.SantaLeft)
	}
	return s
}

func listSummary(l core.List, m int) ListSummary {
	return listSummaryAt(l, m, time.Now())
}

func listSummaryAt(l core.List, m int, now time.Time) ListSummary {
	paused := l.Paused(now)
	return ListSummary{ID: l.ID, Name: core.ListName(l.Name), Color: l.Color, Purpose: l.Purpose,
		Status: lang().texts.ListStatus(l, m, now, when), Paused: paused, Active: core.IsActive(l, m) && !paused,
		Blocks: len(l.Blocks), Exceptions: len(l.Exceptions), Apps: len(l.Apps)}
}

// when is a minute of the week as seen from another: a time the same day, otherwise with
// its day.
func when(at, from int) string {
	if at/1440 == from/1440 {
		return T("time.at", "time", Clock(at%1440))
	}
	return DayAndClock(at)
}

// appsNote says why the apps in a list are not closed here, if they are not: elsewhere
// than on a Mac, and in a version for trying the app out, without the real service.
func appsNote(goos, mode string) string {
	switch {
	case goos != "darwin":
		return T("apps.macOnly")
	case mode != store.ModeService:
		return T("apps.trial")
	}
	return ""
}
