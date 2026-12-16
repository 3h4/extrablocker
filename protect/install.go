package protect

// Installing the firewall on a Mac for good: `extrablocker protect apply --firewall`,
// which the app runs through the system's administrator dialog.
//
// While the rules are loaded a stopped Extra Blocker means no DNS at all, so the install
// makes the same checks as a trial before it changes anything, and the same checks
// again with the rules loaded. If one fails afterwards the anchor is emptied and the
// plan's files are removed at once. An installation that is not in use is loaded again,
// and one that has lost a file is replaced.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"time"

	"extrablocker/admin"
	"extrablocker/locale/lang"
)

// InstallFirewall installs the firewall plan on this computer, as an administrator.
func InstallFirewall(out io.Writer) error {
	if runtime.GOOS == "windows" {
		return errors.New(lang.T("try.err.macOnlyInstall"))
	}
	if !admin.Is() {
		return errors.New(lang.T("try.err.admin", "command", "sudo extrablocker protect apply --firewall"))
	}
	if runtime.GOOS == "linux" {
		return newNftInstall(out).Install() // see install_nft.go
	}
	return NewMacTrial(0, out).Install()
}

// macFirewallFiles are what the plan writes, and what a failed install removes.
var macFirewallFiles = []string{macAnchorPath, macPFConf, macPFPlist}

// MacFirewallFiles are the files of an installed firewall, and its launchd job, for the
// uninstaller. The job loads the rules at every start, so without Extra Blocker a job
// left behind would mean no DNS from the next restart on.
func MacFirewallFiles() (job string, files []string) { return macPFPlist, macFirewallFiles }

// Install writes the plan, loads it through its launchd job and checks that DNS still
// works. It returns with the firewall loaded, or with nothing of it left.
func (t *MacTrial) Install() error {
	if !macFirewallReady {
		return errors.New(lang.T("try.err.notReady"))
	}
	if err := t.free(); err != nil {
		return err
	}
	if t.installed() {
		if t.loaded() {
			return errors.New(lang.T("try.err.installed", "path", macAnchorPath))
		}
		if err := t.Reload(); err != nil {
			return err
		}
		fmt.Fprintln(t.Out, lang.T("try.installed"))
		return nil
	}
	if err := t.fits(); err != nil {
		return err
	}
	fmt.Fprintln(t.Out, lang.T("try.beforeInstall"))
	if err := t.dnsWorks(); err != nil {
		return errors.New(lang.T("try.err.worse", "problem", err.Error()))
	}
	// What may be left of an installation that has lost a file. An upgrade of macOS can
	// take the one in /etc/pf.anchors, and launchd does not start a job it still has.
	t.takeAway()
	plan := macFirewall()
	for _, s := range plan.Steps {
		if s.Path == "" {
			continue
		}
		if err := t.write(s.Path, s.Content, 0o644); err != nil {
			t.removeFirewallFiles()
			return err
		}
	}
	if out, err := t.pfctl("-n", "-f", t.path(macPFConf)); err != nil {
		t.removeFirewallFiles()
		return errors.New(lang.T("try.err.pfRejects", "reason", firstLine(out, err)))
	}
	if out, err := t.Run.Run(20*time.Second, t.Tools.Launchctl, "bootstrap", "system", t.path(macPFPlist)); err != nil {
		t.removeFirewallFiles()
		return errors.New(lang.T("try.err.loadJob", "reason", firstLine(out, err)))
	}
	// The job loads the rules at once. Give it a few seconds before looking.
	loaded := t.loaded()
	for i := 0; i < 10 && !loaded; i++ {
		_, _ = t.Run.Run(5*time.Second, t.Tools.Sleep, "0.5")
		loaded = t.loaded()
	}
	if !loaded {
		return t.undoInstall(lang.T("try.err.anchorEmpty", "anchor", macAnchorName))
	}
	t.ok(lang.T("try.ok.anchor", "anchor", macAnchorName))
	if err := t.dnsWorks(); err != nil {
		return t.undoInstall(err.Error())
	}
	fmt.Fprintln(t.Out, lang.T("try.installed"))
	return nil
}

// ReloadFirewall loads an installed firewall again after `extrablocker stop`, which
// empties it. It says whether there was anything to load. On Linux the rules follow the
// service by themselves (see install_nft.go).
func ReloadFirewall() (bool, error) {
	if runtime.GOOS != "darwin" {
		return false, nil
	}
	t := NewMacTrial(0, io.Discard)
	if !t.installed() || t.loaded() {
		return false, nil
	}
	return true, t.Reload()
}

func (t *MacTrial) installed() bool {
	for _, p := range macFirewallFiles {
		if !t.exists(p) {
			return false
		}
	}
	return true
}

func (t *MacTrial) loaded() bool {
	inUse, _ := macRulesInUse(func(_ string, args ...string) (string, bool) {
		out, err := t.pfctl(args...)
		return out, err == nil
	})
	return inUse
}

// Reload loads the rules of an installed firewall as its job does at startup, with the same
// checks before and after as an install. If DNS stops working the anchor is emptied. The
// files stay, so the next startup loads the rules again.
func (t *MacTrial) Reload() error {
	if t.Running() {
		return errors.New(lang.T("try.err.running"))
	}
	// A service that has just started may not have pointed every network service here yet.
	err := t.fits()
	for i := 0; i < 20 && (err != nil || t.Healthy() != nil); i++ {
		_, _ = t.Run.Run(5*time.Second, t.Tools.Sleep, "0.5")
		err = t.fits()
	}
	if err != nil {
		return err
	}
	if err := t.dnsWorks(); err != nil {
		return errors.New(lang.T("try.err.worse", "problem", err.Error()))
	}
	if out, err := t.pfctl("-n", "-f", t.path(macPFConf)); err != nil {
		return errors.New(lang.T("try.err.pfRejects", "reason", firstLine(out, err)))
	}
	if out, err := t.pfctl("-f", t.path(macPFConf)); err != nil {
		return errors.New(lang.T("try.err.pfLoad", "reason", firstLine(out, err)))
	}
	err = nil
	if out, perr := t.pfctl("-E"); perr != nil {
		err = errors.New(lang.T("try.err.pfEnable", "reason", firstLine(out, perr)))
	} else if !t.loaded() {
		err = errors.New(lang.T("try.err.anchorEmpty", "anchor", macAnchorName))
	} else {
		t.ok(lang.T("try.ok.anchor", "anchor", macAnchorName))
		err = t.dnsWorks()
	}
	if err != nil {
		_, _ = t.pfctl("-a", macAnchorName, "-F", "all")
		t.bad(err.Error())
	}
	return err
}

// takeAway empties the anchor, stops the job and removes the plan's files. Like a
// trial's end it does not reload /etc/pf.conf, since an empty anchor does nothing.
func (t *MacTrial) takeAway() {
	_, _ = t.pfctl("-a", macAnchorName, "-F", "all")
	_, _ = t.Run.Run(20*time.Second, t.Tools.Launchctl, "bootout", "system/"+macPFLabel)
	t.removeFirewallFiles()
}

func (t *MacTrial) undoInstall(why string) error {
	t.bad(why)
	t.takeAway()
	var left []string
	if t.anchorLoaded() {
		left = append(left, lang.T("try.left.rules", "anchor", macAnchorName))
	}
	for _, p := range macFirewallFiles {
		if t.exists(p) {
			left = append(left, p)
		}
	}
	if len(left) > 0 {
		return errors.New(lang.T("try.err.installLeft", "problem", why, "left", strings.Join(left, ", ")))
	}
	return errors.New(lang.T("try.err.installUndone", "problem", why))
}

func (t *MacTrial) removeFirewallFiles() {
	for _, p := range macFirewallFiles {
		_ = os.Remove(t.path(p))
	}
}
