package protect

import (
	"os"
	"strings"
	"testing"
)

// installMac is a fake Mac whose launchd runs the firewall's job at once, as
// RunAtLoad does, and so loads the anchor.
func installMac(t *testing.T) *fakeMac {
	f := newFakeMac(t)
	f.tools.Launchctl = f.fake("launchctl", `case "$1" in
print) test -e S/job ;;
bootstrap) if [ -e S/job ] || [ -e S/no-bootstrap ]; then exit 5; fi; touch S/job
  if [ ! -e S/job-loads-nothing ]; then echo 'block return out quick on ! lo0 proto udp from any to any port = 53' > S/anchor; fi ;;
bootout) test -e S/job && rm S/job ;;
esac`)
	return f
}

// An install writes the plan, loads it through its job and leaves it in place.
func TestInstallLoadsTheFirewallAndKeepsIt(t *testing.T) {
	f := installMac(t)
	if err := f.trial().Install(); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	if !f.loaded() || !f.flag("job") {
		t.Fatal("the anchor or the job is not there")
	}
	for _, p := range macFirewallFiles {
		if !f.exists(p) {
			t.Errorf("did not write %s", p)
		}
	}
	if f.called("pfctl -n") > f.called("launchctl bootstrap") {
		t.Error("the rules must be checked before they are loaded")
	}
	for _, p := range []string{macTryPlist, macTryToken} {
		if f.exists(p) {
			t.Errorf("an install is not a trial, but wrote %s", p)
		}
	}
}

// An install changes nothing where a trial would refuse to start.
func TestInstallRefusesWithoutChangingAnything(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*fakeMac)
		want  string
	}{
		{"Extra Blocker is not installed", func(f *fakeMac) { os.Remove(f.root + macCommand) }, "install Extra Blocker first"},
		{"the firewall is installed", func(f *fakeMac) { f.file(macPFPlist, "") }, "already installed"},
		{"a trial is on", func(f *fakeMac) { f.file(macTryPlist, "") }, "already running"},
		{"a network service asks elsewhere", func(f *fakeMac) { f.pointing = 1 }, "1 of 2 network services"},
		{"the resolver is silent", func(f *fakeMac) { f.set("resolver-dead") }, "does not answer on 127.0.0.1"},
		{"the resolver cannot reach the internet", func(f *fakeMac) { f.set("no-internet") }, "no answer from the internet"},
		{"pf refuses the rules", func(f *fakeMac) { f.set("unparsable") }, "does not accept"},
		{"launchd refuses the job", func(f *fakeMac) { f.set("no-bootstrap") }, "did not start"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := installMac(t)
			c.setup(f)
			had := map[string]bool{}
			for _, p := range macFirewallFiles {
				had[p] = f.exists(p)
			}
			err := f.trial().Install()
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("want %q, got %v\n%s", c.want, err, f.out.String())
			}
			if f.loaded() {
				t.Error("the anchor is loaded")
			}
			for _, p := range macFirewallFiles {
				if f.exists(p) && !had[p] {
					t.Errorf("left %s", p)
				}
			}
			if strings.ContainsAny(err.Error(), ";–—") {
				t.Errorf("no semicolons or dashes in text people read: %v", err)
			}
		})
	}
}

// If DNS stops working with the rules loaded, or they never load, the install takes
// everything away again at once.
func TestInstallUndoesItselfWhenDNSBreaks(t *testing.T) {
	for _, flag := range []string{"rules-cut-resolver", "job-loads-nothing"} {
		t.Run(flag, func(t *testing.T) {
			f := installMac(t)
			f.set(flag)
			err := f.trial().Install()
			if err == nil || !strings.Contains(err.Error(), "stopped and the anchor is empty") {
				t.Fatalf("got %v\n%s", err, f.out.String())
			}
			if f.loaded() || f.flag("job") {
				t.Error("the anchor or the job is still there")
			}
			for _, p := range macFirewallFiles {
				if f.exists(p) {
					t.Errorf("left %s", p)
				}
			}
		})
	}
}
