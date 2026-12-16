package main

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"extrablocker/store"
)

func TestWhyTheServiceDoesNotAnswer(t *testing.T) {
	oldInstalled, oldStart := serviceInstalled, startCommand
	defer func() { serviceInstalled, startCommand = oldInstalled, oldStart }()
	t.Setenv("EXTRABLOCKER_POLICY", "")
	there, ran, out, fail := false, 0, "", error(nil)
	serviceInstalled = func() bool { return there }
	startCommand = func() (string, error) { ran++; return out, fail }

	a := &App{st: &store.Service{Socket: filepath.Join(t.TempDir(), "none")}, sim: "now"}
	if s := a.State(); !s.NeedsSetup || s.Service != "missing" {
		t.Errorf("not installed: %+v", s)
	}
	if r := a.StartService(); r.OK || r.Message != T("down.failed") || ran != 0 {
		t.Errorf("nothing to start: %+v", r)
	}
	there = true
	if s := a.State(); !s.NeedsSetup || s.Service != "starting" {
		t.Errorf("a service that has just gone silent may be on its way: %+v", s)
	}
	a.down = time.Now().Add(-startPatience)
	if s := a.State(); s.Service != "stopped" {
		t.Errorf("silent for long: %+v", s)
	}
	if r := a.StartService(); !r.OK || ran != 1 {
		t.Errorf("started: %+v", r)
	}
	out, fail = "execution error: User canceled. (-128)", errors.New("exit 1")
	if r := a.StartService(); r.OK || r.Message != "" {
		t.Errorf("a cancelled dialog says nothing: %+v", r)
	}
	out = ""
	if r := a.StartService(); r.OK || r.Message != T("down.failed") {
		t.Errorf("a failure is told: %+v", r)
	}
	// An answer ends the silence, so the next one is given time again.
	p := practiceApp(t)
	p.down = a.down
	if s := p.State(); s.NeedsSetup || s.Service != "" || !p.down.IsZero() {
		t.Errorf("answering: %+v", s)
	}
}
