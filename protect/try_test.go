package protect

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"extrablocker/resolver"
	"extrablocker/sysdns"
)

// fakeMac is a pretend Mac for trials of the firewall. Its pfctl, launchctl, sysctl,
// date and sleep are small scripts that keep their state in files and log every call.
// sh, cat and rm are the real ones, working in a folder that stands in for /.
type fakeMac struct {
	t        *testing.T
	root     string
	state    string
	bin      string
	log      string
	tools    macTools
	pointing int
	total    int
	through  bool // the rules let the probes through
	out      strings.Builder
}

func newFakeMac(t *testing.T) *fakeMac {
	if runtime.GOOS == "windows" {
		t.Skip("the trial's end is a shell script")
	}
	dir := t.TempDir()
	f := &fakeMac{t: t, root: filepath.Join(dir, "root"), state: filepath.Join(dir, "state"),
		bin: filepath.Join(dir, "bin"), log: filepath.Join(dir, "log"), pointing: 2, total: 2}
	for _, d := range []string{f.state, f.bin} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	f.file(macCommand, "#!/bin/sh\n")
	f.file(macProfilePath, "the browser profile, which a trial must leave alone")
	f.setState("boot", "BOOT-1\n")
	// pf before a trial: the main ruleset /etc/pf.conf loads at start.
	f.setState("main-rules", "scrub-anchor \"com.apple/*\" all fragment reassemble\nanchor \"com.apple/*\" all\n")
	f.setState("main-nat", "nat-anchor \"com.apple/*\" all\nrdr-anchor \"com.apple/*\" all\n")
	f.tools = macTools{Sh: "/bin/sh", Date: "/bin/date", Cat: "/bin/cat", Rm: "/bin/rm", Dig: "dig", Nc: "nc",
		Sleep:  f.fake("sleep", ""),
		Sysctl: f.fake("sysctl", `cat S/boot`),
		Pfctl: f.fake("pfctl", `case "$*" in
"-s rules") cat S/main-rules ;;
"-s nat") cat S/main-nat ;;
"-s info") if [ -e S/pf-on ]; then echo "Status: Enabled for 0 days 00:01:02"; else echo "Status: Disabled"; fi ;;
"-n -f "*) if [ -e S/unparsable ]; then echo "pfctl: syntax error" >&2; exit 1; fi ;;
"-f "*) printf 'anchor "com.apple/*" all\nanchor "se.extrablocker" all\n' > S/main-rules
  echo 'block return out quick on ! lo0 proto udp from any to any port = 53' > S/anchor ;;
"-E") touch S/pf-on; echo "No ALTQ support in kernel" >&2; echo "pf enabled" >&2; echo "Token : 4242" >&2 ;;
"-d") rm -f S/pf-on ;;
"-a se.extrablocker -s rules") cat S/anchor 2>/dev/null ;;
"-a se.extrablocker -F all") rm -f S/anchor ;;
"-X 4242") ;;
*) echo "pfctl: unexpected $*" >&2; exit 1 ;;
esac`),
		Launchctl: f.fake("launchctl", `case "$1" in
print) test -e S/job ;;
bootstrap) if [ -e S/job ] || [ -e S/no-bootstrap ]; then exit 5; fi; touch S/job ;;
bootout) test -e S/job && rm S/job ;;
esac`),
	}
	return f
}

// fake writes a fake system tool and returns its path. S/ in body is the state folder.
func (f *fakeMac) fake(name, body string) string {
	path := filepath.Join(f.bin, name)
	script := "#!/bin/sh\necho \"" + name + " $*\" >> " + shellQuote(f.log) + "\n" +
		strings.ReplaceAll(body, "S/", shellQuote(f.state)+"/") + "\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		f.t.Fatal(err)
	}
	return path
}

func (f *fakeMac) file(p, content string) {
	if err := os.MkdirAll(filepath.Dir(f.root+p), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(f.root+p, []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fakeMac) read(p string) string {
	b, _ := os.ReadFile(f.root + p)
	return string(b)
}

func (f *fakeMac) exists(p string) bool {
	_, err := os.Stat(f.root + p)
	return err == nil
}

func (f *fakeMac) setState(name, content string) {
	if err := os.WriteFile(filepath.Join(f.state, name), []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fakeMac) set(name string) { f.setState(name, "") }

func (f *fakeMac) flag(name string) bool {
	_, err := os.Stat(filepath.Join(f.state, name))
	return err == nil
}

func (f *fakeMac) loaded() bool { return f.flag("anchor") }

func (f *fakeMac) calls() []string {
	b, _ := os.ReadFile(f.log)
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func (f *fakeMac) called(prefix string) int {
	for i, c := range f.calls() {
		if strings.HasPrefix(c, prefix) {
			return i
		}
	}
	return -1
}

// trial is a trial on the fake Mac, started 14:30:20 by a person whose programs the
// rules stop, as on a real Mac.
func (f *fakeMac) trial() *MacTrial {
	return &MacTrial{Minutes: 5, Out: &f.out, Root: f.root, Tools: f.tools, Run: sysdns.ExecRunner{},
		Now: func() time.Time { return time.Date(2026, 12, 12, 14, 30, 20, 0, time.Local) },
		Healthy: func() error {
			if f.flag("resolver-dead") {
				return errors.New("i/o timeout")
			}
			return nil
		},
		Ask: func(string) (int, int, error) {
			if f.flag("no-internet") || (f.flag("rules-cut-resolver") && f.loaded()) {
				return 2, 0, nil
			}
			return 3, 1, nil // NXDOMAIN with the zone's SOA
		},
		Pointing: func() (int, int, error) { return f.pointing, f.total, nil },
		AsPerson: func(name string, args ...string) (string, error) {
			stopped := f.loaded() && !f.through
			switch {
			case name == "nc" && stopped:
				return "nc: connectx to 1.1.1.1 port 443 (tcp) failed: Connection refused", errors.New("exit status 1")
			case name == "nc":
				return "", nil
			case slices.Contains(args, "@1.1.1.1") && stopped:
				return ";; communications error to 1.1.1.1#53: connection refused", errors.New("exit status 9")
			case slices.Contains(args, "@1.1.1.1"):
				return ";; ->>HEADER<<- opcode: QUERY, status: NOERROR, id: 1", nil
			case f.flag("system-dns-dead"):
				return ";; connection timed out; no servers could be reached", errors.New("exit status 9")
			}
			return ";; ->>HEADER<<- opcode: QUERY, status: NXDOMAIN, id: 2", nil
		},
	}
}

// A trial arms the launchd job before any rule is loaded, loads exactly the plan's
// rules and nothing that would load them at start, and its end leaves nothing.
func TestTrialArmsTheJobBeforeLoadingAndEndsClean(t *testing.T) {
	f := newFakeMac(t)
	tr := f.trial()
	if err := tr.Start(); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	parse, arm := f.called("pfctl -n -f "), f.called("launchctl bootstrap system ")
	load, enable := f.called("pfctl -f "), f.called("pfctl -E")
	if !(parse >= 0 && parse < arm && arm < load && load < enable) {
		t.Fatalf("the job must be armed after the check and before loading:\n%s", strings.Join(f.calls(), "\n"))
	}
	for _, s := range macFirewall().Steps {
		if (s.Path == macAnchorPath || s.Path == macPFConf) && f.read(s.Path) != s.Content {
			t.Errorf("%s is not the plan's", s.Path)
		}
	}
	if f.exists(macPFPlist) {
		t.Error("a trial must not install the job that loads the rules at start")
	}
	if got := f.read(macTryToken); got != "4242 BOOT-1\n" {
		t.Errorf("token file %q", got)
	}
	deadline := time.Date(2026, 12, 12, 14, 36, 0, 0, time.Local) // five minutes, to the next whole minute
	if !tr.Deadline.Equal(deadline) || !strings.Contains(f.read(macTryPlist), fmt.Sprintf("-ge %d ]", deadline.Unix())) {
		t.Errorf("deadline %v, plist:\n%s", tr.Deadline, f.read(macTryPlist))
	}
	for _, want := range []string{"at 14:36", "the anchor se.extrablocker is loaded", "resolver answers on 127.0.0.1",
		"it gets answers from the internet", "ordinary programs get answers through the system's DNS",
		"DNS straight to 1.1.1.1 is stopped", "the DoH address 1.1.1.1 on port 443 is stopped"} {
		if !strings.Contains(f.out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, f.out.String())
		}
	}
	if strings.ContainsAny(f.out.String(), ";–—") {
		t.Errorf("no semicolons or dashes in text people read:\n%s", f.out.String())
	}

	if err := tr.End(); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	if f.loaded() || f.flag("job") {
		t.Error("the anchor or the job is still there")
	}
	for _, p := range macTryFiles {
		if f.exists(p) {
			t.Errorf("left %s", p)
		}
	}
	if !f.exists(macProfilePath) || !f.exists(macCommand) {
		t.Error("removed a file that is not the trial's")
	}
	if f.called("pfctl -X 4242") < 0 {
		t.Error("pf's enable reference was not given back")
	}
	for _, c := range f.calls() {
		if strings.Contains(c, "/etc/pf.conf") {
			t.Errorf("touched the system's own rules: %s", c)
		}
	}
}

// Every reason not to start stops a trial before anything is written or run that
// changes the system.
func TestTrialRefusesWithoutChangingAnything(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*fakeMac, *MacTrial)
		want  string
	}{
		{"ExtraBlocker is not installed", func(f *fakeMac, _ *MacTrial) { os.Remove(f.root + macCommand) }, "install Extra Blocker first"},
		{"a trial is on", func(f *fakeMac, _ *MacTrial) { f.file(macTryPlist, "") }, "already running"},
		{"an old trial's job is loaded", func(f *fakeMac, _ *MacTrial) { f.set("job") }, "already running"},
		{"the firewall is installed", func(f *fakeMac, _ *MacTrial) { f.file(macAnchorPath, "") }, "already installed"},
		{"a network service asks elsewhere", func(f *fakeMac, _ *MacTrial) { f.pointing = 1 }, "1 of 2 network services"},
		{"no network services", func(f *fakeMac, _ *MacTrial) { f.pointing, f.total = 0, 0 }, "no network services"},
		{"the resolver is silent", func(f *fakeMac, _ *MacTrial) { f.set("resolver-dead") }, "does not answer on 127.0.0.1"},
		{"the resolver cannot reach the internet", func(f *fakeMac, _ *MacTrial) { f.set("no-internet") }, "no answer from the internet"},
		{"the system's DNS is not ExtraBlocker", func(f *fakeMac, _ *MacTrial) { f.set("system-dns-dead") }, "the system's DNS"},
		{"pf has rules of its own", func(f *fakeMac, _ *MacTrial) {
			f.setState("main-rules", "anchor \"com.apple/*\" all\npass in quick on en0 proto tcp from any to any port = 22\n")
		}, "would replace"},
		{"a system service has added an anchor", func(f *fakeMac, _ *MacTrial) {
			f.setState("main-nat", "nat-anchor \"com.apple/*\" all\nnat-anchor \"com.apple.internet-sharing\" all\n")
		}, "would replace"},
		{"no minutes", func(_ *fakeMac, tr *MacTrial) { tr.Minutes = 0 }, "1 to 60 minutes"},
		{"too many minutes", func(_ *fakeMac, tr *MacTrial) { tr.Minutes = TryMaxMinutes + 1 }, "1 to 60 minutes"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFakeMac(t)
			tr := f.trial()
			c.setup(f, tr)
			var had []string
			for _, p := range macTryFiles {
				if f.exists(p) {
					had = append(had, p)
				}
			}
			err := tr.Start()
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("want %q, got %v\n%s", c.want, err, f.out.String())
			}
			for _, call := range []string{"pfctl -n", "pfctl -f", "pfctl -E", "launchctl bootstrap"} {
				if f.called(call) >= 0 {
					t.Errorf("ran %s:\n%s", call, strings.Join(f.calls(), "\n"))
				}
			}
			for _, p := range macTryFiles {
				if f.exists(p) && !slices.Contains(had, p) {
					t.Errorf("wrote %s", p)
				}
			}
			if strings.ContainsAny(err.Error(), ";–—") {
				t.Errorf("no semicolons or dashes in text people read: %v", err)
			}
		})
	}
}

// Rules pf does not accept are found by pfctl -n, before the job is armed or a rule
// is loaded.
func TestTrialStopsWhenPfRefusesTheRules(t *testing.T) {
	f := newFakeMac(t)
	f.set("unparsable")
	err := f.trial().Start()
	if err == nil || !strings.Contains(err.Error(), "pf does not accept the rules") || !strings.Contains(err.Error(), "syntax error") {
		t.Fatalf("got %v", err)
	}
	if f.called("launchctl bootstrap") >= 0 || f.called("pfctl -f") >= 0 {
		t.Errorf("went on after the check:\n%s", strings.Join(f.calls(), "\n"))
	}
	for _, p := range macTryFiles {
		if f.exists(p) {
			t.Errorf("left %s", p)
		}
	}
}

// Without the job nothing would end the trial, so nothing is loaded.
func TestTrialStopsWhenTheJobCannotBeArmed(t *testing.T) {
	f := newFakeMac(t)
	f.set("no-bootstrap")
	err := f.trial().Start()
	if err == nil || !strings.Contains(err.Error(), "the launchd job that ends the trial") {
		t.Fatalf("got %v", err)
	}
	if f.called("pfctl -f") >= 0 || f.called("pfctl -E") >= 0 {
		t.Errorf("loaded rules without the job:\n%s", strings.Join(f.calls(), "\n"))
	}
	for _, p := range macTryFiles {
		if f.exists(p) {
			t.Errorf("left %s", p)
		}
	}
}

// If the rules stop ExtraBlocker's own resolver, the anchor is emptied at once.
func TestTrialEndsAtOnceWhenTheRulesCutTheResolver(t *testing.T) {
	f := newFakeMac(t)
	f.set("rules-cut-resolver")
	err := f.trial().Start()
	if err == nil || !strings.Contains(err.Error(), "stopped and the anchor is empty") {
		t.Fatalf("got %v\n%s", err, f.out.String())
	}
	if f.called("pfctl -a se.extrablocker -F all") < f.called("pfctl -E") {
		t.Errorf("not emptied after loading:\n%s", strings.Join(f.calls(), "\n"))
	}
	if f.loaded() || f.flag("job") {
		t.Error("the anchor or the job is still there")
	}
	for _, p := range macTryFiles {
		if f.exists(p) {
			t.Errorf("left %s", p)
		}
	}
}

// Rules that let an ordinary program through are reported, not hidden.
func TestTrialReportsWhatTheRulesLetThrough(t *testing.T) {
	f := newFakeMac(t)
	f.through = true
	tr := f.trial()
	if err := tr.Start(); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(f.out.String(), "gets through"); n != 2 {
		t.Errorf("want both probes reported as let through:\n%s", f.out.String())
	}
	if err := tr.End(); err != nil {
		t.Fatal(err)
	}
}

// Started from a root shell there is no person to probe as. The trial still runs
// and says what it cannot show.
func TestTrialWithoutAPerson(t *testing.T) {
	f := newFakeMac(t)
	tr := f.trial()
	tr.AsPerson = nil
	if err := tr.Start(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.out.String(), "SUDO_UID") {
		t.Errorf("does not say what it cannot show:\n%s", f.out.String())
	}
	if err := tr.End(); err != nil {
		t.Fatal(err)
	}
}

func runEndScript(t *testing.T, f *fakeMac, deadline int64) {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", endScript(f.tools, f.root, deadline))
	cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LANG=C"}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Logf("sh: %v: %s", err, out) // the last command's status, nothing stops at an error
	}
}

// The launchd job's script, run by the real sh: it waits for the deadline, empties
// the anchor, gives back pf's reference and removes only the trial's files and job.
func TestEndScriptWaitsThenCleansUp(t *testing.T) {
	f := newFakeMac(t)
	f.tools.Date = f.fake("date", `n=$(cat S/date-calls 2>/dev/null || echo 0)
n=$((n + 1))
echo $n > S/date-calls
sed -n "${n}p" S/clock`)
	f.setState("clock", "100\n120\n200\n")
	for _, p := range macTryFiles {
		f.file(p, "")
	}
	f.file(macTryToken, "4242 BOOT-1\n")
	f.set("anchor")
	f.set("job")
	runEndScript(t, f, 150)
	want := []string{"date +%s", "sleep 5", "date +%s", "sleep 5", "date +%s",
		"pfctl -a se.extrablocker -F all", "sysctl -n kern.bootsessionuuid", "pfctl -X 4242",
		"launchctl bootout system/se.extrablocker.firewall-try"}
	if got := f.calls(); !slices.Equal(got, want) {
		t.Errorf("calls\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, p := range macTryFiles {
		if f.exists(p) {
			t.Errorf("left %s", p)
		}
	}
	if !f.exists(macProfilePath) || !f.exists(macCommand) {
		t.Error("removed a file that is not the trial's")
	}
}

// After a restart the anchor is already empty and pf's old reference may belong to
// someone else, so the script only cleans up.
func TestEndScriptAfterARestartKeepsOldReferences(t *testing.T) {
	f := newFakeMac(t)
	for _, p := range macTryFiles {
		f.file(p, "")
	}
	f.file(macTryToken, "4242 BOOT-1\n")
	f.setState("boot", "BOOT-2\n")
	runEndScript(t, f, 0)
	if f.called("pfctl -X") >= 0 {
		t.Error("gave back a reference from an earlier boot")
	}
	if f.called("pfctl -a se.extrablocker -F all") < 0 {
		t.Error("did not empty the anchor")
	}
	for _, p := range macTryFiles {
		if f.exists(p) {
			t.Errorf("left %s", p)
		}
	}
}

// The script must work with ExtraBlocker broken and DNS dead: the system's own tools
// only, nothing of ExtraBlocker's, no network, and never the system's own pf rules.
func TestEndScriptUsesOnlySystemTools(t *testing.T) {
	script := endScript(macSystemTools, "", 1765545600)
	system := func(p string) bool {
		p = strings.Trim(p, "'")
		for _, dir := range []string{"/bin/", "/sbin/", "/usr/bin/", "/usr/sbin/"} {
			if strings.HasPrefix(p, dir) {
				return true
			}
		}
		return false
	}
	shell := map[string]bool{"until": true, "do": true, "done": true, "if": true, "then": true, "fi": true, "set": true}
	for _, line := range strings.Split(script, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 || strings.HasPrefix(f[0], "#") || shell[f[0]] {
			continue
		}
		if !system(f[0]) {
			t.Errorf("runs %s", f[0])
		}
	}
	for _, m := range regexp.MustCompile(`\$\(([^ )]+)`).FindAllStringSubmatch(script, -1) {
		if !system(m[1]) {
			t.Errorf("runs %s", m[1])
		}
	}
	for _, p := range macTryFiles {
		if !strings.Contains(script, shellQuote(p)) {
			t.Errorf("does not remove %s", p)
		}
	}
	if strings.Contains(script, "/etc/pf.conf") || strings.Contains(script, "/usr/local/") || strings.Contains(script, ";") {
		t.Errorf("script:\n%s", script)
	}
}

func TestTrialPlistIsValid(t *testing.T) {
	if _, err := exec.LookPath("plutil"); err != nil {
		t.Skip("plutil only exists on macOS")
	}
	script := endScript(macSystemTools, "", 1765545600)
	path := filepath.Join(t.TempDir(), "job.plist")
	if err := os.WriteFile(path, []byte(endPlist(script)), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("plutil", "-lint", path).CombinedOutput(); err != nil {
		t.Fatalf("not a valid plist: %s", out)
	}
	for key, want := range map[string]string{"Label": macTryLabel, "RunAtLoad": "true",
		"ProgramArguments.0": "/bin/sh", "ProgramArguments.2": script} {
		out, err := exec.Command("plutil", "-extract", key, "raw", "-o", "-", path).Output()
		if err != nil || strings.TrimRight(string(out), "\n") != strings.TrimRight(want, "\n") {
			t.Errorf("%s: %q, %v", key, out, err)
		}
	}
}

// The deadline is the next whole minute after the trial's minutes, so the clock time
// shown is when it ends.
func TestTrialDeadlineIsAWholeMinute(t *testing.T) {
	for start, want := range map[string]string{"14:30:00": "14:35:00", "14:30:01": "14:36:00", "23:58:30": "00:04:00"} {
		f := newFakeMac(t)
		tr := f.trial()
		at, _ := time.ParseInLocation("2006-01-02 15:04:05", "2026-12-12 "+start, time.Local)
		// With a monotonic clock reading, as time.Now has.
		tr.Now = func() time.Time { return time.Now().Add(time.Until(at)) }
		tr.AsPerson = nil
		if err := tr.Start(); err != nil {
			t.Fatal(err)
		}
		if got := tr.Deadline.Format("15:04:05"); got != want || !strings.Contains(f.read(macTryPlist), fmt.Sprintf("-ge %d ]", tr.Deadline.Unix())) {
			t.Errorf("start %s: deadline %s, want %s", start, got, want)
		}
		if err := tr.End(); err != nil {
			t.Fatal(err)
		}
	}
}

// Tool output is shown as plain text, without pfctl's notices.
func TestFirstLine(t *testing.T) {
	for out, want := range map[string]string{
		"pfctl: Use of -f option, could result in flushing of rules\npresent in the main ruleset added by the system at startup.\n" +
			"See /etc/pf.conf for further details.\n\nNo ALTQ support in kernel\nALTQ related functions disabled\n" +
			"/Library/Application Support/ExtraBlocker/protect/pf.conf:5: syntax error\npfctl: Syntax error in config file: pf rules not loaded\n": "/Library/Application Support/ExtraBlocker/protect/pf.conf:5: syntax error",
		";; connection timed out; no servers could be reached\n": "connection timed out, no servers could be reached",
	} {
		if got := firstLine(out, nil); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	if got := firstLine("", errors.New("exit status 1")); got != "exit status 1" {
		t.Errorf("got %q", got)
	}
}

func TestForeignRules(t *testing.T) {
	apple := `No ALTQ support in kernel
ALTQ related functions disabled
scrub-anchor "com.apple/*" all fragment reassemble
anchor "com.apple/*" all
nat-anchor "com.apple/*" all
rdr-anchor "com.apple/*" all
dummynet-anchor "com.apple/*" all
anchor "se.extrablocker" all
`
	if got := foreignRules(apple); len(got) != 0 {
		t.Errorf("macOS's own anchors and ExtraBlocker's are not foreign: %v", got)
	}
	for _, extra := range []string{
		"pass in quick on en0 proto tcp from any to any port = 22 flags S/SA keep state",
		`nat-anchor "com.apple.internet-sharing" all`,
		`anchor "com.example.vpn" all`,
		"block drop out all",
	} {
		if got := foreignRules(apple + extra + "\n"); !slices.Equal(got, []string{extra}) {
			t.Errorf("%q: got %v", extra, got)
		}
	}
}

func TestParseToken(t *testing.T) {
	if tok, ok := parseToken("No ALTQ support in kernel\nALTQ related functions disabled\npf enabled\nToken : 13958817045380651009\n"); !ok || tok != "13958817045380651009" {
		t.Errorf("got %q %v", tok, ok)
	}
	if _, ok := parseToken("pf enabled\n"); ok {
		t.Error("found a token where there is none")
	}
}

// ask tells an answer from the internet, which carries the zone's SOA, from a
// resolver's own, and skips replies to other queries.
func TestAskCountsWhatCameFromTheInternet(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Skip(err)
	}
	defer pc.Close()
	go func() {
		buf := make([]byte, 1500)
		for soa := 0; ; soa = 1 - soa {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			query := append([]byte{}, buf[:n]...)
			q, _ := resolver.ParseQuestion(query)
			other := resolver.Reply(query, q, 0, nil)
			other[0] ^= 0xff
			_, _ = pc.WriteTo(other, from)
			reply := resolver.Reply(query, q, 3, nil)
			reply[9] = byte(soa) // NSCOUNT
			_, _ = pc.WriteTo(reply, from)
		}
	}()
	for _, want := range []int{0, 1} {
		code, records, err := ask(pc.LocalAddr().String(), freshName(), 2*time.Second)
		if err != nil || code != 3 || records != want {
			t.Errorf("got rcode %d, %d records, %v, want NXDOMAIN with %d", code, records, err, want)
		}
	}
}
