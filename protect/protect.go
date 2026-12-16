// Package protect is the DNS protection: what stops browsers and apps from asking any
// DNS other than ExtraBlocker. It has three layers:
//
//  1. The DNS services list (core.DNSServicesList): public DoH services are blocked by
//     name, so a browser cannot even find them. Works through the normal blocking.
//  2. Browser policy: secure DNS is switched off and locked in Chrome, Edge, Brave and
//     Firefox, and Windows' own DoH is prohibited.
//  3. Firewall: only the local resolver may send DNS out (ports 53 and 853), and the
//     addresses of the big DoH services are refused on 443 and 853.
//
// Layers 2 and 3 change the system as an administrator. This package only describes
// them as a Plan (files to write, commands to run, how to undo it). `extrablocker
// protect plan` prints or writes the plan for review, and `apply` carries it out.
// There are no off switches anywhere else: undoing is an administrator's job.
package protect

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"extrablocker/admin"
	"extrablocker/locale/lang"
)

type Step struct {
	Title   string
	Path    string // file to write, if any
	Content string // its content
	Mode    os.FileMode
	Command []string // command to run after writing, if any
	Manual  string   // something a person has to do (macOS profile approval)
}

type Plan struct {
	Key      string // "browser" or "firewall"
	OS       string
	Title    string
	Summary  string
	Steps    []Step
	Undo     []Step
	Warnings []string
	Ready    bool // false when the plan must not be applied yet
}

type Options struct {
	// ResolverUser is the account (or accounts, separated by spaces) the local resolver
	// sends its upstream queries as. Empty: root, which extrablockerd runs as.
	ResolverUser string
	// ServiceProgram is the resolver's executable on Windows.
	ServiceProgram string
}

func DefaultOptions() Options {
	return Options{ServiceProgram: `C:\Program Files\ExtraBlocker\extrablockerd.exe`}
}

// Plans returns the browser and firewall plans for an operating system ("darwin",
// "linux" or "windows"). Any OS can be planned from any OS, for review.
func Plans(goos string, o Options) ([]Plan, error) {
	switch goos {
	case "darwin":
		return []Plan{macBrowser(), macFirewall(o)}, nil
	case "linux":
		return []Plan{linuxBrowser(), linuxFirewall(o)}, nil
	case "windows":
		return []Plan{windowsBrowser(), windowsFirewall(o)}, nil
	}
	return nil, errors.New(lang.T("protect.err.os", "os", goos))
}

// The big public DoH services by address. Blocked on 443 and 853 only, so nothing else
// on those addresses is affected. Check the list before installing.
var DoHIPv4 = []string{
	"8.8.8.8", "8.8.4.4", // Google
	"1.1.1.1", "1.0.0.1", "1.1.1.2", "1.0.0.2", "1.1.1.3", "1.0.0.3", // Cloudflare
	"9.9.9.9", "149.112.112.112", "9.9.9.10", "149.112.112.10", "9.9.9.11", "149.112.112.11", // Quad9
	"208.67.222.222", "208.67.220.220", "208.67.222.123", "208.67.220.123", // OpenDNS
	"94.140.14.14", "94.140.15.15", "94.140.14.140", "94.140.14.141", // AdGuard
	"185.228.168.9", "185.228.169.9", "185.228.168.168", "185.228.169.168", // CleanBrowsing
	"194.242.2.2", "194.242.2.3", "194.242.2.4", "194.242.2.5", "194.242.2.6", "194.242.2.9", // Mullvad
	"193.110.81.0", "185.253.5.0", // dns0.eu
	"45.90.28.0", "45.90.30.0", // NextDNS
	"76.76.2.0", "76.76.10.0", // Control D
	"185.222.222.222", "45.11.45.11", // DNS.SB
	"223.5.5.5", "223.6.6.6", // AliDNS
	"1.12.12.12", "120.53.53.53", // DNSPod
}

var DoHIPv6 = []string{
	"2001:4860:4860::8888", "2001:4860:4860::8844", // Google
	"2606:4700:4700::1111", "2606:4700:4700::1001", // Cloudflare
	"2620:fe::fe", "2620:fe::9", // Quad9
	"2620:119:35::35", "2620:119:53::53", // OpenDNS
	"2a10:50c0::ad1:ff", "2a10:50c0::ad2:ff", // AdGuard
	"2a07:a8c0::", "2a07:a8c1::", // NextDNS
	"2a07:e340::2", // Mullvad
	"2a0f:fc80::",  // dns0.eu
}

// Text renders a plan for people to read, in the program's language.
func (p Plan) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s (%s)\n%s\n", p.Title, p.OS, p.Summary)
	for _, w := range p.Warnings {
		fmt.Fprintf(&b, "\n  %s: %s\n", lang.T("plan.note"), w)
	}
	labels := lang.Labels("plan.write", "plan.run", "plan.do")
	b.WriteString("\n" + lang.T("plan.steps") + "\n")
	for i, s := range p.Steps {
		writeStep(&b, i+1, s, labels)
	}
	b.WriteString("\n" + lang.T("plan.undo") + "\n")
	for i, s := range p.Undo {
		writeStep(&b, i+1, s, labels)
	}
	return b.String()
}

func writeStep(b *strings.Builder, n int, s Step, labels []string) {
	fmt.Fprintf(b, "  %d. %s\n", n, s.Title)
	if s.Path != "" {
		fmt.Fprintf(b, "     %s %s\n", labels[0], s.Path)
	}
	if len(s.Command) > 0 {
		fmt.Fprintf(b, "     %s %s\n", labels[1], strings.Join(s.Command, " "))
	}
	if s.Manual != "" {
		fmt.Fprintf(b, "     %s %s\n", labels[2], s.Manual)
	}
}

// WriteFiles writes every file the plan would install into dir, for review. It never
// touches the system paths.
func WriteFiles(p Plan, dir string) ([]string, error) {
	var written []string
	for _, s := range append(append([]Step{}, p.Steps...), p.Undo...) {
		if s.Path == "" {
			continue
		}
		name := strings.NewReplacer("/", "_", `\`, "_", ":", "").Replace(strings.TrimLeft(s.Path, `/\`))
		target := filepath.Join(dir, p.OS, p.Key, name)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return written, err
		}
		if err := os.WriteFile(target, []byte(s.Content), 0o644); err != nil {
			return written, err
		}
		written = append(written, target)
	}
	readme := filepath.Join(dir, p.OS, p.Key, "PLAN.txt")
	if err := os.WriteFile(readme, []byte(p.Text()), 0o644); err != nil {
		return written, err
	}
	return append(written, readme), nil
}

// Apply carries out a plan on this computer. It needs an administrator, refuses a
// plan that is not ready, and stops at the first failing step.
func Apply(p Plan) error {
	if p.OS != runtime.GOOS {
		return errors.New(lang.T("plan.otherOS", "os", p.OS, "here", runtime.GOOS))
	}
	if !p.Ready {
		return errors.New(lang.T("protect.err.notReady", "warnings", strings.Join(p.Warnings, " ")))
	}
	if !admin.Is() {
		return errors.New(lang.T("plan.needsAdmin"))
	}
	for _, s := range p.Steps {
		if s.Path != "" {
			if err := os.MkdirAll(filepath.Dir(s.Path), 0o755); err != nil {
				return err
			}
			mode := s.Mode
			if mode == 0 {
				mode = 0o644
			}
			content := s.Content
			if strings.HasSuffix(strings.ToLower(s.Path), ".ps1") {
				content = "\ufeff" + content // PowerShell 5 reads UTF-8 only with the mark
			}
			if err := os.WriteFile(s.Path, []byte(content), mode); err != nil {
				return fmt.Errorf("%s: %w", s.Title, err)
			}
		}
		if len(s.Command) > 0 {
			if out, err := exec.Command(s.Command[0], s.Command[1:]...).CombinedOutput(); err != nil {
				return fmt.Errorf("%s: %v: %s", s.Title, err, strings.TrimSpace(string(out)))
			}
		}
	}
	return nil
}

// Check is one protection's state on this computer, read without changing anything.
type Check struct {
	Key    string // the plan it belongs to, "browser" or "firewall"
	Title  string
	State  string // "on", "off" or "unknown"
	Detail string
	// Fix is what the person can do about it without the installer: "profile" while
	// a Mac's browser profile is not installed, since only the person can approve it.
	// "firewall" while a Mac's firewall is not installed, which an administrator can
	// install from the app.
	Fix string
	// Code says what Detail says, for the app to put in the person's language:
	// on, missing-for, waiting, not-installed, all-browsers, files-missing, registry,
	// trying, not-yet, anchor-loaded, table-loaded, rules-present, installed-admin or
	// installed-root. Items are browser names, Count and Total policy files.
	Code         string
	Items        []string
	Count, Total int
}

// missing says that a protection is not on this computer. While its plan is not
// ready it is on no computer, so there is nothing for the person to fix.
func missing(ready bool) (detail, code string) {
	if ready {
		return lang.T("check.not-installed"), "not-installed"
	}
	return lang.T("check.not-yet"), "not-yet"
}

func fileContains(path, needle string) bool {
	b, err := os.ReadFile(path)
	return err == nil && strings.Contains(string(b), needle)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func run(name string, args ...string) (string, bool) {
	out, err := exec.Command(name, args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err == nil
}

// Status checks the browser policy and the firewall on this computer.
func Status() []Check {
	switch runtime.GOOS {
	case "darwin":
		return macStatus()
	case "linux":
		return linuxStatus()
	case "windows":
		return windowsStatus()
	}
	return nil
}
