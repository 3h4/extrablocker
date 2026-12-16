package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"extrablocker/protect"
)

// InstallProfile writes the installer's own profile into the person's cache and
// hands it to macOS before it opens System Settings. Nothing is opened for real here.
func TestInstallProfileHandsItToMacOS(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the profile is only for a Mac")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	var opened []string
	old := openOnMac
	wait := profileListed
	profileListed, quitSettings, showBeside = 0, func() {}, func() bool { return false }
	t.Cleanup(func() { openOnMac, profileListed, quitSettings, showBeside = old, wait, closeSettings, besideSettings })
	openOnMac = func(target string) error { opened = append(opened, target); return nil }

	r := (&App{}).InstallProfile()
	if !r.OK || !strings.Contains(r.Message, "Systeminställningar") {
		t.Fatalf("InstallProfile: %+v", r)
	}
	if len(opened) != 2 || opened[1] != profilesPane {
		t.Fatalf("opened %q, want the profile and then %s", opened, profilesPane)
	}
	if !strings.HasPrefix(opened[0], home) || filepath.Ext(opened[0]) != ".mobileconfig" {
		t.Fatalf("the profile must be written in the person's own cache, not %s", opened[0])
	}
	got, err := os.ReadFile(opened[0])
	if err != nil {
		t.Fatal(err)
	}
	plans, err := protect.Plans("darwin")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range plans {
		if p.Key == "browser" && string(got) != p.Steps[0].Content {
			t.Error("the profile must be the installer's own")
		}
	}

	// The guide watches the browser check until it is on.
	found := false
	for _, c := range (&App{}).Protections() {
		found = found || c.Key == "browser"
	}
	if !found {
		t.Error("Protections must have the browser check the guide watches")
	}
}

// In development mode the firewall button installs nothing, and the real install is
// never run.
func TestInstallFirewallInDevelopmentMode(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the firewall is only for a Mac")
	}
	old := elevateFirewall
	t.Cleanup(func() { elevateFirewall = old })
	elevateFirewall = func() (string, error) { t.Fatal("ran the real install"); return "", nil }
	r := (&App{}).InstallFirewall()
	if !r.OK || r.Message != T("firewall.dev") {
		t.Fatalf("got %+v", r)
	}
}

func TestOsascriptError(t *testing.T) {
	out := "0:412: execution error: Före installationen, utan att ändra något:\rError: Extra Blockers resolver svarar inte (1)"
	if got := osascriptError(out); got != "Error: Extra Blockers resolver svarar inte" {
		t.Fatalf("got %q", got)
	}
}
