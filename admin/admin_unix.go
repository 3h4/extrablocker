//go:build !windows

package admin

import "os"

func is() bool { return os.Geteuid() == 0 }
