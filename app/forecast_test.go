package main

import (
	"testing"
	"time"

	"extrablocker/core"
)

func TestNextDomainChange(t *testing.T) {
	// Saturday evening through Sunday morning, crossing the weekly boundary.
	now := time.Date(2026, 12, 12, 23, 30, 25, 0, time.UTC)
	night := core.NewList("a", "Night", "#641c92")
	night.Blocks = []string{"example.org"}
	night.Schedule = []core.Period{{Days: []int{6}, Start: 1320, End: 360}}
	morning := core.NewList("b", "Morning", "#0f8190")
	morning.Blocks = []string{"example.org"}
	morning.Schedule = []core.Period{{Days: []int{0}, Start: 300, End: 480}}
	check := func(want time.Time, lists ...core.List) {
		t.Helper()
		p := core.Policy{Lists: lists}
		minute := core.MinuteOfWeek(now)
		d := core.Evaluate("www.example.org", p, minute)
		blocked := core.Evaluate("www.example.org", core.WithoutPaused(p, now), minute).Blocked()
		got, ok := nextDomainChange(d, now, blocked)
		if ok != !want.IsZero() || !got.Equal(want) {
			t.Fatalf("got %v (%v), want %v", got, ok, want)
		}
	}
	sunday := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	check(sunday.Add(8*time.Hour), night, morning)
	check(sunday.Add(5*time.Hour), morning)
	morning.Exceptions = []string{"example.org"}
	check(sunday.Add(6*time.Hour), night, morning)
	check(time.Time{}, morning)
	night.PausedUntil = sunday.Add(time.Hour).Unix()
	check(sunday.Add(time.Hour), night)
	night.PausedUntil = core.PausedForever
	check(time.Time{}, night)
}
