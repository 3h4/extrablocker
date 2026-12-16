//go:build !windows

package install

import "os"

// A running program can be replaced and removed: it keeps the file it was started from.
func replace(from, to string) error { return os.Rename(from, to) }
func removeAll(path string) error   { return os.RemoveAll(path) }
