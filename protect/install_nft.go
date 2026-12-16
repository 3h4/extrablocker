package protect

// Installing the firewall on Linux for good: `extrablocker protect apply --firewall`,
// which the app runs through the system's own administrator dialog.
//
// The rules follow the service: systemd loads them when it starts and takes them away
// when it is stopped, so stopping Extra Blocker never leaves a computer without DNS. The
// install checks DNS before it changes anything and again with the rules loaded, and
// takes everything away at once if DNS no longer works.

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"extrablocker/locale/lang"
	"extrablocker/resolver"
	"extrablocker/sysdns"
)

const (
	linuxFolder   = "/etc/extrablocker"
	linuxNftPath  = linuxFolder + "/dnslock.nft"
	linuxUnit     = "extrablocker-dnslock.service"
	linuxUnitPath = "/etc/systemd/system/" + linuxUnit
	linuxDaemon   = "/usr/local/bin/extrablockerd"
)

// LinuxFirewallFiles are the files of an installed firewall, its systemd unit, and the
// folder that is empty without them, for the uninstaller.
func LinuxFirewallFiles() (unit string, files []string, folder string) {
	return linuxUnit, []string{linuxUnitPath, linuxNftPath}, linuxFolder
}

// nftInstall is one installation. Tests replace what it touches.
type nftInstall struct {
	Out      io.Writer
	Root     string // put in front of every file path, empty for real
	Run      sysdns.Runner
	Healthy  func() error
	Ask      func(name string) (rcode, records int, err error)
	Pointing func() (pointing, total int, err error)
	// AsPerson asks the system's DNS about a new name as an account that is not root,
	// which the rules let through.
	AsPerson func() (string, error)
}

func newNftInstall(out io.Writer) *nftInstall {
	return &nftInstall{Out: out, Run: sysdns.ExecRunner{},
		Healthy:  func() error { return resolver.Health("127.0.0.1:53", 2*time.Second) },
		Ask:      func(name string) (int, int, error) { return ask("127.0.0.1:53", name, 6*time.Second) },
		Pointing: sysdns.For("linux").Pointing,
		AsPerson: func() (string, error) {
			self, err := os.Executable()
			if err != nil {
				return "", err
			}
			const nobody = 65534
			return runAs(nobody, nobody, 30*time.Second, self, "protect", "ask")
		},
	}
}

// Install writes the plan and loads the rules. It returns with the firewall loaded, or
// with nothing of it left. One that is installed already is installed again, which also
// loads rules that another program has removed.
func (t *nftInstall) Install() error {
	if _, err := os.Stat(t.Root + linuxDaemon); err != nil {
		return errors.New(lang.T("try.err.notInstalled"))
	}
	n, total, err := t.Pointing()
	if err != nil {
		return errors.New(lang.T("try.err.readDNS", "error", err.Error()))
	}
	if n < total || total == 0 {
		return errors.New(lang.T("try.err.notAll", "count", n, "total", total))
	}
	fmt.Fprintln(t.Out, lang.T("try.beforeInstall"))
	if err := t.dnsWorks(); err != nil {
		return errors.New(lang.T("try.err.worse", "problem", err.Error()))
	}
	for _, s := range linuxFirewall().Steps {
		if s.Path != "" {
			if err := os.MkdirAll(filepath.Dir(t.Root+s.Path), 0o755); err != nil {
				return t.undo(err.Error())
			}
			if err := os.WriteFile(t.Root+s.Path, []byte(s.Content), 0o644); err != nil {
				return t.undo(err.Error())
			}
			continue
		}
		if out, err := t.Run.Run(30*time.Second, s.Command[0], s.Command[1:]...); err != nil {
			return t.undo(lang.T("try.err.nftLoad", "reason", firstLine(out, err)))
		}
	}
	if !t.loaded() {
		return t.undo(lang.T("try.err.nftEmpty"))
	}
	t.say("✓", lang.T("try.ok.nft"))
	if err := t.dnsWorks(); err != nil {
		return t.undo(err.Error())
	}
	fmt.Fprintln(t.Out, lang.T("try.installed"))
	return nil
}

func (t *nftInstall) loaded() bool {
	out, err := t.Run.Run(10*time.Second, "nft", "list", "table", "inet", "extrablocker")
	return err == nil && strings.Contains(out, "reject")
}

// undo takes the rules away first, whatever systemd says, and then the rest.
func (t *nftInstall) undo(why string) error {
	t.say("!", why)
	_, _ = t.Run.Run(10*time.Second, "nft", "delete", "table", "inet", "extrablocker")
	_, _ = t.Run.Run(30*time.Second, "systemctl", "disable", "--now", linuxUnit)
	var left []string
	_, files, folder := LinuxFirewallFiles()
	for _, p := range files {
		if err := os.Remove(t.Root + p); err != nil && !os.IsNotExist(err) {
			left = append(left, p)
		}
	}
	_ = os.Remove(t.Root + folder) // refused if there is something else in it
	_, _ = t.Run.Run(30*time.Second, "systemctl", "daemon-reload")
	if t.loaded() {
		left = append(left, "table inet extrablocker")
	}
	if len(left) > 0 {
		return errors.New(lang.T("try.err.installLeft", "problem", why, "left", strings.Join(left, ", ")))
	}
	return errors.New(lang.T("try.err.nftUndone", "problem", why))
}

func (t *nftInstall) say(mark, s string) { fmt.Fprintln(t.Out, "  "+mark+" "+s) }

func (t *nftInstall) dnsWorks() error {
	return dnsWorks(func(s string) { t.say("✓", s) }, t.Healthy, t.Ask, func() (string, bool) {
		out, err := t.AsPerson()
		return firstLine(out, err), err == nil
	})
}

// AskSystem asks the system's DNS about a new name, as ordinary programs do.
func AskSystem() error {
	b, err := os.ReadFile("/etc/resolv.conf")
	if err != nil {
		return err
	}
	return askServers(nameservers(string(b)), func(server string) (int, int, error) {
		return ask(server, freshName(), 5*time.Second)
	})
}

func askServers(servers []string, ask func(server string) (rcode, records int, err error)) error {
	err := errors.New("no nameserver in /etc/resolv.conf")
	for _, s := range servers {
		code, records, e := ask(s)
		if e == nil && (code == 0 || code == 3) {
			return nil
		}
		err = errors.New(describe(code, records, e))
	}
	return err
}

func nameservers(conf string) []string {
	var all []string
	for _, l := range strings.Split(conf, "\n") {
		if f := strings.Fields(l); len(f) >= 2 && f[0] == "nameserver" {
			all = append(all, net.JoinHostPort(f[1], "53"))
		}
	}
	return all
}
