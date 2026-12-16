package main

// Santa, an optional program that stops the apps in a list from starting (service/santa.go
// has the rules). The app only shows whether it is there, and helps a person install it
// with Homebrew: Terminal runs the command, so the password is never typed here.

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"extrablocker/core"
	"extrablocker/santa"
)

// santaCommand installs Santa.
const santaCommand = "brew install --cask santa"

// santaWatch asks Santa whether it runs at most every 30 seconds, in the background,
// so a Santa that does not answer can never hold the window up.
type santaWatch struct {
	mu    sync.Mutex
	state string
	at    time.Time
	busy  bool
	left  []string // the rules Santa does not hold, as the service says
}

// get is one of santa's states, or empty until Santa has answered the first time.
func (w *santaWatch) get() string {
	if !santa.Installed() {
		w.set(santa.Missing)
		return santa.Missing
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.state == santa.Missing {
		w.state, w.at = "", time.Time{} // just installed
	}
	if !w.busy && time.Since(w.at) > 30*time.Second {
		w.busy = true
		go w.ask()
	}
	return w.state
}

// ask waits for Santa's answer.
func (w *santaWatch) ask() string {
	state := santa.Status(santa.Exec)
	w.set(state)
	return state
}

func (w *santaWatch) set(state string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.state, w.at, w.busy = state, time.Now(), false
}

func (w *santaWatch) setLeft(left []string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.left = left
}

// late says whether an app is closed and not stopped, also with Santa: it cannot be a
// Santa rule, or Santa does not hold its rule.
func (w *santaWatch) late(ap core.AppRule) bool {
	if ap.Protected() {
		return false
	}
	rule, ok := santa.Rule(ap)
	w.mu.Lock()
	defer w.mu.Unlock()
	return !ok || slices.Contains(w.left, rule)
}

// SantaHelp is what the guide for Santa shows.
type SantaHelp struct {
	State   string // missing, waiting or running
	Brew    bool   // Homebrew is installed
	Admin   bool   // the person can install Santa
	Command string
}

// brewPaths is where Homebrew is on Apple's and Intel's processors.
var brewPaths = []string{"/opt/homebrew/bin/brew", "/usr/local/bin/brew"}

func brewPath() string {
	for _, p := range brewPaths {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// Santa answers the guide, which asks every other second until Santa is in use.
func (a *App) Santa() SantaHelp {
	if runtime.GOOS != "darwin" {
		return SantaHelp{}
	}
	a.setup.mu.Lock()
	sys := a.accounts()
	admin := sys.isAdmin(sys.current().User)
	a.setup.mu.Unlock()
	return SantaHelp{State: a.santa.ask(), Brew: brewPath() != "", Admin: admin, Command: santaCommand}
}

// InstallSanta opens Terminal, which runs Homebrew's command. The person sees it, and
// types the password there.
func (a *App) InstallSanta() Result {
	if runtime.GOOS != "darwin" {
		return Result{Message: T("apps.macOnly")}
	}
	if a.preview || a.devAdmin() {
		return Result{Message: T("santa.dev")}
	}
	brew := brewPath()
	if brew == "" {
		return Result{Message: T("santa.noBrew")}
	}
	path, err := writeSantaCommand(cacheDir(), brew, T("santa.terminalDone"))
	if err == nil {
		err = openOnMac(path)
	}
	if err != nil {
		return Result{Message: err.Error()}
	}
	return Result{OK: true, Message: T("santa.terminal")}
}

// writeSantaCommand writes the script that Terminal opens. macOS runs a .command file
// in Terminal without asking for permission to control it.
func writeSantaCommand(dir, brew, done string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "install-santa.command")
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	script := "#!/bin/sh\nclear\nprintf '%s\\n\\n' " + quote("$ "+santaCommand) + "\n" +
		quote(brew) + strings.TrimPrefix(santaCommand, "brew") + " && printf '\\n%s\\n' " + quote(done) + "\n"
	_ = os.Remove(path) // an old one may lack the permission to run
	return path, os.WriteFile(path, []byte(script), 0o700)
}

// OpenSantaSettings opens where macOS asks about Santa's system extension: Login Items
// and Extensions from macOS 15, before that Privacy and Security.
func (a *App) OpenSantaSettings() Result {
	if runtime.GOOS != "darwin" {
		return Result{Message: T("apps.macOnly")}
	}
	pane := "x-apple.systempreferences:com.apple.preference.security"
	if macMajorVersion() >= 15 {
		pane = "x-apple.systempreferences:com.apple.LoginItems-Settings.extension"
	}
	if err := openOnMac(pane); err != nil {
		return Result{Message: err.Error()}
	}
	return Result{OK: true}
}
