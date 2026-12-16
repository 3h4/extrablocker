//go:build !windows

package protect

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"time"
)

// sudoPerson is the account that ran sudo. Root passes the firewall's rules, so only
// another account shows what they stop.
func sudoPerson() (uid, gid uint32, ok bool) {
	u, err := strconv.ParseUint(os.Getenv("SUDO_UID"), 10, 32)
	if err != nil || u == 0 || u == 4294967294 {
		return 0, 0, false
	}
	g, err := strconv.ParseUint(os.Getenv("SUDO_GID"), 10, 32)
	if err != nil {
		return 0, 0, false
	}
	return uint32(u), uint32(g), true
}

// runAs runs a program as another account and returns what it wrote.
func runAs(uid, gid uint32, timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = "/"
	cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LANG=C", "LC_ALL=C"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uid, Gid: gid}}
	out, err := cmd.CombinedOutput()
	return string(out), err
}
