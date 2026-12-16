package main

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"extrablocker/install"
)

// `extrablocker stop` empties the firewall. Both start and installing again are the way
// back, so both load it again, and a trial installation in a folder leaves it alone.
func TestStartAndInstallLoadTheFirewallAgain(t *testing.T) {
	admin, run, reload := isAdmin, runPlan, reloadFirewall
	defer func() { isAdmin, runPlan, reloadFirewall = admin, run, reload }()
	from, exe := t.TempDir(), ""
	if runtime.GOOS == "windows" {
		exe = ".exe"
	}
	for _, n := range []string{"extrablocker", "extrablockerd"} {
		if err := os.WriteFile(filepath.Join(from, n+exe), nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	installing := func(root string) error {
		return cmdInstall(args{flags: map[string]string{"from": from, "root": root}, bools: map[string]bool{"yes": true}})
	}
	for _, c := range []struct {
		name string
		do   func() error
		want string
	}{
		{"start", cmdStart, "service, firewall"},
		{"install", func() error { return installing("") }, "service, firewall"},
		{"install in a folder", func() error { return installing(t.TempDir()) }, "service"},
	} {
		did := ""
		isAdmin = func() bool { return true }
		runPlan = func(install.Plan, install.Options, io.Writer) error { did = "service"; return nil }
		reloadFirewall = func() (bool, error) { did += ", firewall"; return true, nil }
		if err := c.do(); err != nil || did != c.want {
			t.Errorf("%s: did %q, want %q (%v)", c.name, did, c.want, err)
		}
	}
}

// The installer's own window on Windows closes with the program, also after an error. So
// the scripts must ask it to wait, and only for a window that closes.
func TestWindowsScriptsKeepTheWindowOpen(t *testing.T) {
	line := func(file, with string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("..", "..", file))
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range strings.Split(string(data), "\n") {
			if strings.Contains(l, with) {
				return l
			}
		}
		t.Fatalf("%s has no line with %s", file, with)
		return ""
	}
	if l := line("install.ps1", "-Verb RunAs"); !strings.Contains(l, "'--pause'") {
		t.Errorf("the administrator's window: %s", l)
	}
	if l := line("install.ps1", "param([string]$From"); !strings.Contains(l, "[switch]$Pause") {
		t.Errorf("Install.cmd cannot ask for it: %s", l)
	}
	if l := line("install.ps1", "if ($Pause)"); !strings.Contains(l, "'--pause'") {
		t.Errorf("Install.cmd as an administrator: %s", l)
	}
	if l := line("packaging/windows/Install.cmd", "install.ps1"); !strings.HasSuffix(strings.TrimSpace(l), " -Pause") {
		t.Errorf("Install.cmd: %s", l)
	}
	if a := parseArgs([]string{"install", "--pause", "--from", "x"}); !a.bools["pause"] || a.flags["from"] != "x" {
		t.Errorf("the option: %+v", a)
	}
}
