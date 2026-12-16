// Package files writes the files that must never be left half written, such as the policy
// and the record of the computer's own DNS.
package files

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Write replaces a file with data, all of it or nothing, and makes its folder if there is
// none. The data is on the disk before the old file goes, so that a power cut cannot leave
// an empty one.
func Write(path string, data []byte, mode fs.FileMode) error {
	return WriteWith(os.Rename, path, data, mode)
}

// WriteWith is Write with another way to put the new file in the place of the old one.
func WriteWith(replace func(from, to string) error, path string, data []byte, mode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.tmp-%d", path, os.Getpid())
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	err = os.Chmod(tmp, mode) // the umask of whoever started the program may have cut it
	if err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = replace(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}
