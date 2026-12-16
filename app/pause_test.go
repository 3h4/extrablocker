package main

import (
	"path/filepath"
	"testing"

	"extrablocker/core"
	"extrablocker/store"
)

// Pausing a list needs the padlock and turning it on again does not. A paused list
// blocks nothing in Why, and the DNS services list cannot be paused.
func TestPauseNeedsThePadlockAndResumeIsFree(t *testing.T) {
	l := core.NewList("n", "Natten", "#5B4FD6")
	l.Blocks = []string{"youtube.com"}
	f := &store.File{Path: filepath.Join(t.TempDir(), "policy.json")}
	if err := f.Save(core.EnsureDNSList(core.Policy{Version: 1, Lists: []core.List{l}})); err != nil {
		t.Fatal(err)
	}
	a := &App{st: f}
	if r := a.PauseList("n", "hour"); r.OK {
		t.Fatal("pausing must need the padlock")
	}
	if r := a.Unlock(); !r.OK {
		t.Fatalf("practice mode unlocks without a password: %s", r.Message)
	}
	if r := a.PauseList("n", "morning"); !r.OK {
		t.Fatalf("pause while unlocked: %s", r.Message)
	}
	if st := a.State(); !st.Lists[0].Paused || st.Lists[0].Active {
		t.Errorf("the list must show as paused: %+v", st.Lists[0])
	}
	if w := a.Why("youtube.com"); w.Blocked {
		t.Error("a paused list blocks nothing")
	}
	if r := a.PauseList(a.State().DNS.ID, "hour"); r.OK {
		t.Error("the DNS services list must not be pausable")
	}
	if r := a.PauseList("n", "off"); !r.OK || a.State().Lists[0].Status != "Avslagen tills du slår på den" {
		t.Fatalf("turning a list off: %+v %+v", r, a.State().Lists[0])
	}
	a.Lock()
	if r := a.AddRule("n", "https://pause.example/video", false); r.OK {
		t.Fatal("a path must not become a whole domain")
	}
	if r := a.AddRule("n", "https://pause.example/", false); !r.OK {
		t.Fatal(r.Message)
	}
	if a.Why("pause.example").Blocked || !a.State().Lists[0].Paused {
		t.Fatal("adding a domain must not undo the pause")
	}
	if r := a.ResumeList("n"); !r.OK {
		t.Fatalf("turning a list on again is free: %s", r.Message)
	}
	if !a.Why("pause.example").Blocked {
		t.Fatal("new domain missing after resume")
	}
	if a.State().Lists[0].Paused {
		t.Error("the pause must be gone")
	}
}
