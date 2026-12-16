package protect

// Trying the firewall on a real Mac: `extrablocker protect try firewall`.
//
// While the rules are loaded a stopped ExtraBlocker means no DNS at all, so a plan is
// tried before it is marked ready. A trial loads the plan's own anchor and pf
// configuration for a few minutes and nothing else of the plan, so no launchd job loads
// them at start. In order:
//
//  1. It changes nothing unless ExtraBlocker is installed, its resolver answers,
//     every network service asks it, a fresh name gets an answer from the internet
//     through it, ordinary programs get answers from the system's DNS, and pf has no
//     rules of its own that loading would replace.
//  2. A launchd job that empties the anchor at the deadline is running before any
//     rule is loaded. It uses only the system's own tools, so it works with
//     ExtraBlocker broken and DNS dead, and it removes itself and the trial's files.
//  3. With the rules loaded the same checks run again, and if one fails the anchor
//     is emptied at once. Then it shows whether an ordinary program still reaches
//     an outside DNS server or a DoH address.
//
// Ending early runs the same script as the launchd job. A trial never makes the plan
// ready by itself and never installs it.

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"extrablocker/admin"
	"extrablocker/locale/lang"
	"extrablocker/resolver"
	"extrablocker/sysdns"
)

const (
	TryDefaultMinutes = 5
	TryMaxMinutes     = 60

	macTryLabel = "se.extrablocker.firewall-try"
	macTryPlist = "/Library/LaunchDaemons/" + macTryLabel + ".plist"
	macTryToken = "/Library/Application Support/ExtraBlocker/protect/firewall-try.token"
	// macCommand is ExtraBlocker installed. Its stop empties the anchor.
	macCommand = "/usr/local/bin/extrablocker"
)

// The files a trial writes, and the only ones its end removes.
var macTryFiles = []string{macAnchorPath, macPFConf, macTryToken, macTryPlist}

// macTools are the programs a trial runs. Tests swap them for fakes.
type macTools struct {
	Sh, Pfctl, Launchctl, Sysctl, Date, Sleep, Cat, Rm, Dig, Nc string
}

var macSystemTools = macTools{Sh: "/bin/sh", Pfctl: "/sbin/pfctl", Launchctl: "/bin/launchctl",
	Sysctl: "/usr/sbin/sysctl", Date: "/bin/date", Sleep: "/bin/sleep", Cat: "/bin/cat", Rm: "/bin/rm",
	Dig: "/usr/bin/dig", Nc: "/usr/bin/nc"}

// MacTrial is one trial of the firewall plan on a Mac. NewMacTrial sets it up for
// this computer. Tests replace what it touches.
type MacTrial struct {
	Minutes int
	Out     io.Writer
	Root    string // put in front of every file path, empty on a real Mac
	Tools   macTools
	Run     sysdns.Runner
	Now     func() time.Time
	// Healthy asks the local resolver its health name. Ask asks it a name and returns
	// the reply's rcode and how many answer and authority records it carried.
	Healthy func() error
	Ask     func(name string) (rcode, records int, err error)
	// Pointing counts the network services that ask the local resolver, of all.
	Pointing func() (pointing, total int, err error)
	// AsPerson runs a program as the person who started the trial, whom the rules do
	// not let through the way they let root through. Nil when nobody is known.
	AsPerson func(name string, args ...string) (string, error)

	Deadline time.Time // when the launchd job empties the anchor
}

// NewMacTrial is a trial on this Mac.
func NewMacTrial(minutes int, out io.Writer) *MacTrial {
	t := &MacTrial{Minutes: minutes, Out: out, Tools: macSystemTools, Run: sysdns.ExecRunner{}, Now: time.Now,
		Healthy:  func() error { return resolver.Health("127.0.0.1:53", 2*time.Second) },
		Ask:      func(name string) (int, int, error) { return ask("127.0.0.1:53", name, 6*time.Second) },
		Pointing: sysdns.For("darwin").Pointing,
	}
	if uid, gid, ok := sudoPerson(); ok {
		t.AsPerson = func(name string, args ...string) (string, error) {
			return runAs(uid, gid, 15*time.Second, name, args...)
		}
	}
	return t
}

// TryFirewall starts a trial of the firewall plan on this Mac, as an administrator.
func TryFirewall(minutes int, out io.Writer) (*MacTrial, error) {
	if runtime.GOOS != "darwin" {
		return nil, errors.New(lang.T("try.err.macOnly"))
	}
	if minutes < 1 || minutes > TryMaxMinutes {
		return nil, errors.New(lang.T("try.err.minutes", "max", TryMaxMinutes))
	}
	if !admin.Is() {
		return nil, errors.New(lang.T("try.err.admin", "command", "sudo extrablocker protect try firewall"))
	}
	t := NewMacTrial(minutes, out)
	return t, t.Start()
}

// EndFirewallTry ends a trial on this Mac now, as an administrator.
func EndFirewallTry(out io.Writer) error {
	if runtime.GOOS != "darwin" {
		return errors.New(lang.T("try.err.macOnly"))
	}
	if !admin.Is() {
		return errors.New(lang.T("try.err.admin", "command", "sudo extrablocker protect try end"))
	}
	t := NewMacTrial(0, out)
	if !t.Running() {
		fmt.Fprintln(out, lang.T("try.none"))
		return nil
	}
	return t.End()
}

// Start checks, arms the launchd job, loads the rules and checks again. It returns
// with the rules loaded and the job armed, or with nothing of the trial left.
func (t *MacTrial) Start() error {
	if t.Minutes < 1 || t.Minutes > TryMaxMinutes {
		return errors.New(lang.T("try.err.minutes", "max", TryMaxMinutes))
	}
	if err := t.free(); err != nil {
		return err
	}
	for _, p := range []string{macAnchorPath, macPFPlist} {
		if t.exists(p) {
			return errors.New(lang.T("try.err.installed", "path", p))
		}
	}
	if err := t.fits(); err != nil {
		return err
	}
	fmt.Fprintln(t.Out, lang.T("try.before"))
	if err := t.dnsWorks(); err != nil {
		return errors.New(lang.T("try.err.worse", "problem", err.Error()))
	}
	before := t.probe()

	plan := macFirewall()
	for _, s := range plan.Steps {
		if s.Path == macAnchorPath || s.Path == macPFConf {
			if err := t.write(s.Path, s.Content, 0o644); err != nil {
				t.removeFiles()
				return err
			}
		}
	}
	if out, err := t.pfctl("-n", "-f", t.path(macPFConf)); err != nil {
		t.removeFiles()
		return errors.New(lang.T("try.err.pfRejects", "reason", firstLine(out, err)))
	}
	// To the next whole minute, by the wall clock, which the job's script also reads.
	t.Deadline = t.Now().Add(time.Duration(t.Minutes) * time.Minute).Round(0)
	if m := t.Deadline.Truncate(time.Minute); !m.Equal(t.Deadline) {
		t.Deadline = m.Add(time.Minute)
	}
	if err := t.write(macTryPlist, endPlist(endScript(t.Tools, t.Root, t.Deadline.Unix())), 0o644); err != nil {
		t.removeFiles()
		return err
	}
	if out, err := t.Run.Run(20*time.Second, t.Tools.Launchctl, "bootstrap", "system", t.path(macTryPlist)); err != nil {
		t.removeFiles()
		return errors.New(lang.T("try.err.endJob", "reason", firstLine(out, err)))
	}

	// From here the launchd job ends the trial at the deadline, whatever happens to
	// this program.
	fmt.Fprintln(t.Out, lang.T("try.loading", "time", t.Deadline.Format("15:04")))
	if out, err := t.pfctl("-f", t.path(macPFConf)); err != nil {
		return t.abort(lang.T("try.err.pfLoad", "reason", firstLine(out, err)))
	}
	out, err := t.pfctl("-E")
	if err != nil {
		return t.abort(lang.T("try.err.pfEnable", "reason", firstLine(out, err)))
	}
	// pf stays on while anyone holds a reference. The end gives this one back, but
	// only in the same boot, since an old token could belong to someone else by then.
	token, ok := parseToken(out)
	boot, berr := t.Run.Run(5*time.Second, t.Tools.Sysctl, "-n", "kern.bootsessionuuid")
	if !ok || berr != nil || t.write(macTryToken, token+" "+strings.TrimSpace(boot)+"\n", 0o600) != nil {
		t.bad(lang.T("try.bad.token"))
	}
	if !t.anchorLoaded() {
		return t.abort(lang.T("try.err.anchorEmpty", "anchor", macAnchorName))
	}
	t.ok(lang.T("try.ok.anchor", "anchor", macAnchorName))
	if err := t.dnsWorks(); err != nil {
		return t.abort(err.Error())
	}
	t.report(before, t.probe())
	return nil
}

// End empties the anchor now with the same script the launchd job runs, which also
// removes the trial's files and the job, and then checks that DNS answers.
func (t *MacTrial) End() error {
	_, _ = t.Run.Run(60*time.Second, t.Tools.Sh, "-c", endScript(t.Tools, t.Root, 0))
	var left []string
	if t.anchorLoaded() {
		left = append(left, lang.T("try.left.rules", "anchor", macAnchorName))
	}
	for _, p := range macTryFiles {
		if t.exists(p) {
			left = append(left, p)
		}
	}
	if t.jobLoaded() {
		left = append(left, lang.T("try.left.job", "job", macTryLabel))
	}
	if len(left) > 0 {
		return errors.New(lang.T("try.err.endLeft", "left", strings.Join(left, ", "), "command", "sudo /sbin/pfctl -a "+macAnchorName+" -F all"))
	}
	fmt.Fprintln(t.Out, lang.T("try.ended"))
	if err := t.dnsWorks(); err != nil {
		return errors.New(lang.T("try.err.runStop", "problem", err.Error()))
	}
	return nil
}

// Running reports whether a trial is in progress here, or has left something.
func (t *MacTrial) Running() bool {
	return t.exists(macTryPlist) || t.exists(macTryToken) || t.jobLoaded()
}

// free says why nothing can start here: Extra Blocker is missing, or a trial is on. It
// only reads.
func (t *MacTrial) free() error {
	if !t.exists(macCommand) {
		return errors.New(lang.T("try.err.notInstalled"))
	}
	if t.Running() {
		return errors.New(lang.T("try.err.running"))
	}
	return nil
}

// fits says why the rules must not be loaded now: a network service that asks somewhere
// else would have no DNS, and another program's pf rules would be replaced. It only reads.
func (t *MacTrial) fits() error {
	n, total, err := t.Pointing()
	if err != nil {
		return errors.New(lang.T("try.err.readDNS", "error", err.Error()))
	}
	if total == 0 {
		return errors.New(lang.T("try.err.noServices"))
	}
	if n < total {
		return errors.New(lang.T("try.err.notAll", "count", n, "total", total))
	}
	var main []string
	for _, what := range []string{"rules", "nat"} {
		out, err := t.pfctl("-s", what)
		if err != nil {
			return errors.New(lang.T("try.err.readPF", "reason", firstLine(out, err)))
		}
		main = append(main, out)
	}
	if foreign := foreignRules(strings.Join(main, "\n")); len(foreign) > 0 {
		return errors.New(lang.T("try.err.foreign") + "\n  " + strings.Join(foreign, "\n  "))
	}
	return nil
}

// dnsWorks checks what must keep working with the rules loaded: the resolver
// answers, it reaches the internet, and ordinary programs reach it through the
// system's DNS.
func (t *MacTrial) dnsWorks() error {
	var person func() (string, bool)
	if t.AsPerson != nil {
		person = func() (string, bool) {
			out, err := t.AsPerson(t.Tools.Dig, "+time=3", "+tries=2", freshName())
			return firstLine(out, err), strings.Contains(out, "status: NOERROR") || strings.Contains(out, "status: NXDOMAIN")
		}
	}
	return dnsWorks(t.ok, t.Healthy, t.Ask, person)
}

func dnsWorks(ok func(string), healthy func() error, ask func(string) (int, int, error), person func() (why string, works bool)) error {
	if err := healthy(); err != nil {
		return errors.New(lang.T("try.err.resolver", "error", err.Error()))
	}
	ok(lang.T("try.ok.resolver"))
	name := freshName()
	code, records, err := ask(name)
	if err != nil || (code != 0 && code != 3) || records == 0 {
		return errors.New(lang.T("try.err.internet", "name", name, "reason", describe(code, records, err)))
	}
	ok(lang.T("try.ok.internet"))
	if person != nil {
		why, works := person()
		if !works {
			return errors.New(lang.T("try.err.programs", "reason", why))
		}
		ok(lang.T("try.ok.programs"))
	}
	return nil
}

// macProbes are what the rules should stop for an ordinary program. What is the key
// of its name.
var macProbes = []struct {
	What string
	Dig  bool // through: dig got a reply. Otherwise nc, through: it connected
	Args []string
}{
	{"try.probe.dns", true, []string{"+time=2", "+tries=1", "@1.1.1.1", "example.com"}},
	{"try.probe.doh", false, []string{"-z", "-G", "3", "1.1.1.1", "443"}},
}

// probe says for each probe whether an ordinary program got through.
func (t *MacTrial) probe() []bool {
	if t.AsPerson == nil {
		return nil
	}
	var through []bool
	for _, p := range macProbes {
		if p.Dig {
			out, _ := t.AsPerson(t.Tools.Dig, p.Args...)
			through = append(through, strings.Contains(out, "status: "))
		} else {
			_, err := t.AsPerson(t.Tools.Nc, p.Args...)
			through = append(through, err == nil)
		}
	}
	return through
}

func (t *MacTrial) report(before, after []bool) {
	if len(before) != len(macProbes) || len(after) != len(macProbes) {
		t.bad(lang.T("try.bad.unknownPerson"))
		return
	}
	for i, p := range macProbes {
		what := lang.T(p.What)
		switch {
		case !before[i]:
			t.bad(lang.T("try.bad.untestable", "what", what))
		case after[i]:
			t.bad(lang.T("try.bad.through", "what", what))
		default:
			t.ok(lang.T("try.ok.stopped", "what", what))
		}
	}
}

// abort ends the trial at once and says why.
func (t *MacTrial) abort(why string) error {
	if err := t.End(); err != nil {
		return errors.New(lang.T("try.err.abortLeft", "problem", why, "error", err.Error()))
	}
	return errors.New(lang.T("try.err.aborted", "problem", why))
}

func (t *MacTrial) ok(s string)  { fmt.Fprintln(t.Out, "  ✓ "+s) }
func (t *MacTrial) bad(s string) { fmt.Fprintln(t.Out, "  ! "+s) }

func (t *MacTrial) pfctl(args ...string) (string, error) {
	return t.Run.Run(30*time.Second, t.Tools.Pfctl, args...)
}

func (t *MacTrial) anchorLoaded() bool {
	out, err := t.pfctl("-a", macAnchorName, "-s", "rules")
	return err == nil && len(ruleLines(out)) > 0
}

func (t *MacTrial) jobLoaded() bool {
	_, err := t.Run.Run(10*time.Second, t.Tools.Launchctl, "print", "system/"+macTryLabel)
	return err == nil
}

func (t *MacTrial) path(p string) string { return t.Root + p }

func (t *MacTrial) exists(p string) bool {
	_, err := os.Lstat(t.path(p))
	return err == nil
}

func (t *MacTrial) write(p, content string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(t.path(p)), 0o755); err != nil {
		return err
	}
	return os.WriteFile(t.path(p), []byte(content), mode)
}

// removeFiles takes back what a trial wrote before its job was armed.
func (t *MacTrial) removeFiles() {
	for _, p := range macTryFiles {
		_ = os.Remove(t.path(p))
	}
}

// endScript waits until the clock has passed deadline (Unix seconds), empties the
// anchor, gives back pf's enable reference if it was taken in this boot, and removes
// the trial's files and its launchd job. It never reloads /etc/pf.conf: an empty
// anchor does nothing, and reloading would drop anchors the system has added since.
// Only the tools in tl run, and nothing stops at an error.
func endScript(tl macTools, root string, deadline int64) string {
	var files []string
	for _, p := range macTryFiles {
		files = append(files, shellQuote(root+p))
	}
	q := shellQuote
	return fmt.Sprintf(`# ExtraBlocker ends a trial of the firewall, with the system's own tools.
until [ "$(%s +%%s)" -ge %d ]
do
  %s 5
done
%s -a %s -F all
set -- $(%s %s 2>/dev/null)
if [ -n "$1" ] && [ "$2" = "$(%s -n kern.bootsessionuuid)" ]
then
  %s -X "$1"
fi
%s -f %s
%s bootout system/%s
`, q(tl.Date), deadline, q(tl.Sleep), q(tl.Pfctl), macAnchorName, q(tl.Cat), q(root+macTryToken),
		q(tl.Sysctl), q(tl.Pfctl), q(tl.Rm), strings.Join(files, " "), q(tl.Launchctl), macTryLabel)
}

// endPlist is the launchd job that runs script as root when it is loaded. It is
// loaded again at start if the Mac restarts during a trial, and then cleans up.
func endPlist(script string) string {
	text := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(script)
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>` + macTryLabel + `</string>
	<key>ProgramArguments</key>
	<array><string>/bin/sh</string><string>-c</string><string>` + text + `</string></array>
	<key>RunAtLoad</key><true/>
</dict>
</plist>
`
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// foreignRules returns the rules in pf's main ruleset that are neither macOS's own
// anchors nor ExtraBlocker's. Loading a trial replaces the main ruleset, and with it
// anchors that system services add while they run.
func foreignRules(out string) []string {
	var foreign []string
	for _, l := range ruleLines(out) {
		f := strings.Fields(l)
		if len(f) >= 2 && strings.HasSuffix(f[0], "anchor") && (f[1] == `"com.apple/*"` || f[1] == `"`+macAnchorName+`"`) {
			continue
		}
		foreign = append(foreign, l)
	}
	return foreign
}

var pfRuleWords = map[string]bool{"pass": true, "block": true, "match": true, "scrub": true, "nat": true,
	"rdr": true, "binat": true, "no": true, "antispoof": true, "dummynet": true, "table": true, "anchor": true,
	"scrub-anchor": true, "nat-anchor": true, "rdr-anchor": true, "binat-anchor": true, "dummynet-anchor": true}

// ruleLines keeps the lines of pfctl's output that are rules, leaving out notices
// such as "No ALTQ support in kernel".
func ruleLines(out string) []string {
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		if f := strings.Fields(l); len(f) > 0 && pfRuleWords[f[0]] {
			lines = append(lines, l)
		}
	}
	return lines
}

var tokenLine = regexp.MustCompile(`(?m)^Token\s*:\s*(\d+)\s*$`)

// parseToken finds the reference `pfctl -E` hands out.
func parseToken(out string) (string, bool) {
	m := tokenLine.FindStringSubmatch(out)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// freshName is a name no cache has seen, under a zone that has no such names.
func freshName() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("extrablocker-%x.example.com", b)
}

// ask sends name to the DNS server at addr over UDP and returns the reply's rcode and
// its number of answer and authority records. The internet's answer about a name
// that does not exist still carries the zone's SOA. A resolver's own answer carries
// nothing.
func ask(addr, name string, timeout time.Duration) (rcode, records int, err error) {
	c, err := net.DialTimeout("udp", addr, timeout)
	if err != nil {
		return 0, 0, err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(timeout))
	var id [2]byte
	_, _ = rand.Read(id[:])
	query := resolver.BuildQuery(binary.BigEndian.Uint16(id[:]), name, 1)
	q, err := resolver.ParseQuestion(query)
	if err != nil {
		return 0, 0, err
	}
	if _, err := c.Write(query); err != nil {
		return 0, 0, err
	}
	buf := make([]byte, 4096)
	for {
		n, err := c.Read(buf)
		if err != nil {
			return 0, 0, err
		}
		if resp := buf[:n]; resolver.Matches(query, q, resp) {
			return int(resp[3] & 0x0f), int(binary.BigEndian.Uint16(resp[6:8])) + int(binary.BigEndian.Uint16(resp[8:10])), nil
		}
	}
}

func describe(code, records int, err error) string {
	switch {
	case err != nil:
		return err.Error()
	case code == 2:
		return "SERVFAIL"
	case code != 0 && code != 3:
		return lang.T("try.rcode", "code", code)
	case records == 0:
		return lang.T("try.notInternet")
	}
	return lang.T("try.noError")
}

// pfNotices are lines pfctl writes on every run, not about what went wrong.
var pfNotices = []string{"ALTQ", "Use of -f option", "present in the main ruleset", "See /etc/pf.conf for further details"}

// firstLine is the first line worth showing of a tool's output, in plain text: dig
// starts its lines with ";;" and joins clauses with semicolons.
func firstLine(out string, err error) string {
next:
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimLeft(l, "; \t"); l == "" {
			continue
		}
		for _, n := range pfNotices {
			if strings.Contains(l, n) {
				continue next
			}
		}
		return strings.ReplaceAll(strings.TrimSpace(l), "; ", ", ")
	}
	if err != nil {
		return err.Error()
	}
	return ""
}
