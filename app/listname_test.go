package main

import (
	"path/filepath"
	"testing"

	"extrablocker/core"
	"extrablocker/store"
)

// The default list has its name in the language in use until someone renames it.
func TestDefaultListNameFollowsTheLanguage(t *testing.T) {
	f := &store.File{Path: filepath.Join(t.TempDir(), "policy.json")}
	if err := f.Save(core.EnsureDNSList(core.Policy{Version: 1, Lists: []core.List{core.DefaultList("list-1")}})); err != nil {
		t.Fatal(err)
	}
	a := &App{st: f, sim: "now"}
	defer a.SetLanguage("en")
	name := func() string { return a.State().Lists[0].Name }
	for code, want := range map[string]string{"en": "Addictive sites", "sv": "Beroendeframkallande sidor", "fr": "Sites addictifs"} {
		if a.SetLanguage(code); name() != want {
			t.Errorf("%s: %q, want %q", code, name(), want)
		}
	}
	if r := a.Unlock(); !r.OK {
		t.Fatal(r.Message)
	}
	// Saving the shown name unchanged is no rename.
	a.SetLanguage("sv")
	a.RenameList("list-1", name())
	if a.SetLanguage("en"); name() != "Addictive sites" {
		t.Errorf("an unchanged name stopped following the language: %q", name())
	}
	a.RenameList("list-1", "Nights")
	if a.SetLanguage("sv"); name() != "Nights" {
		t.Errorf("a renamed list: %q", name())
	}
}
