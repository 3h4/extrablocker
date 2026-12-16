package apps

import (
	"bytes"
	"syscall"
	"unsafe"
)

// The numbers of the system call behind proc_pidpath, from Apple's sys/proc_info.h.
const (
	procInfoCallPidInfo = 2
	procPidPathInfo     = 11
	procPidPathMax      = 4096
)

// programFile asks the kernel which file a program runs from, "" when it cannot say.
// ps shows the path as it was typed, so a program started as ./Name has no folder
// there and could not be recognised.
func programFile(pid int) string {
	var buf [procPidPathMax]byte
	_, _, errno := syscall.Syscall6(syscall.SYS_PROC_INFO, procInfoCallPidInfo, uintptr(pid), procPidPathInfo, 0,
		uintptr(unsafe.Pointer(&buf[0])), procPidPathMax)
	if errno != 0 {
		return ""
	}
	if end := bytes.IndexByte(buf[:], 0); end > 0 {
		return string(buf[:end])
	}
	return ""
}
