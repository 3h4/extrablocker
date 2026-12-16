package main

/*
#cgo LDFLAGS: -framework CoreFoundation -framework OpenDirectory
#include <stdlib.h>
#include <CoreFoundation/CoreFoundation.h>
#include <OpenDirectory/OpenDirectory.h>

// Whether password is the password of the local account user.
static int passwordWorks(const char *user, const char *password) {
	int ok = 0;
	CFStringRef u = CFStringCreateWithCString(NULL, user, kCFStringEncodingUTF8);
	CFStringRef p = CFStringCreateWithCString(NULL, password, kCFStringEncodingUTF8);
	ODNodeRef node = ODNodeCreateWithNodeType(NULL, kODSessionDefault, kODNodeTypeLocalNodes, NULL);
	if (u && p && node) {
		ODRecordRef record = ODNodeCopyRecord(node, kODRecordTypeUsers, u, NULL, NULL);
		if (record) {
			ok = ODRecordVerifyPassword(record, p, NULL);
			CFRelease(record);
		}
	}
	if (node) CFRelease(node);
	if (p) CFRelease(p);
	if (u) CFRelease(u);
	return ok;
}
*/
import "C"

import (
	"errors"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

const hasAccounts = true

func openAccounts() error {
	return openOnMac("x-apple.systempreferences:com.apple.Users-Groups-Settings.extension")
}

type macAccounts struct{}

func realAccounts() accountSystem { return macAccounts{} }

func (macAccounts) current() AdminAccount {
	u, err := user.Current()
	if err != nil || u.Uid == "0" {
		return AdminAccount{}
	}
	return AdminAccount{u.Username, nameOr(u)}
}

func nameOr(u *user.User) string {
	if u.Name != "" {
		return u.Name
	}
	return u.Username
}

func (macAccounts) exists(name string) bool {
	_, err := user.Lookup(name)
	return err == nil
}

// isAdmin asks macOS each time, since the groups of a program that is running stay as
// they were when the person logged in.
func (macAccounts) isAdmin(name string) bool {
	out, _ := exec.Command("/usr/sbin/dseditgroup", "-o", "checkmember", "-m", name, "admin").Output()
	return strings.HasPrefix(string(out), "yes ")
}

func (macAccounts) admins() []AdminAccount {
	out, _ := exec.Command("/usr/bin/dscl", ".", "-read", "/Groups/admin", "GroupMembership").Output()
	_, members, _ := strings.Cut(string(out), ":")
	var all []AdminAccount
	for _, m := range strings.Fields(members) {
		if u, err := user.Lookup(m); err == nil && u.Uid != "0" && !strings.HasPrefix(m, "_") {
			all = append(all, AdminAccount{u.Username, nameOr(u)})
		}
	}
	return all
}

// people are the accounts from 501 and up. Those below are the system's own.
func (macAccounts) people() []AdminAccount {
	out, _ := exec.Command("/usr/bin/dscl", ".", "-list", "/Users", "UniqueID").Output()
	var all []AdminAccount
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) != 2 || strings.HasPrefix(f[0], "_") {
			continue
		}
		if uid, err := strconv.Atoi(f[1]); err != nil || uid < 501 {
			continue
		}
		if u, err := user.Lookup(f[0]); err == nil {
			all = append(all, AdminAccount{u.Username, nameOr(u)})
		}
	}
	return all
}

// groups is for Linux. On a Mac the admin group is the only one.
func (macAccounts) groups(string) []string { return nil }

func (macAccounts) hasToken(name string) bool {
	out, _ := exec.Command("/usr/sbin/sysadminctl", "-secureTokenStatus", name).CombinedOutput()
	return strings.Contains(string(out), "is ENABLED")
}

func (macAccounts) passwordWorks(name, password string) bool {
	u, p := C.CString(name), C.CString(password)
	defer C.free(unsafe.Pointer(u))
	defer C.free(unsafe.Pointer(p))
	return C.passwordWorks(u, p) != 0
}

// create lets macOS ask for an administrator in its own dialog ("interactive"). The new
// password is read from the pipe, because the command has no terminal to ask in.
func (macAccounts) create(name, fullName, password string) error {
	return sysadminctl(password, "-addUser", name, "-fullName", fullName, "-password", "-", "-admin")
}

func (macAccounts) setPassword(name, password string) error {
	return sysadminctl(password, "-resetPasswordFor", name, "-newPassword", "-")
}

func sysadminctl(password string, args ...string) error {
	c := exec.Command("/usr/sbin/sysadminctl", append([]string{"interactive"}, args...)...)
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	c.Stdin = strings.NewReader(password + "\n")
	return c.Run()
}

// session is when the person's login window started, which every login starts anew.
func (macAccounts) session() string {
	out, _ := exec.Command("/bin/ps", "-ax", "-o", "uid=,pid=,lstart=,comm=").Output()
	return loginSession(string(out), strconv.Itoa(os.Getuid()))
}

func loginSession(ps, uid string) string {
	for _, line := range strings.Split(ps, "\n") {
		f := strings.Fields(line)
		if len(f) == 8 && f[0] == uid && strings.HasSuffix(f[7], "/loginwindow") {
			return strings.Join(f[1:7], " ")
		}
	}
	return ""
}

// logOutScript is what Log Out in the Apple menu does after its question, which the
// person has answered with the button. The first time macOS asks whether Extra Blocker
// may do it.
const logOutScript = `tell application "loginwindow" to «event aevtrlgo»`

func (macAccounts) logOut() error {
	c := exec.Command("/usr/bin/osascript", "-")
	c.Stdin = strings.NewReader(logOutScript)
	return c.Run()
}

// makeStandard runs as root with the other administrator's name and password, so it
// cannot run unless they work. Without a password macOS asks for an administrator in its
// own dialog, which has the person's name filled in.
func (macAccounts) makeStandard(name, admin, password string) (string, error) {
	c := exec.Command("/usr/bin/osascript", "-")
	c.Stdin = strings.NewReader(standardScript(name, admin, password))
	out, err := c.CombinedOutput()
	if err != nil {
		return "", errors.New(osascriptError(string(out)))
	}
	return "", nil
}

// standardScript takes name out of the admin group. It checks the other administrator
// before and after, and puts name back if that one is gone.
func standardScript(name, admin, password string) string {
	const group = "/usr/sbin/dseditgroup -o "
	check := group + "checkmember -m " + shellQuote(admin) + " admin >/dev/null"
	shell := check + " || exit 1; " +
		group + "edit -d " + shellQuote(name) + " -t user admin || exit 1; " +
		check + " || { " + group + "edit -a " + shellQuote(name) + " -t user admin; exit 1; }"
	login := ""
	if password != "" {
		login = " user name " + appleQuote(admin) + " password " + appleQuote(password)
	}
	return "do shell script " + appleQuote(shell) + login + " with administrator privileges\n"
}
