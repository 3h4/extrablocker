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
	Where         string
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
	Time          string
	Sim           string // the simulated time's ID, see simulate.go
	SimLabel      string
	SimMinute     int // the minute of the week the app shows, simulated or now
	Sims          []SimOption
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
	if a.st == nil {
		a.st = openStore() // the service may have been installed since the app started
	}
	a.endSim()
	s := State{Sim: a.sim}
	s.Sims = a.simOptions()
	for _, x := range s.Sims {
		if x.ID == a.sim {
			s.SimLabel = x.Label
		}
	}
	p, err := a.load()
	if err != nil {
		s.NeedsSetup, s.Service = true, a.whyDown(time.Now())
		return s
	}
	a.down = time.Time{}
	st := a.st.Status()
	s.Mode, s.Where, s.Protecting, s.Detail = st.Mode, a.st.Where(), st.Protecting, lang().texts.StatusDetail(st)
	s.Engine, s.Queries, s.Blocked, s.Problems = st.Engine, st.Queries, st.Blocked, st.Problems
	s.DevAdmin = a.devAdmin()
	if st.Code == "no-answer" {
		s.Problems = []string{T("detail.no-answer")}
	}
	if ok, until := a.st.Unlocked(); ok {
		s.Unlocked = true
		if !until.IsZero() {
			s.UnlockMinutes = int(time.Until(until).Minutes()) + 1
		} else {
			s.Setup = true
		}
	}
	a.followPadlock(s.Unlocked)
	m := a.minute()
	s.SimMinute = m
	s.Time = DayAndClock(m)
	for _, l := range p.Lists {
		sum := listSummary(l, m)
		if l.Purpose == core.DNSPurpose {
			s.DNS = &sum
		} else {
			s.Lists = append(s.Lists, sum)
		}
	}
	s.Checks = lang().texts.Checks()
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
	return ListSummary{ID: l.ID, Name: listName(l), Color: l.Color, Purpose: l.Purpose,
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

// listName is a list's name. The DNS services list and the default list have their names
// in every language, as long as nobody has renamed them.
func listName(l core.List) string { return lang().texts.ListName(l.Name) }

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
