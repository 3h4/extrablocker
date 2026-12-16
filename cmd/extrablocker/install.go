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
	"extrablocker/service"
	"extrablocker/sysdns"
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
	if err := install.Run(plan, o, os.Stdout); err != nil {
		return err
	}
	if o.Root != "" {
		fmt.Println(green(T("cli.install.doneRoot", "folder", o.Root)) + " " + dim(T("cli.nothingChanged")))
		return nil
	}
	fmt.Println(green(T("cli.install.done")) + " " + T("cli.install.status"))
	return nil
}

func cmdUninstall(a args) error {
	o := install.Options{GOOS: runtime.GOOS, Root: a.flags["root"], Purge: a.bools["purge"]}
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
	if err := install.Run(plan, o, os.Stdout); err != nil {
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

// cmdStart starts the installed service again after cmdStop.
func cmdStart() error {
	if err := needAdmin("", "start"); err != nil {
		return err
	}
	return install.Run(install.Start(runtime.GOOS), install.Options{}, os.Stdout)
}

func recoverNow() error {
	report, err := service.Recover(runtime.GOOS, sysdns.ExecRunner{}, sysdns.For(runtime.GOOS))
	texts() // the language, now that the DNS is back
	fmt.Print(report.Text())
	return err
}

func needAdmin(root, cmd string) error {
	if root != "" || admin.Is() {
		return nil
	}
	if runtime.GOOS == "windows" {
		return errors.New(T("cli.err.adminWindows", "command", cmd))
	}
	command := "sudo extrablocker " + cmd
	if !maySudo() {
		command = "su <admin> -c '" + command + "'"
	}
	return errors.New(T("cli.err.admin", "command", command))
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
