package main

// The App methods are what the interface calls, through Wails or the preview in
// preview.go. Every change goes through commit and store.Commit, so the padlock works
// exactly as in the command: adding is free, loosening needs it.
//
//	app.go         the App, where the policy is and how a change is made
//	state.go       State: the status, the padlock and the lists in short, for every page
//	lists.go       one list in full, and creating, renaming and deleting lists
//	rules.go       a list's domain rules, the hint while typing and Why
//	schedule.go    the week of every list and a list's week editor
//	apps.go        a list's apps and the apps on this Mac
//	santa.go       Santa, which stops the apps from starting when it is installed
//	homebrew.go    apps from Homebrew, read without installing them
//	caskinfo.go    how big their downloads are, and their saved icons
//	icons.go       app icons
//	service.go     the service when it does not answer, and starting it again
//	update.go      newer versions, and uninstalling
//	protection.go  DNS protection, and the browser profile a person installs on a Mac
//	text.go        Configuration file, every list as one text
//	padlock.go     unlocking and locking
//	accounts.go    the wizard for a separate administrator, on a Mac
//	simulate.go    the simulated time, for working on schedules
//	theme.go       light, dark or the same as the system, for the menu and the window
//	locale.go      the language, the computer's or the one the picker chose
//	window.go      the window's size, which follows the wizard after installation
//	menu.go        the window's menu, whose texts follow the language

import (
	"context"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"extrablocker/core"
	"extrablocker/store"
)

type App struct {
	ctx    context.Context
	mu     sync.Mutex
	stMu   sync.Mutex
	st     store.Store        // nil until there is a policy, read with source
	simAt  int                // the simulated time while simulating is set, see simulate.go
	apps   []Candidate        // the apps on this Mac, as last read
	read   map[string]readApp // each app's details, read once per version
	icons  map[string]string  // app icons as data URLs, by AppIcon's ref
	menu   windowMenu         // the window's menu, see menu.go and theme.go
	setup  accountSetup
	santa  santaWatch // whether Santa runs, see santa.go
	window window     // its size, see window.go
	found  found      // a newer version, see update.go
	down   time.Time  // since when the installed service has not answered, see service.go
	// simulating is set while the lists are shown at simAt
	simulating bool
	// leaving is set when the app is to exit for real, see keepShield
	leaving atomic.Bool
	// preview is set when a browser shows the interface: accounts are pretend there
	preview bool
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.findSource()
}

// source is where the policy is, nil until there is one.
func (a *App) source() store.Store {
	a.stMu.Lock()
	defer a.stMu.Unlock()
	return a.st
}

// findSource looks for the policy as long as there is none, since the service may be
// installed while the app is open.
func (a *App) findSource() store.Store {
	a.stMu.Lock()
	defer a.stMu.Unlock()
	if a.st == nil {
		a.st = openStore()
	}
	return a.st
}

// openStore finds the policy: a file named by EXTRABLOCKER_POLICY (for development and
// the preview), or the root service. Without either the interface shows how to install.
func openStore() store.Store {
	if p := os.Getenv("EXTRABLOCKER_POLICY"); p != "" {
		return &store.File{Path: p}
	}
	if store.ServiceAvailable() {
		return &store.Service{Socket: store.SocketPath}
	}
	return nil
}

// Result is the answer to a change: whether it was made, and what to tell the person.
type Result struct {
	OK      bool
	Message string
}

func (a *App) load() (core.Policy, error) {
	st := a.source()
	if st == nil {
		return core.Policy{}, errors.New(T("msg.noPolicy"))
	}
	return st.Load()
}

// commit makes a change on a copy of the policy and saves it with store.Commit, which
// refuses a change that needs the padlock while it is locked. ok is the message when
// the change is saved.
func (a *App) commit(change func(p *core.Policy) error, ok string) Result {
	a.mu.Lock()
	defer a.mu.Unlock()
	p, err := a.load()
	if err != nil {
		return Result{Message: err.Error()}
	}
	next := p.Clone()
	if err := change(&next); err != nil {
		return Result{Message: err.Error()}
	}
	if _, err := store.Commit(a.source(), p, next); err != nil {
		var locked *store.LockedError
		if errors.As(err, &locked) {
			return Result{Message: T("msg.locked", "reason", locked.Reasons[0])}
		}
		return Result{Message: err.Error()}
	}
	return Result{OK: true, Message: ok}
}

// changeList commits a change to one list, like commit. A list that is gone is an error.
func (a *App) changeList(id string, change func(l *core.List) error, ok string) Result {
	return a.commit(func(p *core.Policy) error {
		l := p.Find(id)
		if l == nil {
			return errors.New(T("msg.noList"))
		}
		return change(l)
	}, ok)
}
