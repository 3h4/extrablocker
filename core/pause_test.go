package core

import (
	"testing"
	"time"
)

// A paused list blocks nothing until the pause ends by itself, the DNS services list
// cannot be paused, pausing needs the padlock and ending a pause does not.
func TestPausedListsBlockNothingUntilThePauseEnds(t *testing.T) {
	now := time.Date(2026, 12, 15, 1, 20, 0, 0, time.Local)
	night := NewList("n", "Natten", "#5B4FD6")
	night.Blocks = []string{"youtube.com"}
	p := EnsureDNSList(Policy{Version: 1, Lists: []List{night}})
	m := MinuteOfWeek(now)
	if !Evaluate("youtube.com", p, m).Blocked() {
		t.Fatal("the list must block before it is paused")
	}

	paused := p
	paused.Lists = append([]List{}, p.Lists...)
	paused.Lists[0].PausedUntil = now.Add(time.Hour).Unix()
	if Evaluate("youtube.com", WithoutPaused(paused, now), m).Blocked() {
		t.Error("a paused list must block nothing")
	}
	if !Evaluate("youtube.com", WithoutPaused(paused, now.Add(2*time.Hour)), m).Blocked() {
		t.Error("the pause must end by itself")
	}
	if len(ReasonsRequiringUnlock(p, paused)) == 0 {
		t.Error("pausing a list must need the padlock")
	}
	if r := ReasonsRequiringUnlock(paused, p); len(r) != 0 {
		t.Errorf("ending a pause is free, got %v", r)
	}

	dns := paused
	dns.Lists = append([]List{}, paused.Lists...)
	for i := range dns.Lists {
		if dns.Lists[i].Purpose == DNSPurpose {
			dns.Lists[i].PausedUntil = now.Add(time.Hour).Unix()
		}
	}
	if FindDNSList(&Policy{Lists: WithoutPaused(dns, now).Lists}) == nil {
		t.Error("the DNS services list must never be paused")
	}
	// Calling a list the DNS services list for a moment does not get around the padlock.
	disguised := p.Clone()
	disguised.Lists[0].Purpose, disguised.Lists[0].PausedUntil = DNSPurpose, PausedForever
	if len(UnlockReasons(p, disguised)) == 0 {
		t.Error("the list was paused for free, and blocks nothing when its type is changed back")
	}
	if p.Lists[0].PausedUntil != 0 {
		t.Error("WithoutPaused and the test must not change the policy it was given")
	}
}
