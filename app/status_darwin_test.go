package main

import (
	"testing"
	"time"

	"extrablocker/core"
)

func TestShieldSchedule(t *testing.T) {
	now := time.Date(2026, 12, 16, 21, 0, 0, 0, time.Local)
	periods := []core.Period{{Days: []int{3}, Start: 21 * 60, End: 22 * 60}}
	p := core.Policy{Lists: []core.List{
		{ID: "on", Schedule: periods},
		{ID: "later", Schedule: periods, PausedUntil: now.Add(time.Minute).Unix()},
		{ID: "off", Schedule: periods, PausedUntil: core.PausedForever},
		{ID: "idle"},
		{ID: "dns", Purpose: core.DNSPurpose, Schedule: periods},
	}}
	for _, tc := range []struct {
		after time.Duration
		count int
	}{{0, 1}, {time.Minute, 2}, {time.Hour, 0}} {
		if m := makeShieldMenu(p, now, false, true, "0.2.0"); m.Unlocked || m.Update != T("update.available", "version", "0.2.0") {
			t.Fatalf("no policy: %+v", m)
		}
		m := makeShieldMenu(p, now.Add(tc.after), true, false, "")
		if len(m.On) != tc.count || len(m.Off) != 4-tc.count {
			t.Fatalf("%v: %+v", tc.after, m)
		}
		for i, item := range m.On {
			if item.ID != p.Lists[i].ID {
				t.Fatal(item)
			}
		}
	}
}

// Quit keeps the shield, and only leave lets the app exit.
func TestLeavingLetsTheAppExit(t *testing.T) {
	a := NewApp()
	a.leaving.Store(true)
	if a.keepShield(nil) {
		t.Fatal("the app stays although it is leaving")
	}
}
