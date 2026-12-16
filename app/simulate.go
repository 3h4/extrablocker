package main

// The simulated time: a minute of the week to show the lists at, for working on
// schedules. Blocking always follows the real clock. It needs the padlock open, and
// locking, or the unlock running out, goes back to now.

import (
	"time"

	"extrablocker/core"
)

// Simulated times, to try schedules with.
type sim struct {
	ID     string
	Minute int
}

var sims = []sim{{"now", -1}, {"tue-14:10", 2*1440 + 14*60 + 10}, {"tue-01:20", 2*1440 + 80}, {"sun-15:30", 15*60 + 30}}

type SimOption struct{ ID, Label string }

func simLabel(s sim) string {
	if s.Minute < 0 {
		return T("sim.now")
	}
	return T("time.dayClock", "day", Day(s.Minute/1440), "time", Clock(s.Minute%1440))
}

// "at" is a day and time the person picked in Simulate, kept in simAt.
const simAt = "at"

// simOptions are the fixed times, and the picked one while it is chosen.
func (a *App) simOptions() []SimOption {
	var out []SimOption
	for _, x := range sims {
		out = append(out, SimOption{ID: x.ID, Label: simLabel(x)})
	}
	if a.sim == simAt {
		out = append(out, SimOption{ID: simAt, Label: simLabel(sim{simAt, a.simAt})})
	}
	return out
}

// endSim goes back to now unless the padlock is open.
func (a *App) endSim() {
	if a.sim != "" && a.sim != "now" && !a.unlocked() {
		a.sim = "now"
	}
}

func (a *App) unlocked() bool {
	if a.st == nil {
		return false
	}
	ok, _ := a.st.Unlocked()
	return ok
}

// minute is the minute of the week the app goes by: the simulated one, or now.
func (a *App) minute() int {
	a.endSim()
	if a.sim == simAt {
		return a.simAt
	}
	for _, s := range sims {
		if s.ID == a.sim && s.Minute >= 0 {
			return s.Minute
		}
	}
	return core.MinuteOfWeek(time.Now())
}

func (a *App) SetSim(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sim = "now"
	if id == "now" || !a.unlocked() {
		return
	}
	for _, option := range sims {
		if option.ID == id {
			a.sim = id
			return
		}
	}
}

// SetSimAt shows the lists at a minute of the week the person picked (0 is Sunday
// 00:00). Like every simulated time it changes no blocking.
func (a *App) SetSimAt(minute int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sim = "now"
	if !a.unlocked() || minute < 0 || minute >= core.WeekMinutes {
		return
	}
	a.sim, a.simAt = simAt, minute
}
