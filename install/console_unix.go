//go:build !windows

package install

import (
	"os"
	"syscall"
)

// consoleUID is the account at the screen (macOS), or -1.
func consoleUID() int {
	info, err := os.Stat("/dev/console")
	if err != nil {
		return -1
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return int(st.Uid)
	}
	return -1
}
