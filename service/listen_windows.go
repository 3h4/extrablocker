package service

import (
	"os/exec"
	"syscall"
)

// openSocket lets every local user connect: the service's folder only lets users
// read, and connecting to a Unix socket on Windows needs write access to the socket
// file itself. S-1-5-32-545 is the Users group, whatever the system's language.
func openSocket(path string) error {
	cmd := exec.Command("icacls.exe", path, "/grant", "*S-1-5-32-545:(R,W)")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run()
}
