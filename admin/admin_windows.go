package admin

import (
	"os/exec"
	"syscall"
)

// fltmc only works for an elevated administrator, and exists on every Windows since
// Vista. "net session" is the fallback, for systems where the filter manager is off.
func is() bool {
	for _, args := range [][]string{{"fltmc.exe"}, {"net.exe", "session"}} {
		cmd := exec.Command(args[0], args[1:]...)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		if cmd.Run() == nil {
			return true
		}
	}
	return false
}
