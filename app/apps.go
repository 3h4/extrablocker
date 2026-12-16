package main

// A list's apps (Apps) and the apps on this Mac to add from ("On this computer"). Apps from
// Homebrew are in homebrew.go.

import (
	"cmp"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"extrablocker/core"
)

type AppItem struct {
	Key, Name, Detail string
	Cask              string // the Homebrew name, when added from Homebrew
	Icon              string // what AppIcon needs to find the icon
	Robust            bool
	Late              bool // closed and not stopped, also when Santa is used
}

func appItem(ap core.AppRule) AppItem {
	detail, robust := kindDetail(ap.Kind, ap.TeamID), ap.Robust()
	if ap.Protected() {
		detail, robust = T("app.protected"), false
	}
	// Icon is what AppIcon needs: the app's path, or else its bundle ID or name.
	return AppItem{Key: ap.Key(), Name: ap.Name, Detail: detail, Icon: cmp.Or(ap.Path, ap.BundleID, ap.Name), Cask: ap.Cask, Robust: robust}
}

// kindDetail says what an app's rule holds on to, for the app lists.
func kindDetail(kind core.AppKind, teamID string) string {
	switch kind {
	case core.KindTeamID:
		return T("app.team", "team", teamID)
	case core.KindPath:
		return T("app.path")
	case core.KindPlatform:
		return "Apple"
	case core.KindUnsigned:
		return T("app.unsigned")
	}
	return T("app.signed", "team", teamID)
}

// Candidate is an app on this Mac that can be added to a list.
type Candidate struct {
	Name, Path, TeamID, BundleID, Kind, Detail string
}

func (a *App) AddApp(id string, c Candidate) Result {
	rule := core.AppRule{ID: core.NewID(), Name: c.Name, TeamID: c.TeamID, BundleID: c.BundleID, Path: c.Path, Kind: core.AppKind(c.Kind)}
	return a.addAppRule(id, rule, T("msg.appAdded", "name", c.Name))
}

// addAppRule adds an app to a list, from the computer or from Homebrew. The apps a
// person needs to get the computer back are never added.
func (a *App) addAppRule(id string, rule core.AppRule, ok string) Result {
	if rule.Protected() {
		return Result{Message: T("msg.appProtected", "name", appName(rule.BundleID))}
	}
	return a.changeList(id, func(l *core.List) error {
		if slices.ContainsFunc(l.Apps, func(ap core.AppRule) bool { return ap.Key() == rule.Key() }) {
			return errors.New(T("msg.exists", "name", rule.Name))
		}
		l.Apps = append(l.Apps, rule)
		return nil
	}, ok)
}

func (a *App) RemoveApp(id, key string) Result {
	return a.changeList(id, func(l *core.List) error {
		if i := slices.IndexFunc(l.Apps, func(ap core.AppRule) bool { return ap.Key() == key }); i >= 0 {
			l.Apps = slices.Delete(l.Apps, i, i+1)
		}
		return nil
	}, T("msg.appRemoved"))
}

// readApp is an app's details and the version of the app they were read from.
type readApp struct {
	size int64
	mod  time.Time
	c    Candidate
}

// InstalledApps lists the apps on this Mac with their signatures (read-only). The
// folders are read every time, so an app that is gone leaves the list, but an app's
// signature only once per version. The details are in the language in use.
func (a *App) InstalledApps() []Candidate {
	out := []Candidate{}
	if runtime.GOOS != "darwin" {
		return out
	}
	a.mu.Lock()
	before := a.read
	a.mu.Unlock()
	read := map[string]readApp{}
	seen := map[string]bool{}
	for _, path := range installedAppPaths() {
		info, ok := appInfo(path)
		if !ok {
			continue
		}
		r, known := before[path]
		if !known || r.size != info.Size() || !r.mod.Equal(info.ModTime()) {
			r = readApp{info.Size(), info.ModTime(), candidateAt(path)}
		}
		read[path] = r
		// Never blocked, so not offered. The same app in two folders is one rule.
		rule := core.AppRule{Kind: core.AppKind(r.c.Kind), Name: r.c.Name, Path: r.c.Path, TeamID: r.c.TeamID, BundleID: r.c.BundleID}
		if rule.Protected() || seen[rule.Key()] {
			continue
		}
		seen[rule.Key()] = true
		c := r.c
		c.Detail = kindDetail(core.AppKind(c.Kind), c.TeamID)
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	a.mu.Lock()
	a.apps, a.read = slices.Clone(out), read
	a.mu.Unlock()
	return out
}

// appInfo is the file that says what an app is. A folder without one is what is left
// of an app that was uninstalled. An app from the iPhone or iPad has it in a wrapper.
func appInfo(app string) (os.FileInfo, bool) {
	for _, p := range []string{"Contents/Info.plist", "WrappedBundle/Info.plist"} {
		if info, err := os.Stat(filepath.Join(app, p)); err == nil {
			return info, true
		}
	}
	return nil, false
}

// systemApps is where macOS keeps Apple's own apps. Finder shows them in Applications.
const systemApps = "/System/Applications"

// installedAppPaths are the apps a person opens: in the two Applications folders, in
// folders inside them (CrossOver's bottles are two folders down), and Apple's own.
func installedAppPaths() []string {
	home, _ := os.UserHomeDir()
	var paths []string
	for _, dir := range []string{"/Applications", filepath.Join(home, "Applications"), systemApps} {
		paths = append(paths, appsUnder(dir, 2)...)
	}
	return paths
}

// appsUnder finds the apps in dir and in folders down to depth, never inside an app.
// Names starting with a dot are hidden helpers, not apps a person opens.
func appsUnder(dir string, depth int) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var paths []string
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		switch {
		case strings.HasPrefix(e.Name(), "."):
		case strings.HasSuffix(e.Name(), ".app"):
			paths = append(paths, path)
		case e.IsDir() && depth > 0:
			paths = append(paths, appsUnder(path, depth-1)...)
		}
	}
	return paths
}

// candidateAt reads what a block rule for the app at path needs. An app in CrossOver
// runs as Wine, so it can only be held by its path.
func candidateAt(path string) Candidate {
	c := Candidate{Name: strings.TrimSuffix(filepath.Base(path), ".app"), Path: path}
	if strings.HasPrefix(path, systemApps+"/") {
		// Apple's apps have a file name in English and a name in every language.
		if name := strings.TrimSuffix(displayName(path), ".app"); name != "" {
			c.Name = name
		}
	}
	kind := core.KindPath
	if !strings.Contains(path, "/CrossOver/") {
		sig := readSignature(path)
		c.BundleID, c.TeamID = sig.bundleID, sig.teamID
		switch {
		case sig.apple && sig.bundleID != "":
			kind = core.KindPlatform
		case sig.teamID != "" && sig.bundleID != "":
			kind = core.KindSigningID
		default:
			kind = core.KindUnsigned
		}
	}
	c.Kind, c.Detail = string(kind), kindDetail(kind, c.TeamID)
	return c
}

// signature is what codesign says about an app.
type signature struct {
	bundleID, teamID string
	apple            bool // signed by Apple as one of its own apps
}

func readSignature(app string) signature {
	var sig signature
	out, _ := exec.Command("/usr/bin/codesign", "-dv", "--verbose=2", app).CombinedOutput()
	for _, line := range strings.Split(string(out), "\n") {
		if v, ok := strings.CutPrefix(line, "Identifier="); ok {
			sig.bundleID = v
		}
		if v, ok := strings.CutPrefix(line, "TeamIdentifier="); ok && v != "not set" {
			sig.teamID = v
		}
		// Apple's own apps are signed by Apple ("Software Signing") and carry no
		// team ID. Their rules are "platform:" and the bundle ID.
		if line == "Authority=Software Signing" {
			sig.apple = true
		}
	}
	return sig
}

// appName is the name of an app that is never blocked, as macOS shows it in the
// person's language.
func appName(bundleID string) string {
	if s := T("appName." + bundleID); s != "appName."+bundleID {
		return s
	}
	return core.ProtectedApps[bundleID]
}
