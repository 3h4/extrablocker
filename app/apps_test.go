package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"extrablocker/core"
	"extrablocker/store"
)

func TestAppsNeededToRecoverCannotBeAdded(t *testing.T) {
	f := &store.File{Path: filepath.Join(t.TempDir(), "policy.json")}
	p := core.EnsureDNSList(core.Policy{Version: 1, Lists: []core.List{core.NewList("list-1", "Kväll", "#000000")}})
	if err := f.Save(p); err != nil {
		t.Fatal(err)
	}
	a := &App{st: f, sim: "now"}
	for _, c := range []Candidate{
		{Name: "Terminal", Kind: "platform", BundleID: "com.apple.Terminal"},
		{Name: "Systeminställningar", Kind: "platform", BundleID: "com.apple.systempreferences"},
		{Name: "Aktivitetskontroll", Kind: "platform", BundleID: "com.apple.ActivityMonitor"},
	} {
		r := a.AddApp("list-1", c)
		if r.OK || !strings.Contains(r.Message, "blockeras aldrig") {
			t.Errorf("%s: %+v", c.Name, r)
		}
	}
	if r := a.AddApp("list-1", Candidate{Name: "Musik", Kind: "platform", BundleID: "com.apple.Music"}); !r.OK {
		t.Errorf("Music is an ordinary app: %+v", r)
	}
	// One that came in through the text file is shown as never blocked.
	p, _ = f.Load()
	p.Lists[0].Apps = append(p.Lists[0].Apps, core.AppRule{ID: "x", Name: "Terminal", Kind: core.KindPlatform, BundleID: "com.apple.Terminal"})
	_ = f.Save(p)
	for _, item := range a.List("list-1").AppItems {
		if item.Name == "Terminal" && (item.Robust || !strings.Contains(item.Detail, "Blockeras aldrig")) {
			t.Errorf("Terminal from the text file: %+v", item)
		}
	}
}

func TestAppsNote(t *testing.T) {
	for _, c := range []struct{ goos, mode, want string }{
		{"darwin", store.ModeService, ""},
		{"darwin", store.ModePractice, T("apps.trial")},
		{"darwin", store.ModeTrial, T("apps.trial")},
		{"linux", store.ModeService, T("apps.macOnly")},
		{"windows", store.ModePractice, T("apps.macOnly")},
	} {
		if got := appsNote(c.goos, c.mode); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.goos, c.mode, got, c.want)
		}
	}
}

// fakeApp makes an app bundle with the file that says what it is.
func fakeApp(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(path, "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "Contents", "Info.plist"), []byte("<plist/>"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestInstalledAppsFollowTheComputer(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the apps on a Mac")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	apps := filepath.Join(home, "Applications")
	fakeApp(t, filepath.Join(apps, "Eb Test.app"))
	fakeApp(t, filepath.Join(apps, "Eb Folder", "Eb Nested.app"))
	fakeApp(t, filepath.Join(apps, "CrossOver", "Steam", "Eb Game.app"))
	fakeApp(t, filepath.Join(apps, "Eb Test.app", "Contents", "Eb Inside.app"))
	fakeApp(t, filepath.Join(apps, ".Eb Hidden.app"))
	if err := os.MkdirAll(filepath.Join(apps, "Eb Gone.app"), 0o755); err != nil { // what an uninstall can leave
		t.Fatal(err)
	}
	f := &store.File{Path: filepath.Join(t.TempDir(), "policy.json")}
	if err := f.Save(core.EnsureDNSList(core.Policy{Version: 1, Lists: []core.List{core.NewList("list-1", "Kväll", "#000000")}})); err != nil {
		t.Fatal(err)
	}
	a := &App{st: f, sim: "now"}
	find := func(name string) *Candidate {
		list := a.InstalledApps()
		if i := slices.IndexFunc(list, func(c Candidate) bool { return c.Name == name }); i >= 0 {
			return &list[i]
		}
		return nil
	}
	for _, name := range []string{"Eb Test", "Eb Nested", "Eb Game"} {
		if find(name) == nil {
			t.Errorf("%s is missing", name)
		}
	}
	for _, name := range []string{"Eb Gone", "Eb Inside", ".Eb Hidden"} {
		if find(name) != nil {
			t.Errorf("%s must not be listed", name)
		}
	}
	// Apple's own are there, but not the ones that are never blocked.
	ids := map[string]bool{}
	for _, c := range a.InstalledApps() {
		ids[c.BundleID] = true
	}
	if !ids["com.apple.PhotoBooth"] || !ids["com.apple.AppStore"] || !ids["com.apple.Music"] {
		t.Error("Apple's own apps are missing")
	}
	for id := range core.ProtectedApps {
		if ids[id] {
			t.Errorf("%s is never blocked and must not be offered", id)
		}
	}
	// Uninstalled: gone from the computer's apps, still blocked.
	if r := a.AddApp("list-1", *find("Eb Test")); !r.OK {
		t.Fatal(r.Message)
	}
	if err := os.RemoveAll(filepath.Join(apps, "Eb Test.app")); err != nil {
		t.Fatal(err)
	}
	if find("Eb Test") != nil {
		t.Error("an uninstalled app is still offered")
	}
	if items := a.List("list-1").AppItems; len(items) != 1 || items[0].Name != "Eb Test" {
		t.Errorf("a blocked app must stay blocked when it is uninstalled: %+v", items)
	}
}

func TestAppsThatSantaCannotStop(t *testing.T) {
	var w santaWatch
	w.setLeft([]string{"teamid LEFT"})
	for _, c := range []struct {
		app  core.AppRule
		late bool
	}{
		{core.AppRule{Kind: core.KindSigningID, TeamID: "T", BundleID: "a.b"}, false},
		{core.AppRule{Kind: core.KindTeamID, TeamID: "LEFT"}, true},
		{core.AppRule{Kind: core.KindPath, Path: "/x/CrossOver/Steam.app"}, true},
		{core.AppRule{Kind: core.KindUnsigned, Path: "/x"}, true},
		{core.AppRule{Kind: core.KindPlatform, BundleID: "com.apple.Terminal"}, false}, // never blocked at all
	} {
		if got := w.late(c.app); got != c.late {
			t.Errorf("%+v: %v", c.app, got)
		}
	}
}

// The script that Terminal opens, with a stand-in for Homebrew at an awkward path.
func TestSantaCommandRunsHomebrew(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no sh")
	}
	dir := filepath.Join(t.TempDir(), "it's here")
	brew := filepath.Join(dir, "brew")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(brew, []byte("#!/bin/sh\necho \"ran $*\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	path, err := writeSantaCommand(dir, brew, "It's done.")
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(path).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "$ brew install --cask santa\n") || !strings.Contains(string(out), "ran install --cask santa\n\nIt's done.\n") {
		t.Fatalf("%v:\n%s", err, out)
	}
}

func TestNothingIsInstalledInDevelopment(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS only")
	}
	old := openOnMac
	defer func() { openOnMac = old }()
	openOnMac = func(target string) error { t.Errorf("opened %s", target); return nil }
	a := &App{st: &store.File{Path: filepath.Join(t.TempDir(), "policy.json")}}
	if r := a.InstallSanta(); r.OK || r.Message != T("santa.dev") {
		t.Errorf("%+v", r)
	}
}
