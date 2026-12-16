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
