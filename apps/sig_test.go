package apps

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// codesignSays is what Apple's codesign reports for a program: the reference the
// reader must agree with.
func codesignSays(t *testing.T, path string) (id, team string, adhoc bool, ok bool) {
	t.Helper()
	out, err := exec.Command("/usr/bin/codesign", "-dv", "--verbose=2", path).CombinedOutput()
	if err != nil {
		return "", "", false, false
	}
	for _, line := range strings.Split(string(out), "\n") {
		if v, found := strings.CutPrefix(line, "Identifier="); found {
			id = v
		}
		if v, found := strings.CutPrefix(line, "TeamIdentifier="); found && v != "not set" {
			team = v
		}
		if strings.HasPrefix(line, "Signature=adhoc") {
			adhoc = true
		}
	}
	return id, team, adhoc, id != ""
}

// Every app on this Mac, Apple's and others', read the same as codesign reads it.
func TestIdentityAgreesWithCodesign(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS programs")
	}
	var programs []string
	for _, dir := range []string{"/Applications", "/Applications/Utilities", "/System/Applications", "/System/Applications/Utilities"} {
		apps, _ := filepath.Glob(filepath.Join(dir, "*.app"))
		for _, app := range apps {
			bins, _ := filepath.Glob(filepath.Join(app, "Contents", "MacOS", "*"))
			if len(bins) > 0 {
				programs = append(programs, bins[0])
			}
		}
	}
	// A Go program from this project: signed ad hoc by the linker.
	if exe, err := os.Executable(); err == nil {
		programs = append(programs, exe)
	}
	if len(programs) < 10 {
		t.Skip("too few apps here to compare")
	}
	compared := 0
	for _, p := range programs {
		id, team, adhoc, ok := codesignSays(t, p)
		if !ok {
			continue
		}
		got, err := ReadIdentity(p)
		if err != nil {
			t.Errorf("%s: %v (codesign: %s %s)", p, err, id, team)
			continue
		}
		if got.ID != id || got.Team != team || got.AdHoc != adhoc {
			t.Errorf("%s: read %+v, codesign says %q %q adhoc=%v", p, got, id, team, adhoc)
		}
		compared++
	}
	t.Logf("%d programs agree with codesign", compared)
}

func TestAppleProgramsAreRecognised(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS programs")
	}
	for path, want := range map[string]string{
		"/Applications/Safari.app/Contents/MacOS/Safari":                          "com.apple.Safari", // a link into a cryptex
		"/System/Applications/Calculator.app/Contents/MacOS/Calculator":           "com.apple.calculator",
		"/System/Applications/Utilities/Terminal.app/Contents/MacOS/Terminal":     "com.apple.Terminal",
		"/System/Applications/System Settings.app/Contents/MacOS/System Settings": "com.apple.systempreferences",
	} {
		if _, err := os.Stat(path); err != nil {
			continue
		}
		id, err := ReadIdentity(path)
		if err != nil || id.ID != want || !id.Apple || id.Team != "" {
			t.Errorf("%s: %+v %v", path, id, err)
		}
	}
	exe, _ := os.Executable()
	if id, err := ReadIdentity(exe); err == nil && id.Apple {
		t.Errorf("an ad hoc test program counts as Apple's: %+v", id)
	}
}

func TestReadIdentityRefusesWhatIsNotAProgram(t *testing.T) {
	dir := t.TempDir()
	text := filepath.Join(dir, "script.sh")
	_ = os.WriteFile(text, []byte("#!/bin/sh\necho hi\n"), 0o755)
	if _, err := ReadIdentity(text); err == nil {
		t.Error("a shell script has no code signature")
	}
	if _, err := ReadIdentity(filepath.Join(dir, "missing")); err == nil {
		t.Error("a missing file")
	}
	if _, err := parseSignature([]byte{0xfa, 0xde, 0x0c, 0xc0, 0, 0, 0, 20, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0xff, 0xff}); err == nil {
		t.Error("a code directory pointing outside the signature")
	}
}
