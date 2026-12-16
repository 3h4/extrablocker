package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// Reads only, and never tries a password on an account that exists.
func TestRealAccountsRead(t *testing.T) {
	m := macAccounts{}
	const nobody = "extrablocker-no-such-account"
	if m.exists(nobody) || m.isAdmin(nobody) || m.hasToken(nobody) || m.passwordWorks(nobody, "x") {
		t.Error("an account that does not exist")
	}
	if !m.exists("root") || !m.isAdmin("root") {
		t.Error("root exists and is in the admin group")
	}
	for _, a := range m.admins() {
		if a.User == "root" || !m.isAdmin(a.User) {
			t.Errorf("%q is not one of the administrators", a.User)
		}
	}
}

// The person running the tests is in the list, first and once.
func TestRealAccountsList(t *testing.T) {
	all := allAccounts(macAccounts{})
	if len(all) == 0 || !all[0].You || all[0].Name == "" {
		t.Fatal("the person must be first")
	}
	for _, a := range all[1:] {
		if a.You {
			t.Error("the person is there twice")
		}
	}
}

// A login is told from the next one by its login window, the person's own.
func TestLoginSession(t *testing.T) {
	ps := `    0     1 Fri Dec 25 06:41:03 2026     /sbin/launchd
  502   180 Fri Dec 25 06:41:10 2026     /System/Library/CoreServices/loginwindow.app/Contents/MacOS/loginwindow
  501   189 Fri Dec 25 06:41:11 2026     /System/Library/CoreServices/loginwindow.app/Contents/MacOS/loginwindow`
	if got := loginSession(ps, "501"); got != "189 Fri Dec 25 06:41:11 2026" {
		t.Errorf("%q", got)
	}
	if got := loginSession(ps, "503"); got != "" {
		t.Errorf("somebody not logged in: %q", got)
	}
	if one, two := (macAccounts{}).session(), (macAccounts{}).session(); one != two {
		t.Errorf("the same login is %q and %q", one, two)
	}
}

// The scripts are compiled, never run, with names and a password full of quotes.
func TestAccountScriptsCompile(t *testing.T) {
	script := standardScript("al'ex", `bo"ss`, `a"b\c'd$(x)`)
	if !strings.Contains(script, `password "a\"b\\c'd$(x)" with administrator`) {
		t.Fatalf("quoting: %s", script)
	}
	own := standardScript("alex", "boss", "")
	if strings.Contains(own, "password") || strings.Contains(own, "user name") {
		t.Fatalf("macOS must ask: %s", own)
	}
	for _, script := range []string{script, own, logOutScript} {
		out := t.TempDir() + "/s.scpt"
		c := exec.Command("/usr/bin/osacompile", "-o", out, "-")
		c.Stdin = strings.NewReader(script)
		if b, err := c.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
		if _, err := os.Stat(out); err != nil {
			t.Fatal(err)
		}
	}
}
