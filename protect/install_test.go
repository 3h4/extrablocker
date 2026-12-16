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
print) exit 1 ;; # only a trial's job is asked for, and an install has none
bootstrap) if [ -e S/job ] || [ -e S/no-bootstrap ]; then exit 5; fi; touch S/job
  if [ ! -e S/job-loads-nothing ]; then touch S/pf-on
  printf 'anchor "com.apple/*" all\nanchor "se.extrablocker" all\n' > S/main-rules
  echo 'block return out quick on ! lo0 proto udp from any to any port = 53' > S/anchor; fi ;;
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
		{"a trial is on", func(f *fakeMac) { f.file(macTryPlist, "") }, "already running"},
		{"a network service asks elsewhere", func(f *fakeMac) { f.pointing = 1 }, "1 of 2 network services"},
		{"the resolver is silent", func(f *fakeMac) { f.set("resolver-dead") }, "does not answer on 127.0.0.1"},
		{"the resolver cannot reach the internet", func(f *fakeMac) { f.set("no-internet") }, "no answer from the internet"},
		{"pf refuses the rules", func(f *fakeMac) { f.set("unparsable") }, "does not accept"},
		{"launchd refuses the job", func(f *fakeMac) { f.set("no-bootstrap") }, "did not start"},
		{"a file is left and the resolver is silent", func(f *fakeMac) { f.file(macPFPlist, ""); f.set("resolver-dead") }, "does not answer on 127.0.0.1"},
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
				if f.exists(p) != had[p] {
					t.Errorf("%s: there before %v, and now %v", p, had[p], f.exists(p))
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

// A file of an installed firewall can disappear, as when macOS is upgraded. The app then
// offers to install it, and that replaces what is left, also a job that launchd still has.
func TestInstallReplacesWhatIsLeft(t *testing.T) {
	for _, gone := range macFirewallFiles {
		f := installMac(t)
		if err := f.trial().Install(); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(f.root + gone); err != nil {
			t.Fatal(err)
		}
		if err := f.trial().Install(); err != nil {
			t.Errorf("without %s: %v\n%s", gone, err, f.out.String())
		}
		if tr := f.trial(); !tr.installed() || !tr.loaded() || !f.flag("job") {
			t.Errorf("without %s: the firewall is not back", gone)
		}
	}
}

// `extrablocker stop` empties the anchor and leaves the files, and another program can turn
// the filter off. Start and a new install both load the rules again, and take them away if
// DNS stops working.
func TestReloadAfterStop(t *testing.T) {
	after := func(t *testing.T, args ...string) *fakeMac {
		f := installMac(t)
		if err := f.trial().Install(); err != nil {
			t.Fatal(err)
		}
		if _, err := f.trial().pfctl(args...); err != nil || f.trial().loaded() {
			t.Fatalf("the rules are still in use after %v: %v", args, err)
		}
		return f
	}
	stopped := func(t *testing.T) *fakeMac { return after(t, "-a", macAnchorName, "-F", "all") }
	for name, load := range map[string]func(*MacTrial) error{"start": (*MacTrial).Reload, "install": (*MacTrial).Install} {
		for what, f := range map[string]*fakeMac{"stop": stopped(t), "the filter is turned off": after(t, "-d")} {
			if err := load(f.trial()); err != nil || !f.trial().loaded() {
				t.Errorf("%s after %s: the rules are not back: %v", name, what, err)
			}
		}
	}
	for flag, setup := range map[string]func(*fakeMac){
		"rules-cut-resolver": func(f *fakeMac) { f.set("rules-cut-resolver") },
		"resolver-dead":      func(f *fakeMac) { f.set("resolver-dead") },
		"asks elsewhere":     func(f *fakeMac) { f.pointing = 1 },
	} {
		f := stopped(t)
		setup(f)
		if err := f.trial().Reload(); err == nil || f.loaded() {
			t.Errorf("%s: the rules must not stay: %v", flag, err)
		}
		if !f.exists(macPFPlist) {
			t.Errorf("%s: the installation must stay for the next startup", flag)
		}
	}
	f := installMac(t)
	if tr := f.trial(); tr.installed() {
		t.Error("nothing is installed")
	}
	_ = f.trial().Install()
	if err := f.trial().Install(); err == nil || !strings.Contains(err.Error(), "already installed") {
		t.Errorf("a loaded firewall is left alone: %v", err)
	}
}
