package main

import "syscall"

// The Windows console shows UTF-8 (å, ä, ö) only when told to.
func init() {
	k := syscall.NewLazyDLL("kernel32.dll")
	_, _, _ = k.NewProc("SetConsoleOutputCP").Call(65001)
	_, _, _ = k.NewProc("SetConsoleCP").Call(65001)
}
