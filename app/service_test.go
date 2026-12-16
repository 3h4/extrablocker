package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"extrablocker/store"
)

// exitCode is the error of a program that ended with this code.
type exitCode int

func (c exitCode) Error() string { return "exit status " + strconv.Itoa(int(c)) }
func (c exitCode) ExitCode() int { return int(c) }

// A no in the system's own dialog is not a failure, whatever the system.
func TestANoInTheSystemsDialog(t *testing.T) {
	for _, c := range []struct {
		out  string
		err  error
		want bool
	}{
		{"0:102: execution error: User canceled. (-128)", exitCode(1), true},
		{"0:102: execution error: Error: no answer (1)", exitCode(1), false},
		{"", exitCode(126), true}, // pkexec
		{"", exitCode(127), false},
		{"", fmt.Errorf("powershell: %w", exitCode(1223)), true},
		{"", errors.New("not found"), false},
	} {
		if got := cancelled(c.out, c.err); got != c.want {
			t.Errorf("%q %v: %v", c.out, c.err, got)
		}
	}
	// PowerShell goes on after an error and would end as if the program had run.
	want := `try { $p = Start-Process -FilePath 'C:\Program Files\Jo''s\extrablocker.exe' -ArgumentList 'uninstall','--yes' -Verb RunAs -Wait -PassThru -WindowStyle Hidden -ErrorAction Stop } catch { exit 1223 }; exit $p.ExitCode`
	if got := windowsAsAdmin(`C:\Program Files\Jo's\extrablocker.exe`, []string{"uninstall", "--yes"}); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestWhyTheServiceDoesNotAnswer(t *testing.T) {
	oldInstalled, oldStart := serviceInstalled, startCommand
	defer func() { serviceInstalled, startCommand = oldInstalled, oldStart }()
	t.Setenv("EXTRABLOCKER_POLICY", "")
	there, ran, out, fail := false, 0, "", error(nil)
	serviceInstalled = func() bool { return there }
	startCommand = func() (string, error) { ran++; return out, fail }

	a := &App{st: &store.Service{Socket: filepath.Join(t.TempDir(), "none")}}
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
	fail = exitCode(126)
	if r := a.StartService(); r.OK || r.Message != "" {
		t.Errorf("a no in pkexec's dialog says nothing: %+v", r)
	}
	// An answer ends the silence, so the next one is given time again.
	p := practiceApp(t)
	p.down = a.down
	if s := p.State(); s.NeedsSetup || s.Service != "" || !p.down.IsZero() {
		t.Errorf("answering: %+v", s)
	}
}
