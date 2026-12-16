// Package accounts reads and changes who is an administrator on Linux, for the app's
// wizard. Reading needs no rights. The changes are made by `extrablocker account`, which
// an administrator runs through the system's own dialog or with the password.
package accounts

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// adminGroups are those sudo and polkit know administrators by: sudo on Debian and
// Ubuntu, wheel on Fedora and Arch, and admin on old Ubuntus.
var adminGroups = []string{"sudo", "wheel", "admin"}

// rootGroups are other groups whose members can become root without being asked, through
// a container, a virtual machine, the disk itself or files that root runs.
var rootGroups = []string{"lxd", "incus-admin", "docker", "libvirt", "disk", "shadow", "staff"}

// Person is an account somebody can log in to.
type Person struct{ User, Name string }

// Left is what still gives an account rights when it is standard.
type Left struct {
	Rules []string // its own rules for sudo, such as "(root) NOPASSWD: /usr/bin/id"
	Root  bool     // the root account has a password of its own
}

// command runs a program without a window or a language of its own. Tests stand in for it.
var command = func(stdin, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, name, args...)
	c.Env = append(os.Environ(), "LC_ALL=C")
	c.Stdin = strings.NewReader(stdin)
	out, err := c.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if why := strings.TrimSpace(string(exit.Stderr)); why != "" {
			err = errors.New(why)
		}
	}
	return string(out), err
}

// Supported says whether the wizard can do its work: sudo is how an administrator
// becomes root, and su and pkexec are how the app asks.
func Supported() bool {
	for _, name := range []string{"sudo", "su", "pkexec", "gpasswd"} {
		if _, err := exec.LookPath(name); err != nil {
			return false
		}
	}
	return adminGroup() != ""
}

// adminGroup is the group a new administrator joins.
func adminGroup() string {
	for _, g := range adminGroups {
		if _, err := command("", "getent", "group", g); err == nil {
			return g
		}
	}
	return ""
}

// People are the accounts that belong to persons.
func People() []Person {
	out, _ := command("", "getent", "passwd")
	return people(out)
}

// People have numbers from 1000 up. nobody is at the very top, and a service has no shell.
func people(passwd string) []Person {
	var all []Person
	for _, line := range strings.Split(passwd, "\n") {
		f := strings.Split(line, ":")
		if len(f) != 7 {
			continue
		}
		uid, err := strconv.Atoi(f[2])
		if err != nil || uid < 1000 || uid >= 65000 || strings.HasSuffix(f[6], "/nologin") || strings.HasSuffix(f[6], "/false") {
			continue
		}
		name, _, _ := strings.Cut(f[4], ",") // the full name, then rooms and phones
		if name == "" {
			name = f[0]
		}
		all = append(all, Person{f[0], name})
	}
	return all
}

// groups are the account's groups as they are now, not as when it logged in.
func groups(user string) []string {
	out, _ := command("", "id", "-nG", "--", user)
	return strings.Fields(out)
}

func among(have, want []string) []string {
	return slices.DeleteFunc(slices.Clone(have), func(g string) bool { return !slices.Contains(want, g) })
}

// IsAdmin says whether sudo and polkit know the account as an administrator.
func IsAdmin(user string) bool { return len(among(groups(user), adminGroups)) > 0 }

// RootGroups are the account's other groups that give the same rights.
func RootGroups(user string) []string { return among(groups(user), rootGroups) }

// Exists says whether the name is taken, by a service too.
func Exists(user string) bool {
	_, err := command("", "getent", "passwd", "--", user)
	return err == nil
}

// AsAdmin runs a program as root, with an administrator's name and password: su becomes
// that account and sudo becomes root, so both have to work. The password goes in a pipe.
func AsAdmin(admin, password string, program ...string) (string, error) {
	if strings.ContainsAny(password, "\r\n") {
		return "", errors.New("not a password")
	}
	line := "exec sudo -k -S -p ''"
	for _, word := range program {
		line += " '" + strings.ReplaceAll(word, "'", `'\''`) + "'"
	}
	return command(password+"\n"+password+"\n", "su", admin, "-c", line)
}

// PasswordWorks says whether the password makes admin root.
func PasswordWorks(admin, password string) bool {
	out, err := AsAdmin(admin, password, "id", "-u")
	return err == nil && strings.TrimSpace(out) == "0"
}

// What follows runs as root.

var plainUser = regexp.MustCompile(`^[a-z][a-z0-9]{0,31}$`)

// Create makes an administrator. An account without its password is taken away again.
func Create(user, name, password string) error {
	if !plainUser.MatchString(user) || strings.ContainsAny(name, ":,\r\n") {
		return errors.New("not an account name")
	}
	if Exists(user) {
		return errors.New(user + " exists already")
	}
	group := adminGroup()
	if group == "" {
		return errors.New("no group for administrators")
	}
	args := []string{"-m", "-c", name, "-G", group}
	if _, err := os.Stat("/bin/bash"); err == nil {
		args = append(args, "-s", "/bin/bash")
	}
	if _, err := command("", "useradd", append(args, "--", user)...); err != nil {
		return err
	}
	if err := setPassword(user, password); err != nil {
		_, _ = command("", "userdel", "-r", "--", user)
		return err
	}
	return nil
}

// SetPassword gives an administrator a new password.
func SetPassword(user, password string) error {
	if !person(user) || !IsAdmin(user) {
		return errors.New(user + " is not an administrator")
	}
	return setPassword(user, password)
}

func setPassword(user, password string) error {
	if password == "" || strings.ContainsAny(password, "\r\n") {
		return errors.New("not a password")
	}
	_, err := command(user+":"+password+"\n", "chpasswd")
	return err
}

func person(user string) bool {
	return slices.ContainsFunc(People(), func(p Person) bool { return p.User == user })
}

// hasPassword says whether an account can log in with a password.
func hasPassword(user string) bool {
	out, _ := command("", "passwd", "-S", user)
	f := strings.Fields(out)
	return len(f) > 1 && strings.HasPrefix(f[1], "P")
}

// RuleError is a rule in sudo's settings that gives the account every right by itself.
type RuleError struct{ Rule string }

func (e *RuleError) Error() string { return e.Rule }

// MakeStandard takes user out of every group that gives root's rights. Another
// administrator has to be there, before and after, and if anything goes wrong user gets
// all the groups back.
func MakeStandard(user, admin string) (left Left, err error) {
	other := func() bool { return user != admin && person(admin) && IsAdmin(admin) && hasPassword(admin) }
	if !person(user) || !other() {
		return left, errors.New(admin + " is not another administrator with a password")
	}
	var gone []string
	defer func() {
		if err != nil {
			for _, g := range gone {
				_, _ = command("", "gpasswd", "-a", user, g)
			}
		}
	}()
	for _, g := range append(among(groups(user), adminGroups), RootGroups(user)...) {
		if _, err := command("", "gpasswd", "-d", user, g); err != nil {
			return left, err
		}
		gone = append(gone, g)
	}
	if IsAdmin(user) || len(RootGroups(user)) > 0 {
		return left, errors.New(user + " is still in " + strings.Join(append(among(groups(user), adminGroups), RootGroups(user)...), ", "))
	}
	if !other() {
		return left, errors.New(admin + " is no longer an administrator")
	}
	out, err := command("", "sudo", "-n", "-l", "-U", user)
	if err != nil && !strings.Contains(out+err.Error(), "not allowed to run sudo") {
		return left, err
	}
	left.Rules = sudoRules(out)
	for _, r := range left.Rules {
		if givesAll(r) {
			return left, &RuleError{r}
		}
	}
	left.Root = hasPassword("root")
	return left, nil
}

// sudoRules are the rules in what `sudo -l` writes, which are the lines that start with
// whom they run as.
func sudoRules(list string) []string {
	var rules []string
	for _, line := range strings.Split(list, "\n") {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "(") {
			rules = append(rules, line)
		}
	}
	return rules
}

// givesAll says whether a rule lets the account run anything as root.
func givesAll(rule string) bool {
	who, what, _ := strings.Cut(strings.TrimPrefix(rule, "("), ")")
	who, _, _ = strings.Cut(who, ":")
	who = " " + strings.ReplaceAll(who, ",", " ") + " "
	if !strings.Contains(who, " ALL ") && !strings.Contains(who, " root ") {
		return false
	}
	for _, c := range strings.Split(what, ",") {
		if f := strings.Fields(c); len(f) > 0 && f[len(f)-1] == "ALL" {
			return true
		}
	}
	return false
}
