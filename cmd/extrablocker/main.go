// extrablocker: ExtraBlocker from the terminal. With no arguments in a terminal it opens
// a menu you move through with the arrow keys. Same rules as the app: adding is free,
// everything that loosens the blocking needs the padlock.
package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"extrablocker/core"
	"extrablocker/install"
	"extrablocker/store"
	built "extrablocker/version"
)

const version = built.Version

type args struct {
	pos   []string
	flags map[string]string
	bools map[string]bool
}

var valueFlags = map[string]bool{"policy": true, "list": true, "from": true, "os": true, "write": true,
	"seed": true, "root": true, "minutes": true, "lang": true}

func parseArgs(raw []string) args {
	a := args{flags: map[string]string{}, bools: map[string]bool{}}
	for i := 0; i < len(raw); i++ {
		s := raw[i]
		if !strings.HasPrefix(s, "--") || s == "--" {
			a.pos = append(a.pos, s)
			continue
		}
		name := strings.TrimPrefix(s, "--")
		if eq := strings.Index(name, "="); eq >= 0 {
			a.flags[name[:eq]] = name[eq+1:]
			continue
		}
		if valueFlags[name] && i+1 < len(raw) {
			a.flags[name] = raw[i+1]
			i++
			continue
		}
		a.bools[name] = true
	}
	return a
}

func (a args) arg(i int) string {
	if i < len(a.pos) {
		return a.pos[i]
	}
	return ""
}

// Output

var useColor = func() bool {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	info, err := os.Stdout.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}()

func paint(code, s string) string {
	if !useColor {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func bold(s string) string  { return paint("1", s) }
func dim(s string) string   { return paint("2", s) }
func red(s string) string   { return paint("31", s) }
func green(s string) string { return paint("32", s) }
func amber(s string) string { return paint("33", s) }

func isTerminal() bool {
	in, err1 := os.Stdin.Stat()
	out, err2 := os.Stdout.Stat()
	return err1 == nil && err2 == nil && in.Mode()&os.ModeCharDevice != 0 && out.Mode()&os.ModeCharDevice != 0
}

// Where the policy lives

// serviceInstalled is a variable so that the tests can stand in for it.
var serviceInstalled = install.Installed

// openStore finds the policy. An installed service that does not answer is not the same as
// none: a block added to the development mode's lists would block nothing.
func openStore(a args) (store.Store, error) {
	if p := a.flags["policy"]; p != "" {
		return &store.File{Path: p}, nil
	}
	if p := os.Getenv("EXTRABLOCKER_POLICY"); p != "" {
		return &store.File{Path: p}, nil
	}
	if store.ServiceAvailable() || serviceInstalled() {
		return &store.Service{Socket: store.SocketPath}, nil
	}
	if _, err := os.Stat(store.DemoPath()); err == nil {
		return &store.File{Path: store.DemoPath()}, nil
	}
	return nil, errors.New(T("cli.err.noStore"))
}

// silent says whether the error is that nobody listens where the installed service should:
// it is starting, or it is stopped.
func silent(err error) bool {
	var dial *net.OpError
	return errors.As(err, &dial) && dial.Op == "dial" && dial.Net == "unix" && os.Getenv("EXTRABLOCKER_SOCKET") == ""
}

func main() {
	a := parseArgs(os.Args[1:])
	code := run(a)
	if a.bools["pause"] {
		// The window is this program's own and closes with it, see install.ps1.
		ask("\n" + T("cli.install.closeWindow"))
	}
	os.Exit(code)
}

// run carries out the command and says how it went, as the program's exit code.
func run(a args) int {
	if l := a.flags["lang"]; l != "" {
		setLanguage(l)
	}
	cmd := a.arg(0)
	// The language is chosen before anything is printed. stop chooses it after the DNS
	// is back, since on a Mac that asks the system.
	if cmd != "stop" {
		texts()
	}
	if a.bools["help"] || cmd == "help" {
		fmt.Print(T("cli.usage"))
		return 0
	}
	if cmd == "version" || a.bools["version"] {
		fmt.Println("extrablocker", version)
		return 0
	}
	var err error
	switch cmd {
	case "demo":
		err = cmdDemo(a)
	case "protect":
		err = cmdProtect(a)
	case "install":
		err = cmdInstall(a)
	case "uninstall":
		err = cmdUninstall(a)
	case "account":
		err = cmdAccount(a)
	case "stop":
		err = cmdStop()
	case "start":
		err = cmdStart()
	default:
		err = withStore(a, cmd)
	}
	if err != nil {
		var locked *store.LockedError
		if errors.As(err, &locked) {
			fmt.Fprintln(os.Stderr, red(T("cli.locked"))+" "+locked.Error()+".")
			fmt.Fprintln(os.Stderr, dim(unlockHint(a)))
			return 2
		}
		if silent(err) {
			err = errors.New(T("cli.err.silent", "command", adminCommand("start")))
		}
		fmt.Fprintln(os.Stderr, red(T("cli.error"))+" "+err.Error())
		return 1
	}
	return 0
}

func unlockHint(a args) string {
	if s, err := openStore(a); err == nil {
		if _, ok := s.(*store.Service); ok {
			return T("cli.unlockHint.service")
		}
	}
	return T("cli.unlockHint.practice")
}

func withStore(a args, cmd string) error {
	s, err := openStore(a)
	if err != nil {
		return err
	}
	pol, err := s.Load()
	if err != nil {
		return err
	}
	switch cmd {
	case "":
		if !isTerminal() {
			fmt.Print(T("cli.usage"))
			return nil
		}
		return runMenu(s, pol)
	case "status":
		return cmdStatus(s, pol)
	case "lists", "ls":
		return cmdLists(pol)
	case "show":
		return cmdShow(pol, a)
	case "why":
		return cmdWhy(pol, a)
	case "add", "block":
		return cmdAddRule(s, pol, a, false)
	case "except", "exception":
		return cmdAddRule(s, pol, a, true)
	case "remove", "rm":
		return cmdRemove(s, pol, a)
	case "new":
		return cmdNew(s, pol, a)
	case "rename":
		return cmdRename(s, pol, a)
	case "delete":
		return cmdDelete(s, pol, a)
	case "text":
		fmt.Print(core.RenderText(pol))
		return nil
	case "edit":
		return editText(s, pol)
	case "import":
		return cmdImport(s, pol, a)
	case "unlock":
		if err := s.Unlock(); err != nil {
			return err
		}
		fmt.Println(amber(T("cli.unlocked")) + " " + dim(T("cli.unlocked.cli")))
		return nil
	case "lock":
		if err := s.Lock(); err != nil {
			return err
		}
		fmt.Println(green(T("cli.lockedNow")))
		return nil
	}
	return errors.New(T("cli.err.unknownCommand", "command", cmd))
}

// Shared helpers

func now() int { return core.MinuteOfWeek(time.Now()) }

func ordinary(p core.Policy) []core.List {
	var out []core.List
	for _, l := range p.Lists {
		if l.Purpose == "" {
			out = append(out, l)
		}
	}
	return out
}

// findList matches a list by name: exact, then a unique beginning, then a unique part.
func findList(p *core.Policy, name string) (*core.List, error) {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" {
		return nil, errors.New(T("cli.err.whichList"))
	}
	if n == "dns" || n == strings.ToLower(core.DNSListName) || n == strings.ToLower(T("list.dns")) {
		if l := core.FindDNSList(p); l != nil {
			return l, nil
		}
	}
	for i := range p.Lists {
		if name := p.Lists[i].Name; strings.ToLower(name) == n || strings.ToLower(core.ListName(name)) == n {
			return &p.Lists[i], nil
		}
	}
	for _, match := range []func(string) bool{
		func(s string) bool { return strings.HasPrefix(s, n) },
		func(s string) bool { return strings.Contains(s, n) },
	} {
		var hits []*core.List
		for i := range p.Lists {
			if name := p.Lists[i].Name; match(strings.ToLower(name)) || match(strings.ToLower(core.ListName(name))) {
				hits = append(hits, &p.Lists[i])
			}
		}
		if len(hits) == 1 {
			return hits[0], nil
		}
		if len(hits) > 1 {
			var names []string
			for _, h := range hits {
				names = append(names, core.ListName(h.Name))
			}
			return nil, errors.New(T("cli.err.manyLists", "name", name, "lists", join(names)))
		}
	}
	return nil, errors.New(T("cli.err.noList", "name", name))
}

func findDemoSource() string {
	dir, _ := os.Getwd()
	for i := 0; i < 4 && dir != "" && dir != "/"; i++ {
		p := filepath.Join(dir, "Block Lists - common.ctbbl")
		if _, err := os.Stat(p); err == nil {
			return p
		}
		dir = filepath.Dir(dir)
	}
	return ""
}
