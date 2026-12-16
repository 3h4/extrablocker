package main

import "syscall"

// The Windows console shows UTF-8 (å, ä, ö) only when told to.
func init() {
	k := syscall.NewLazyDLL("kernel32.dll")
	_, _, _ = k.NewProc("SetConsoleOutputCP").Call(65001)
	_, _, _ = k.NewProc("SetConsoleCP").Call(65001)
}

// leaveConsole makes this a program without a console. Windows tells those that have one
// when somebody logs off and when the computer shuts down, and waits for them to end.
func leaveConsole() {
	_, _, _ = syscall.NewLazyDLL("kernel32.dll").NewProc("FreeConsole").Call()
}
