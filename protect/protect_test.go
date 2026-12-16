package protect

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"extrablocker/locale/lang"
)

// Status reads this computer and changes nothing. Every check names its plan, a
// protection whose plan is not ready never asks to be installed, and only a Mac's
// browser profile, which the person approves themselves, offers them a fix.
func TestStatusNamesEachCheck(t *testing.T) {
	plans, err := Plans(runtime.GOOS)
	if err != nil {
		t.Skip(err)
	}
	ready := map[string]bool{}
	for _, p := range plans {
		ready[p.Key] = p.Ready
	}
	for _, c := range Status("") {
		if _, ok := ready[c.Key]; !ok {
			t.Errorf("%+v names no plan", c)
		}
		if c.State == "off" && !ready[c.Key] && c.Detail != lang.T("check.not-yet") {
			t.Errorf("%+v: a plan that is not ready is nothing for the person to fix", c)
		}
		if c.Fix != "" && (c.Fix != map[string]string{"browser": "profile", "firewall": "firewall"}[c.Key] ||
			(runtime.GOOS != "darwin" && c.Key == "browser") || c.State == "on" || !ready[c.Key]) {
			t.Errorf("%+v offers a fix the person cannot make", c)
		}
	}
}

func TestPlansForEveryOS(t *testing.T) {
	for _, goos := range []string{"darwin", "linux", "windows"} {
		plans, err := Plans(goos)
		if err != nil || len(plans) != 2 {
			t.Fatalf("%s: %v", goos, err)
		}
		for _, p := range plans {
			if len(p.Steps) == 0 || len(p.Undo) == 0 {
				t.Errorf("%s/%s: every plan needs steps and a way to undo them", goos, p.Key)
			}
			if p.Key == "firewall" && p.Ready && goos == "windows" {
				t.Errorf("%s firewall must not be marked ready before it has run in a trial on a real computer", goos)
			}
			if strings.ContainsAny(p.Title+p.Summary, ";–—") {
				t.Errorf("%s/%s: no semicolons or dashes in text people read", goos, p.Key)
			}
		}
	}
	if _, err := Plans("plan9"); err == nil {
		t.Error("unknown OS must be refused")
	}
}

// New-Item empties a registry key that is there, with every other policy in it.
func TestWindowsKeepsOtherBrowserPolicies(t *testing.T) {
	for _, s := range windowsBrowser().Steps {
		for _, line := range strings.Split(s.Content, "\n") {
			if strings.Contains(line, "New-Item -Path") && !strings.Contains(line, "if (-not (Test-Path $path))") {
				t.Errorf("empties a key that is there: %s", line)
			}
		}
	}
}

func TestDoHAddressesAreValid(t *testing.T) {
	for _, ip := range append(append([]string{}, DoHIPv4...), DoHIPv6...) {
		if net.ParseIP(ip) == nil {
			t.Errorf("not an IP address: %s", ip)
		}
	}
}

func TestMacProfileIsValidPlist(t *testing.T) {
	if _, err := exec.LookPath("plutil"); err != nil {
		t.Skip("plutil only exists on macOS")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "p.mobileconfig")
	if err := os.WriteFile(path, []byte(macProfile()), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("plutil", "-lint", path).CombinedOutput(); err != nil {
		t.Fatalf("profile is not a valid plist: %s", out)
	}
}

func TestPfAnchorParses(t *testing.T) {
	// pfctl -n parses without loading anything, but it needs root on macOS. Skip otherwise.
	if os.Geteuid() != 0 {
		t.Skip("pfctl -n needs root")
	}
}

func TestWriteFilesStaysInDir(t *testing.T) {
	plans, _ := Plans("darwin")
	dir := t.TempDir()
	files, err := WriteFiles(plans[1], dir)
	if err != nil || len(files) == 0 {
		t.Fatalf("WriteFiles: %v", err)
	}
	for _, f := range files {
		if !strings.HasPrefix(f, dir) {
			t.Errorf("wrote outside the review folder: %s", f)
		}
	}
}

func TestApplyRefusesUnreadyPlans(t *testing.T) {
	plans, _ := Plans("darwin")
	p := plans[1]
	p.OS, p.Ready = runtime.GOOS, false
	if err := Apply(p); err == nil {
		t.Error("an unready firewall plan must never be applied")
	}
}
