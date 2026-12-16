package protect

// Installing the firewall on a Mac for good: `extrablocker protect apply --firewall`,
// which the app runs through the system's administrator dialog.
//
// While the rules are loaded a stopped Extra Blocker means no DNS at all, so the install
// makes the same checks as a trial before it changes anything, and the same checks
// again with the rules loaded. If one fails afterwards the anchor is emptied and the
// plan's files are removed at once.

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

// InstallFirewall installs the firewall plan on this Mac, as an administrator.
func InstallFirewall(out io.Writer) error {
	if runtime.GOOS != "darwin" {
		return errors.New(lang.T("try.err.macOnlyInstall"))
	}
	if !admin.Is() {
		return errors.New(lang.T("try.err.admin", "command", "sudo extrablocker protect apply --firewall"))
	}
	return NewMacTrial(0, out).Install()
}

// macFirewallFiles are what the plan writes, and what a failed install removes.
var macFirewallFiles = []string{macAnchorPath, macPFConf, macPFPlist}

// Install writes the plan, loads it through its launchd job and checks that DNS still
// works. It returns with the firewall loaded, or with nothing of it left.
func (t *MacTrial) Install() error {
	if !macFirewallReady {
		return errors.New(lang.T("try.err.notReady"))
	}
	if err := t.refuse(); err != nil {
		return err
	}
	fmt.Fprintln(t.Out, lang.T("try.beforeInstall"))
	if err := t.dnsWorks(); err != nil {
		return errors.New(lang.T("try.err.worse", "problem", err.Error()))
	}
	plan := macFirewall(DefaultOptions())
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
	loaded := t.anchorLoaded()
	for i := 0; i < 10 && !loaded; i++ {
		_, _ = t.Run.Run(5*time.Second, t.Tools.Sleep, "0.5")
		loaded = t.anchorLoaded()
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

// undoInstall empties the anchor, stops the job and removes the plan's files. Like a
// trial's end it does not reload /etc/pf.conf, since an empty anchor does nothing.
func (t *MacTrial) undoInstall(why string) error {
	t.bad(why)
	_, _ = t.pfctl("-a", macAnchorName, "-F", "all")
	_, _ = t.Run.Run(20*time.Second, t.Tools.Launchctl, "bootout", "system", t.path(macPFPlist))
	t.removeFirewallFiles()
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
