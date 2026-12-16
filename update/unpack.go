package update

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// unpack opens the archive for Windows or Linux in dir and returns the folder with the
// programs. Only plain files are taken, and only by names that stay in dir.
func unpack(archive, dir string) (string, error) {
	var err error
	if strings.HasSuffix(archive, ".zip") {
		err = unzip(archive, dir)
	} else {
		err = untar(archive, dir)
	}
	if err != nil {
		return "", err
	}
	// The archive holds one folder, named after it.
	name := strings.TrimSuffix(strings.TrimSuffix(filepath.Base(archive), ".zip"), ".tar.gz")
	from := filepath.Join(dir, name)
	if info, err := os.Stat(from); err != nil || !info.IsDir() {
		return "", errors.New("the package has no folder " + name)
	}
	return from, nil
}

func place(dir, name string, mode os.FileMode, r io.Reader) error {
	name = path.Clean(strings.ReplaceAll(name, `\`, "/"))
	if !filepath.IsLocal(filepath.FromSlash(name)) {
		return fmt.Errorf("the package has a file outside its folder: %s", name)
	}
	to := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode.Perm()&0o755|0o600)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(r, maxPackage+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > maxPackage {
		err = errors.New("a file in the package is too big")
	}
	return err
}

func unzip(archive, dir string) error {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer z.Close()
	for _, f := range z.File {
		if !f.Mode().IsRegular() {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return err
		}
		err = place(dir, f.Name, f.Mode(), r)
		r.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func untar(archive, dir string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	t := tar.NewReader(gz)
	for {
		h, err := t.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		if err := place(dir, h.Name, h.FileInfo().Mode(), t); err != nil {
			return err
		}
	}
}
