// Package santa is what Extra Blocker knows about Santa, North Pole Security's binary
// authorization system for macOS, which can stop the apps in the lists from starting.
//
// Santa is an optional program that the person installs. This package asks it whether
// it runs and adds, checks and removes block rules. It never changes Santa's mode:
// Lockdown would stop every app that has no allow rule, which would break the computer.
package santa

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"extrablocker/core"
)

// Ctl is Santa's command, a link its installer makes.
const Ctl = "/usr/local/bin/santactl"

// App is where Santa's installer puts the app.
const App = "/Applications/Santa.app"

// States of Santa.
const (
	Missing = "missing" // not installed
	Waiting = "waiting" // installed, but the daemon does not answer: the system
	// extension or Full Disk Access is not approved yet, or it is starting
	Running = "running"
)

// Runner runs a command with a time limit. Tests stand in for it.
type Runner func(timeout time.Duration, name string, args ...string) (string, error)

// Stat stands in for os.Stat in tests.
var Stat = os.Stat

// Installed says whether Santa's command is there.
func Installed() bool {
	_, err := Stat(Ctl)
	return err == nil
}

// Status asks Santa whether it runs. It needs no administrator rights.
func Status(run Runner) string {
	if !Installed() {
		return Missing
	}
	out, err := run(5*time.Second, Ctl, "status", "--json")
	if err != nil || !answered(out) {
		return Waiting
	}
	return Running
}

// answered reads `santactl status --json`, which has "daemon" when the daemon answered.
func answered(out string) bool {
	start := strings.Index(out, "{")
	if start < 0 {
		return false
	}
	var v struct {
		Daemon *struct{} `json:"daemon"`
	}
	return json.NewDecoder(strings.NewReader(out[start:])).Decode(&v) == nil && v.Daemon != nil
}

// Rule is the Santa rule for an app, as "<kind> <identifier>". Path and unsigned apps
// cannot be Santa rules and have none, and neither do the apps needed to get the
// computer back.
func Rule(a core.AppRule) (string, bool) {
	switch {
	case a.Protected():
	case a.Kind == core.KindSigningID && a.TeamID != "" && a.BundleID != "":
		return "signingid " + a.TeamID + ":" + a.BundleID, true
	case a.Kind == core.KindTeamID && a.TeamID != "":
		return "teamid " + a.TeamID, true
	case a.Kind == core.KindPlatform && a.BundleID != "":
		return "signingid platform:" + a.BundleID, true
	}
	return "", false
}

// What Santa has for an identifier.
type Found int

const (
	None  Found = iota
	Block       // a block rule like the ones Add makes
	Other       // any other rule: one that allows, or blocks in another way
)

// Check asks Santa which rule it has for an identifier.
func Check(run Runner, rule string) (Found, error) {
	out, err := command(run, rule, "--check")
	switch {
	case err != nil:
		return None, err
	case strings.Contains(out, "No matching rule exists"):
		return None, nil
	case strings.Contains(out, "Blocked (SigningID)"), strings.Contains(out, "Blocked (TeamID)"):
		return Block, nil
	case strings.TrimSpace(out) == "":
		return None, errors.New("santactl did not say which rule there is")
	}
	return Other, nil
}

// Add adds a block rule. Santa shows message when it stops the app.
func Add(run Runner, rule, message string) error {
	_, err := command(run, rule, "--block", "--message", message)
	return err
}

// Remove removes the rule for an identifier.
func Remove(run Runner, rule string) error {
	_, err := command(run, rule, "--remove")
	return err
}

func command(run Runner, rule string, args ...string) (string, error) {
	kind, id, _ := strings.Cut(rule, " ")
	out, err := run(10*time.Second, Ctl, append([]string{"rule", "--" + kind, "--identifier", id}, args...)...)
	if err != nil {
		if line, _, _ := strings.Cut(strings.TrimSpace(out), "\n"); line != "" {
			err = errors.New(line)
		}
	}
	return out, err
}

// Exec runs a command with a time limit and a plain environment. The command is
// killed when the time is up, and a child it left holding the output cannot keep
// Exec waiting either.
func Exec(timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LANG=C", "LC_ALL=C"}
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return "", fmt.Errorf("%s did not answer within %v", filepath.Base(name), timeout)
	}
	return string(out), err
}
