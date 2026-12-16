//go:build !windows

package service

import "os"

// openSocket lets every local user connect. The protocol decides what they may do.
func openSocket(path string) error { return os.Chmod(path, 0o666) }
