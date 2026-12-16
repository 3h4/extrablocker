package install

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// Windows does not let a running program's file be overwritten or removed, but it can
// be renamed. So it is moved aside, and Windows removes it at the next restart.

func replace(from, to string) error {
	err := os.Rename(from, to)
	if err == nil {
		return nil
	}
	aside, merr := moveAside(to)
	if merr != nil {
		return err
	}
	if err := os.Rename(from, to); err != nil {
		_ = os.Rename(aside, to)
		return err
	}
	removeAtRestart(aside)
	return nil
}

func removeAll(path string) error {
	if err := os.RemoveAll(path); err == nil {
		return nil
	}
	return filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if os.Remove(p) == nil {
			return nil
		}
		aside, err := moveAside(p)
		if err == nil {
			removeAtRestart(aside)
		}
		return err
	})
}

func moveAside(path string) (string, error) {
	if strings.HasSuffix(path, ".old") {
		return path, nil // moved already, waiting for the restart
	}
	aside := fmt.Sprintf("%s.%d.old", path, time.Now().UnixNano())
	return aside, os.Rename(path, aside)
}

var moveFileEx = syscall.NewLazyDLL("kernel32.dll").NewProc("MoveFileExW")

func removeAtRestart(path string) {
	const delayUntilReboot = 4
	if p, err := syscall.UTF16PtrFromString(path); err == nil {
		_, _, _ = moveFileEx.Call(uintptr(unsafe.Pointer(p)), 0, delayUntilReboot)
	}
}
