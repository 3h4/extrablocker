package main

import (
	"path/filepath"
	"slices"
	"testing"

	"extrablocker/core"
	"extrablocker/store"
)

func TestStaleDrafts(t *testing.T) {
	f := &store.File{Path: filepath.Join(t.TempDir(), "policy.json")}
	l := core.NewList("n", "Night", "#5B4FD6")
	l.Blocks = []string{"example.org"}
	if err := f.Save(core.EnsureDNSList(core.Policy{Version: 1, Lists: []core.List{l}})); err != nil {
		t.Fatal(err)
	}
	a := &App{st: f}
	if r := a.Unlock(); !r.OK {
		t.Fatal(r.Message)
	}
	original, week := a.Text(), a.ListWeek("n")
	if r := a.SaveText(original+"\n", original); !r.OK {
		t.Fatal(r.Message)
	}
	next := [][2]int{{55, 70}}
	if slices.Equal(next, week) {
		t.Fatal("invalid fixture")
	}
	if r := a.SaveWeek("n", next, week); !r.OK {
		t.Fatal(r.Message)
	}
	for _, r := range []Result{a.SaveText(original, original), a.SaveWeek("n", nil, week)} {
		if r.OK || r.Message != T("msg.stale") {
			t.Fatalf("expected conflict, got %+v", r)
		}
	}
	if !slices.Equal(a.ListWeek("n"), next) {
		t.Fatal("stale draft replaced current schedule")
	}
	if r := a.SaveWeek("n", week, next); !r.OK {
		t.Fatal(r.Message)
	}
}

// CheckText names the lists in a text and the line of the first error, and saving says
// how many lists are in use.
func TestCheckText(t *testing.T) {
	f := &store.File{Path: filepath.Join(t.TempDir(), "policy.json")}
	if err := f.Save(core.EnsureDNSList(core.Policy{Version: 1, Lists: []core.List{core.NewList("n", "Night", "#5B4FD6")}})); err != nil {
		t.Fatal(err)
	}
	a := &App{st: f}
	if r := a.Unlock(); !r.OK {
		t.Fatal(r.Message)
	}
	c := a.CheckText("list: A\nschedule:\n  mon 25:00-26:00\nblock:\n  x.com\n")
	if c.Line != 3 || len(c.Errors) != 1 || !slices.Equal(c.Lists, []string{"A"}) {
		t.Errorf("an error on line 3: %+v", c)
	}
	original := a.Text()
	text := original + "\nlist: B\nblock:\n  example.org\n"
	if c := a.CheckText(text); c.Line != 0 || !c.Changed || !slices.Equal(c.Lists, []string{"Night", "B"}) {
		t.Errorf("a good text: %+v", c)
	}
	if c := a.CheckText("list: B\n"); !slices.Contains(c.Removed, "Night") {
		t.Errorf("a list that goes away: %+v", c)
	}
	if r := a.SaveText(text, original); !r.OK || r.Message != T("msg.textSaved", "n", 2) {
		t.Errorf("saving: %+v", r)
	}
}
