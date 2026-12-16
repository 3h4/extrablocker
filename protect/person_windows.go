package protect

import (
	"errors"
	"time"
)

// A firewall trial runs only on a Mac.

func sudoPerson() (uid, gid uint32, ok bool) { return 0, 0, false }

func runAs(uid, gid uint32, timeout time.Duration, name string, args ...string) (string, error) {
	return "", errors.New("not on Windows")
}
