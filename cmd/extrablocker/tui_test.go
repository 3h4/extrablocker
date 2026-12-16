package main

import (
	"os"
	"path/filepath"
	"testing"

	"extrablocker/core"
	"extrablocker/store"
)

// press runs a screen of the terminal menu with keys that are already typed.
func press(t *testing.T, keys string, screen func()) {
	t.Helper()
	in, typed, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := typed.WriteString(keys); err != nil {
		t.Fatal(err)
	}
	typed.Close()
	nowhere, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	stdin, stdout := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = in, nowhere
	defer func() {
		os.Stdin, os.Stdout = stdin, stdout
		in.Close()
		nowhere.Close()
	}()
	screen()
}

// The marker stood below the list after the last app was removed, and the next d stopped
// the whole menu.
func TestRemovingAppsFromTheEnd(t *testing.T) {
	s := &store.File{Path: filepath.Join(t.TempDir(), "policy.json")}
	l := core.NewList("list-1", "A", "#000000")
	for _, name := range []string{"One", "Two", "Three"} {
		l.Apps = append(l.Apps, core.AppRule{ID: name, Name: name, Kind: core.KindTeamID, TeamID: name})
	}
	u := &ui{s: s, p: core.Policy{Version: 1, Lists: []core.List{l}}}
	if err := s.Save(u.p); err != nil {
		t.Fatal(err)
	}
	if err := store.PretendInstalled(s); err != nil {
		t.Fatal(err)
	}
	press(t, "jjddq", func() { u.appsScreen("list-1") })
	if apps := u.p.Lists[0].Apps; len(apps) != 1 || apps[0].Name != "One" {
		t.Errorf("left: %+v", apps)
	}
}
