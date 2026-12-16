//go:build !windows

package main

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
)

func stty(args ...string) (string, error) {
	cmd := exec.Command("stty", args...)
	cmd.Stdin = os.Stdin
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// makeRaw switches the terminal to raw mode and returns how to switch it back.
func makeRaw() (func(), bool) {
	saved, err := stty("-g")
	if err != nil {
		return func() {}, false
	}
	if _, err := stty("raw", "-echo"); err != nil {
		return func() {}, false
	}
	return func() { _, _ = stty(saved) }, true
}

func termSize() (int, int) {
	out, err := stty("size")
	if err == nil {
		parts := strings.Fields(out)
		if len(parts) == 2 {
			rows, e1 := strconv.Atoi(parts[0])
			cols, e2 := strconv.Atoi(parts[1])
			if e1 == nil && e2 == nil && rows > 0 {
				return cols, rows
			}
		}
	}
	return 80, 24
}
