package main

// Updates and uninstalling. The app looks for a newer version on GitHub, once a day
// unless that is turned off, and the service installs it (package update), so nobody
// types a password. Uninstalling needs the padlock open and an administrator.

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"extrablocker/service"
	"extrablocker/store"
	"extrablocker/update"
	"extrablocker/version"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// found is the newer version the app has seen, for the menus.
type found struct {
	mu      sync.Mutex
	version string
}

func (f *found) get() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.version
}

// UpdateInfo is what looking for a newer version gave.
type UpdateInfo struct {
	OK      bool   // GitHub answered
	Current string // the version of this app
	Latest  string // a newer version, or ""
}

// CheckUpdate looks for a newer version.
func (a *App) CheckUpdate() UpdateInfo {
	info := UpdateInfo{Current: version.Version}
	from := update.Releases
	if url := os.Getenv("EXTRABLOCKER_UPDATES"); url != "" && a.pretend() {
		from = url // for trying the interface out with a made up release
	}
	r, err := update.Latest(context.Background(), from, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return info
	}
	info.OK = true
	if r.Newer() {
		info.Latest = r.Version
	}
	a.found.mu.Lock()
	a.found.version = info.Latest
	a.found.mu.Unlock()
	return info
}

// pretend reports whether there is nothing installed that could be replaced or removed.
func (a *App) pretend() bool { return a.preview || a.devAdmin() }

// UpdateProgress is how far the service has come with an update.
type UpdateProgress struct {
	OK      bool // the service answered. It does not while it is replaced
	Stage   string
	Percent int
	Service string // the version of the service, the new one when it is in place
	Message string // why it could not be started
}

func progress(st service.UpdateStatus, v string, err error) UpdateProgress {
	if err != nil {
		return UpdateProgress{Message: err.Error()}
	}
	return UpdateProgress{OK: true, Stage: st.Stage, Percent: st.Percent, Service: v}
}

// StartUpdate has the service install the latest version.
func (a *App) StartUpdate() UpdateProgress {
	s, ok := a.source().(*store.Service)
	if !ok || a.pretend() {
		return UpdateProgress{Message: T("update.dev")}
	}
	return progress(s.Update())
}

func (a *App) UpdateProgress() UpdateProgress {
	if s, ok := a.source().(*store.Service); ok {
		return progress(s.UpdateStatus())
	}
	return UpdateProgress{}
}

// OpenDownloads opens the page with every version, for when an update does not work.
func (a *App) OpenDownloads() {
	if a.ctx != nil {
		wruntime.BrowserOpenURL(a.ctx, update.Releases)
	}
}

// Restart starts the app again, as the version that is now in place.
func (a *App) Restart() Result {
	exe, err := os.Executable()
	if err != nil || a.pretend() || a.ctx == nil {
		return Result{}
	}
	cmd := exec.Command(exe)
	if i := strings.Index(exe, ".app/Contents/MacOS/"); runtime.GOOS == "darwin" && i > 0 {
		cmd = exec.Command("/usr/bin/open", "-n", exe[:i+4])
	}
	if runtime.GOOS == "linux" {
		// The new one would find this one open, and only show its window.
		cmd = exec.Command("/bin/sh", "-c", `sleep 2; exec "$0"`, exe)
	}
	if err := cmd.Start(); err != nil {
		return Result{Message: err.Error()}
	}
	a.quit()
	return Result{OK: true}
}

func (a *App) quit() { time.AfterFunc(300*time.Millisecond, a.leave) }

// leave exits for real, also where Quit only closes the window.
func (a *App) leave() {
	a.leaving.Store(true)
	wruntime.Quit(a.ctx)
}

// uninstallCommand takes Extra Blocker off as an administrator. Tests stand in for it.
var uninstallCommand = func() (string, error) {
	return asAdmin(T("uninstall.prompt"), "uninstall", "--yes", "--keep-app")
}

// asAdmin runs the extrablocker command with these words, which are this app's own, as an
// administrator the system asks for.
func asAdmin(prompt string, args ...string) (string, error) {
	path := cliPath()
	switch runtime.GOOS {
	case "darwin":
		return elevate(shellQuote(path)+" "+strings.Join(args, " ")+" 2>&1", prompt)
	case "linux":
		out, err := exec.Command("pkexec", append([]string{path}, args...)...).CombinedOutput()
		return string(out), err
	}
	out, err := exec.Command("powershell.exe", "-NoProfile", "-Command", windowsAsAdmin(path, args)).CombinedOutput()
	return string(out), err
}

// windowsAsAdmin is asAdmin in PowerShell. A no in the dialog is an error there, which it
// would only step over and end as if the program had run, so it ends with Windows' own
// code for a no.
func windowsAsAdmin(path string, args []string) string {
	return "try { $p = Start-Process -FilePath '" + strings.ReplaceAll(path, "'", "''") +
		"' -ArgumentList '" + strings.Join(args, "','") + "' -Verb RunAs -Wait -PassThru -WindowStyle Hidden -ErrorAction Stop }" +
		" catch { exit 1223 }; exit $p.ExitCode"
}

// Uninstall gives the DNS back and removes the programs. The lists stay on the computer.
// Only while the padlock is open: for real an administrator could do it anyway, but it
// should not be the easy way around a block.
func (a *App) Uninstall() Result {
	if a.source() == nil {
		return Result{Message: T("msg.noPolicy")}
	}
	if !a.unlocked() {
		return Result{Message: T("uninstall.locked")}
	}
	if a.pretend() {
		return Result{Message: T("uninstall.dev")}
	}
	if out, err := uninstallCommand(); err != nil {
		if cancelled(out, err) {
			return Result{}
		}
		return Result{Message: T("uninstall.failed")}
	}
	return Result{OK: true, Message: T("uninstall.done")}
}

// Quit closes the app, when it has been uninstalled.
func (a *App) Quit() {
	if a.ctx != nil {
		a.quit()
	}
}
