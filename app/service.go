package main

// The service when it does not answer: not installed, on its way up or stopped. The
// interface has a page for each (overview.js).

import (
	"os"
	"time"

	"extrablocker/install"
)

// startPatience is how long the service may be silent, as when the computer starts or
// the service is replaced, before the app calls it stopped.
const startPatience = 10 * time.Second

// Tests stand in for these.
var (
	serviceInstalled = install.Installed
	startCommand     = func() (string, error) { return asAdmin(T("down.prompt"), "start") }
)

// whyDown says why there are no lists to show. a.mu is held.
func (a *App) whyDown(now time.Time) string {
	if os.Getenv("EXTRABLOCKER_POLICY") != "" || !serviceInstalled() {
		a.down = time.Time{}
		return "missing"
	}
	if a.down.IsZero() {
		a.down = now
	}
	if now.Sub(a.down) < startPatience {
		return "starting"
	}
	return "stopped"
}

// StartService starts the installed service again, as an administrator.
func (a *App) StartService() Result {
	if !serviceInstalled() {
		return Result{Message: T("down.failed")}
	}
	if out, err := startCommand(); err != nil {
		if cancelled(out, err) {
			return Result{}
		}
		return Result{Message: T("down.failed")}
	}
	return Result{OK: true}
}
