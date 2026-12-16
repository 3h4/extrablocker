//go:build !windows

package apps

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// listProcs asks ps for every program with its owner, and the kernel for the file each
// person's program runs from. As root it sees the programs of every person.
func listProcs() ([]Proc, error) {
	out, err := exec.Command("/bin/ps", "-axo", "pid=,uid=,comm=").Output()
	if err != nil {
		return nil, err
	}
	procs := parsePS(string(out))
	for i, p := range procs {
		if p.UID < firstPersonUID {
			continue
		}
		if file := programFile(p.PID); file != "" {
			procs[i].Path = file
		}
	}
	return procs, nil
}

// parsePS reads "pid uid path" lines. The path may hold spaces.
func parsePS(out string) []Proc {
	var procs []Proc
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		pidText, rest, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		uidText, path, ok := strings.Cut(strings.TrimSpace(rest), " ")
		if !ok {
			continue
		}
		pid, err1 := strconv.Atoi(pidText)
		uid, err2 := strconv.Atoi(uidText)
		path = strings.TrimSpace(path)
		if err1 != nil || err2 != nil || path == "" {
			continue
		}
		procs = append(procs, Proc{PID: pid, UID: uid, Path: path})
	}
	return procs
}

func signal(pid int, kill bool) error {
	sig := syscall.SIGTERM
	if kill {
		sig = syscall.SIGKILL
	}
	return syscall.Kill(pid, sig)
}

// notify shows a notification to the person with this uid, in their own session,
// through osascript run as them. Best effort: a notification that does not show
// changes nothing else.
func notify(uid int, message string) {
	u := strconv.Itoa(uid)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/launchctl", "asuser", u, "/usr/bin/sudo", "-n", "-u", "#"+u,
		"/usr/bin/osascript", "-e", "on run argv", "-e", `display notification (item 1 of argv) with title "Extra Blocker"`,
		"-e", "end run", message)
	cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LANG=C", "LC_ALL=C"}
	cmd.WaitDelay = time.Second
	_ = cmd.Run()
}
