package main

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"extrablocker/admin"
	"extrablocker/install"
	"extrablocker/protect"
	"extrablocker/service"
	"extrablocker/sysdns"
)

// Tests stand in for these.
var (
	isAdmin        = admin.Is
	runPlan        = install.Run
	reloadFirewall = protect.ReloadFirewall
)

func cmdInstall(a args) error {
	from := a.flags["from"]
	if from == "" {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		from = filepath.Dir(exe)
	}
	o := install.Options{GOOS: runtime.GOOS, Root: a.flags["root"], From: from, Seed: a.flags["seed"],
		NoBrowserPolicy: a.bools["no-browser-policy"],
		NoOpen:          a.bools["no-open"], Language: a.flags["lang"]}
	if goos := a.flags["os"]; goos != "" {
		if o.Root == "" && !a.bools["plan"] && goos != runtime.GOOS {
			return errors.New(T("cli.err.osFlag"))
		}
		o.GOOS = goos
	}
	plan, err := install.Install(o)
	if err != nil {
		return err
	}
	fmt.Print(plan.Text())
	if a.bools["plan"] {
		return nil
	}
	if err := needAdmin(o.Root, "install"); err != nil {
		return err
	}
	if !a.bools["yes"] && !confirm("\n"+bold(T("cli.install.now"))) {
		fmt.Println(T("cli.cancelledNothing"))
		return nil
	}
	if err := runPlan(plan, o, os.Stdout); err != nil {
		return err
	}
	if o.Root != "" {
		fmt.Println(green(T("cli.install.doneRoot", "folder", o.Root)) + " " + dim(T("cli.nothingChanged")))
		return nil
	}
	firewallAgain()
	fmt.Println(green(T("cli.install.done")) + " " + T("cli.install.status"))
	return nil
}

// firewallAgain loads an installed firewall that cmdStop has emptied. The service is up
// either way.
func firewallAgain() {
	if there, err := reloadFirewall(); err != nil {
		fmt.Println(amber(T("cli.start.firewallOff", "problem", err.Error())))
	} else if there {
		fmt.Println(green(T("cli.start.firewallOn")))
	}
}

func cmdUninstall(a args) error {
	o := install.Options{GOOS: runtime.GOOS, Root: a.flags["root"], Purge: a.bools["purge"], KeepApp: a.bools["keep-app"]}
	plan, err := install.Uninstall(o, recoverNow)
	if err != nil {
		return err
	}
	fmt.Print(plan.Text())
	if a.bools["plan"] {
		return nil
	}
	if err := needAdmin(o.Root, "uninstall"); err != nil {
		return err
	}
	if !a.bools["yes"] && !confirm("\n"+bold(T("cli.uninstall.now"))) {
		fmt.Println(T("cli.cancelledNothing"))
		return nil
	}
	if err := runPlan(plan, o, os.Stdout); err != nil {
		return err
	}
	fmt.Println(green(T("cli.uninstall.done")))
	return nil
}

// cmdStop is the recovery command. It must work with DNS dead and the installation
// broken, so it uses nothing but this program and the system's own tools.
func cmdStop() error {
	if err := needAdmin("", "stop"); err != nil {
		return err
	}
	return recoverNow()
}

// cmdStart starts the installed service and its firewall again after cmdStop.
func cmdStart() error {
	if err := needAdmin("", "start"); err != nil {
		return err
	}
	if err := runPlan(install.Start(runtime.GOOS), install.Options{}, os.Stdout); err != nil {
		return err
	}
	firewallAgain()
	return nil
}

func recoverNow() error {
	report, err := service.Recover(runtime.GOOS, sysdns.ExecRunner{}, sysdns.For(runtime.GOOS))
	texts() // the language, now that the DNS is back
	fmt.Print(report.Text())
	return err
}

func needAdmin(root, cmd string) error {
	if root != "" || isAdmin() {
		return nil
	}
	if runtime.GOOS == "windows" {
		return errors.New(T("cli.err.adminWindows", "command", cmd))
	}
	return errors.New(T("cli.err.admin", "command", adminCommand(cmd)))
}

// adminCommand is what to type for a command of this program that needs an administrator.
func adminCommand(cmd string) string {
	command := "extrablocker " + cmd
	switch {
	case runtime.GOOS == "windows": // in a PowerShell opened as an administrator
		return command
	case !maySudo():
		return "su <admin> -c 'sudo " + command + "'"
	}
	return "sudo " + command
}

// maySudo is false for an account on a Mac that is not an administrator, which sudo
// refuses. It is what the app's wizard makes of the person's own.
func maySudo() bool {
	if runtime.GOOS != "darwin" {
		return true
	}
	u, err := user.Current()
	if err != nil {
		return true
	}
	groups, err := u.GroupIds()
	return err != nil || slices.Contains(groups, "80") // admin
}

// groupDigits writes 1234567 as "1 234 567".
func groupDigits(n uint64) string {
	s := fmt.Sprint(n)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(' ')
		}
		b.WriteRune(c)
	}
	return b.String()
}
