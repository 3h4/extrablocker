//go:build !darwin

package apps

// programFile is only needed where apps are closed, on a Mac.
func programFile(int) string { return "" }
