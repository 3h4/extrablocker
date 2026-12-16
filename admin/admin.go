// Package admin answers one question the same way on every system: is this program
// running with administrator rights?
package admin

// Is reports whether the program runs as an administrator (root on macOS and Linux,
// an elevated administrator on Windows).
func Is() bool { return is() }
