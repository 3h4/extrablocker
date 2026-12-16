package main

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"os/user"
	"strings"
	"time"

	"extrablocker/accounts"
)

const hasAccounts = true

// openAccounts opens the accounts in GNOME's or KDE's settings.
func openAccounts() error {
	for _, c := range [][]string{{"gnome-control-center", "system", "users"}, {"systemsettings", "kcm_users"}} {
		if path, err := exec.LookPath(c[0]); err == nil {
			return exec.Command(path, c[1:]...).Start()
		}
	}
	return errors.ErrUnsupported
}

// linuxAccounts reads the accounts itself. What needs an administrator is done by
// `extrablocker account`, see the package accounts.
type linuxAccounts struct{}

func realAccounts() accountSystem { return linuxAccounts{} }

// current is empty where the wizard cannot do its work, and it is then not offered.
func (linuxAccounts) current() AdminAccount {
	u, err := user.Current()
	if err != nil || u.Uid == "0" || !accounts.Supported() {
		return AdminAccount{}
	}
	name, _, _ := strings.Cut(u.Name, ",")
	if name == "" {
		name = u.Username
	}
	return AdminAccount{u.Username, name}
}

func (linuxAccounts) people() []AdminAccount {
	var all []AdminAccount
	for _, p := range accounts.People() {
		all = append(all, AdminAccount(p))
	}
	return all
}

func (l linuxAccounts) admins() []AdminAccount {
	var all []AdminAccount
	for _, p := range l.people() {
		if accounts.IsAdmin(p.User) {
			all = append(all, p)
		}
	}
	return all
}

// isAdmin counts a group such as docker too, since it opens the padlock just as well.
func (linuxAccounts) isAdmin(name string) bool {
	return accounts.IsAdmin(name) || len(accounts.RootGroups(name)) > 0
}

func (linuxAccounts) groups(name string) []string { return accounts.RootGroups(name) }
func (linuxAccounts) exists(name string) bool     { return accounts.Exists(name) }
func (linuxAccounts) hasToken(string) bool        { return false } // only on a Mac
func (linuxAccounts) passwordWorks(name, password string) bool {
	return accounts.PasswordWorks(name, password)
}

// asRoot runs `extrablocker account` after the system's own dialog, with the new
// password on standard input.
func asRoot(password string, args ...string) (string, error) {
	c := exec.Command("pkexec", append([]string{cliPath(), "account", "--lang=" + lang().Code}, args...)...)
	c.Stdin = strings.NewReader(password)
	out, err := c.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		err = errors.New(lastLine(string(exit.Stderr)))
	}
	return string(out), err
}

// The full name shares its field with rooms and phones, and the file with colons.
func (linuxAccounts) create(name, fullName, password string) error {
	_, err := asRoot(password, "create", name, strings.NewReplacer(":", " ", ",", " ").Replace(fullName))
	return err
}

func (linuxAccounts) setPassword(name, password string) error {
	_, err := asRoot(password, "password", name)
	return err
}

// makeStandard runs with the other administrator's name and password, so it cannot run
// unless they work. Without a password the system asks for an administrator.
func (linuxAccounts) makeStandard(name, admin, password string) (string, error) {
	var out string
	var err error
	if password == "" {
		out, err = asRoot("", "standard", name, admin)
	} else if out, err = accounts.AsAdmin(admin, password, cliPath(), "account", "--lang="+lang().Code, "standard", name, admin); err != nil {
		err = errors.New(lastLine(err.Error()))
	}
	if err != nil {
		return "", err
	}
	var left accounts.Left
	if err := json.Unmarshal([]byte(lastLine(out)), &left); err != nil {
		return "", err
	}
	return leftText(left), nil
}

func leftText(left accounts.Left) string {
	var all []string
	if len(left.Rules) > 0 {
		all = append(all, T("acc.left.rules", "rules", strings.Join(left.Rules, ", ")))
	}
	if left.Root {
		all = append(all, T("acc.left.root"))
	}
	return strings.Join(all, " ")
}

// session is this start of the computer. Logging out and in is not enough on Linux,
// where the person's own services keep the old groups for a while.
func (linuxAccounts) session() string {
	id, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
	return strings.TrimSpace(string(id))
}

// logOut asks the desktop to restart the computer. GNOME and KDE show their own
// question first, where the person can save their work or cancel.
func (linuxAccounts) logOut() error {
	for _, c := range [][]string{
		{"gnome-session-quit", "--reboot"},
		{"busctl", "--user", "call", "org.kde.LogoutPrompt", "/LogoutPrompt", "org.kde.LogoutPrompt", "promptReboot"},
	} {
		cmd := exec.Command(c[0], c[1:]...)
		if cmd.Start() != nil {
			continue
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case err := <-done:
			if err == nil {
				return nil
			}
		case <-time.After(3 * time.Second): // it waits for the person's answer
			return nil
		}
	}
	return errors.ErrUnsupported
}
