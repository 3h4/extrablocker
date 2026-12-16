package main

// DNS protection: each protection's state, and the one a person turns on by hand, the
// browser profile on a Mac. macOS installs a profile only after the person has
// approved it in System Settings, so the app hands it over, opens the place where it
// waits and lets the guide in dns.js watch for it.

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"extrablocker/protect"
)

// profilesPane is where System Settings lists downloaded profiles, from macOS 13.
// Apple does not document these addresses, so InstallProfile also names the place.
const profilesPane = "x-apple.systempreferences:com.apple.Profiles-Settings.extension"

// openOnMac hands a file or an address to macOS, as a double click does. Tests
// replace it, so that they open nothing.
var openOnMac = func(target string) error { return exec.Command("/usr/bin/open", target).Run() }

// Protections is each protection's state, read without changing anything. The
// guide asks for it every other second until the profile is in.
func (a *App) Protections() []protect.Check {
	firewall := ""
	if st := a.source(); st != nil {
		firewall = st.Status().Firewall
	}
	return protect.Status(firewall)
}

// InstallFirewall installs the firewall through the system's administrator
// dialog, which runs `extrablocker protect apply --firewall`. The command checks that
// Extra Blocker answers before and after loading the rules, and takes them away again
// if DNS stops working. In development mode the interface asks and nothing is installed.
func (a *App) InstallFirewall() Result {
	if runtime.GOOS == "windows" {
		return Result{Message: T("firewall.macOnly")}
	}
	if a.devAdmin() {
		return Result{OK: true, Message: T("firewall.dev")} // the interface has asked
	}
	out, err := elevateFirewall()
	if err != nil {
		if cancelled(out, err) {
			return Result{Message: T("firewall.cancelled")}
		}
		if runtime.GOOS == "linux" {
			return Result{Message: T("firewall.failed", "why", errorWord.ReplaceAllString(lastLine(out), ""))}
		}
		return Result{Message: T("firewall.failed", "why", osascriptError(out))}
	}
	return Result{OK: true, Message: T("firewall.done")}
}

// elevateFirewall runs the install as an administrator. Tests replace it.
var elevateFirewall = func() (string, error) {
	if runtime.GOOS == "linux" {
		return asAdmin("", "protect", "apply", "--firewall", "--lang="+lang().Code)
	}
	return elevate("NO_COLOR=1 "+shellQuote(cliPath())+" protect apply --firewall", T("firewall.prompt"))
}

// errorWord is what the command starts an error with, in the person's language.
var errorWord = regexp.MustCompile(`^\S+ ?[:：]\s*`)

// osascriptError is the command's own last words from osascript's error, which looks
// like "0:123: execution error: what went wrong (1)".
func osascriptError(out string) string {
	if i := strings.LastIndex(out, "execution error: "); i >= 0 {
		out = out[i+len("execution error: "):]
	}
	if i := strings.LastIndex(out, " ("); i > 0 && strings.HasSuffix(out, ")") {
		out = out[:i]
	}
	lines := strings.Split(strings.TrimSpace(out), "\r")
	return strings.TrimSpace(lines[len(lines)-1])
}

// InstallProfile hands the browser profile to macOS and opens System Settings where
// it waits. The person installs it there with an administrator's name and password.
// Nothing is installed before that, and taking it away again needs an administrator.
func (a *App) InstallProfile() Result {
	if runtime.GOOS != "darwin" {
		return Result{Message: T("profile.macOnly")}
	}
	path, err := writeProfile(cacheDir())
	if err != nil {
		return Result{Message: T("profile.writeFailed") + " " + err.Error()}
	}
	quitSettings()
	if err := openOnMac(path); err != nil {
		return Result{Message: T("profile.openFailed") + " " + err.Error()}
	}
	time.Sleep(profileListed)
	_ = openOnMac(profilesPane) // if this fails, the message still says where to look
	stand, open := showBeside, openOnMac
	go func() {
		// Newly started, System Settings may stop at its first page: ask once more.
		if stand() {
			_ = open(profilesPane)
		}
	}()
	return Result{OK: true, Message: T("profile.waiting", "place", profilesPlace())}
}

// profileListed is how long macOS may take to list a profile that is handed over. System
// Settings reads the list when it opens, so too early shows one without the profile.
var profileListed = 3 * time.Second

// These quit System Settings and put the window next to it. Tests replace them.
var (
	quitSettings = closeSettings
	showBeside   = besideSettings
)

// writeProfile writes the browser profile into dir and returns its path. The text
// comes from the installer's own plan, so macOS sees the same profile either way.
func writeProfile(dir string) (string, error) {
	plans, err := protect.Plans("darwin")
	if err != nil {
		return "", err
	}
	for _, p := range plans {
		for _, s := range p.Steps {
			if p.Key != "browser" || !strings.HasSuffix(s.Path, ".mobileconfig") {
				continue
			}
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return "", err
			}
			path := filepath.Join(dir, filepath.Base(s.Path))
			return path, os.WriteFile(path, []byte(s.Content), 0o644)
		}
	}
	return "", errors.New("the plan has no profile")
}

var (
	macMajorOnce sync.Once
	macMajor     int
)

// macMajorVersion is 14 for macOS 14.6, or 0 when it cannot be read. It is read once,
// since State asks every other second while a guide is open.
func macMajorVersion() int {
	macMajorOnce.Do(func() {
		out, _ := exec.Command("/usr/bin/sw_vers", "-productVersion").Output()
		macMajor, _ = strconv.Atoi(strings.Split(strings.TrimSpace(string(out)), ".")[0])
	})
	return macMajor
}

// profilesPlace is where System Settings keeps profiles, in its own words. macOS 15
// moved them from Privacy and Security to General.
func profilesPlace() string {
	major := macMajorVersion()
	switch {
	case major >= 15:
		return T("place.deviceManagement")
	case major == 0 || major >= 13:
		return T("place.privacyProfiles")
	}
	return T("place.profiles")
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	return s[strings.LastIndex(s, "\n")+1:]
}
