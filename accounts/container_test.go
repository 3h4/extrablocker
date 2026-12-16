package accounts

import (
	"os"
	"os/user"
	"strings"
	"testing"
)

// TestInContainer changes real accounts, so it runs only in the throwaway container of
// packaging/linux/try-accounts.sh, as a person who is an administrator.
func TestInContainer(t *testing.T) {
	command := os.Getenv("EXTRABLOCKER_ACCOUNTS_TRY")
	if command == "" {
		t.Skip("only in a container")
	}
	me, _ := user.Current()
	const password = "abcd-efgh-jkmn-pqrs"
	run := func(by, pass string, args ...string) (string, error) {
		return AsAdmin(by, pass, append([]string{command, "account"}, args...)...)
	}
	if !IsAdmin(me.Username) || len(RootGroups(me.Username)) == 0 || !PasswordWorks(me.Username, "own") {
		t.Fatal("the person starts as an administrator", groups(me.Username))
	}
	if _, err := run(me.Username, "own", "standard", me.Username, "nobody"); err == nil || !IsAdmin(me.Username) {
		t.Fatal("without another administrator nothing changes", err)
	}
	// The new password on standard input, as pkexec passes it on.
	out, err := asRootInTest(me.Username, "own", password, command, "account", "create", "itadmin", "IT admin")
	if err != nil {
		t.Fatal(out, err)
	}
	if !Exists("itadmin") || !IsAdmin("itadmin") || !PasswordWorks("itadmin", password) || PasswordWorks("itadmin", "wrong") {
		t.Fatal("itadmin must be an administrator with that password only")
	}
	if _, err := run("itadmin", "wrong", "standard", me.Username, "itadmin"); err == nil || !IsAdmin(me.Username) {
		t.Fatal("a wrong password changes nothing", err)
	}
	if out, err = run("itadmin", password, "standard", me.Username, "itadmin"); err != nil {
		t.Fatal(out, err)
	}
	if IsAdmin(me.Username) || len(RootGroups(me.Username)) > 0 || PasswordWorks(me.Username, "own") {
		t.Fatal("the person must be standard", groups(me.Username))
	}
	if !strings.Contains(out, "/usr/bin/uptime") {
		t.Error("the rule that is left must be told:", out)
	}
	if !PasswordWorks("itadmin", password) {
		t.Fatal("itadmin must still work")
	}
	t.Log(strings.TrimSpace(out))
}

func asRootInTest(admin, password, input string, program ...string) (string, error) {
	line := "exec sudo -k -S -p '' '" + strings.Join(program, "' '") + "'"
	return command(password+"\n"+password+"\n"+input, "su", admin, "-c", line)
}
