package main

// The simulated time: a minute of the week to show the lists at, for working on
// schedules. Blocking always follows the real clock. It needs the padlock open, and
// locking, or the unlock running out, goes back to now.

import (
	"time"

	"extrablocker/core"
)

// Simulate shows the lists at a minute of the week (0 is Sunday 00:00).
func (a *App) Simulate(minute int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.simulating, a.simAt = a.unlocked() && minute >= 0 && minute < core.WeekMinutes, minute
}

// StopSimulating goes back to now.
func (a *App) StopSimulating() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.simulating = false
}

// minute is the minute of the week the app goes by, and whether it is a simulated one.
func (a *App) minute(now time.Time) (minute int, simulated bool) {
	if a.simulating = a.simulating && a.unlocked(); a.simulating {
		return a.simAt, true
	}
	return core.MinuteOfWeek(now), false
}

func (a *App) unlocked() bool {
	st := a.source()
	if st == nil {
		return false
	}
	ok, _ := st.Unlocked()
	return ok
}
