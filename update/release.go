// Package update finds a newer version of Extra Blocker on GitHub and puts it in place.
//
// Finding one (release.go) is done by the app, as the everyday user, and again by the
// service. Installing is done by the service, which is root already, so no password is
// asked for. That is safe to offer to every local user only because nothing about it
// can be chosen: the service takes the address from this file, installs only a version
// newer than its own, and only a package that matches SHA256SUMS from the same release.
//
// The service cannot replace itself while it runs, so a copy of it does the work as a
// job of its own (finish.go), and puts the old version back if the new one does not
// answer.
package update

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"extrablocker/version"
)

// Releases is where the versions are published.
const Releases = "https://github.com/3h4/extrablocker/releases"

const maxPackage = 500 << 20

// Release is a published version, and its package for one system.
type Release struct {
	Version string
	File    string // the package's name
	Sum     string // its SHA-256, from SHA256SUMS
	URL     string
}

// Newer says whether the release is newer than what is running.
func (r Release) Newer() bool { return Newer(r.Version, version.Version) }

// Newer compares versions such as 0.2.0 and 0.10.0 number by number. Anything that is
// not such a version is never newer.
func Newer(a, b string) bool {
	x, okA := numbers(a)
	y, okB := numbers(b)
	if !okA || !okB {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}
	return false
}

func numbers(v string) (out [3]int, ok bool) {
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

var (
	reSum     = regexp.MustCompile(`^([0-9a-f]{64})  (ExtraBlocker-([0-9]+\.[0-9]+\.[0-9]+)-(.+))$`)
	errNoSums = errors.New("SHA256SUMS has no package for this computer")
)

// packageEnd is the end of the name of the package for a system, after the version.
func packageEnd(goos, arch string) string {
	switch goos {
	case "darwin":
		return "macos.pkg" // for both kinds of Mac
	case "windows":
		return "windows-amd64.zip"
	}
	return goos + "-" + arch + ".tar.gz"
}

func get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "ExtraBlocker")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("%s answered %d", url, resp.StatusCode)
	}
	return resp, nil
}

// Latest reads SHA256SUMS of the latest release, which names its packages and with them
// its version. GitHub's API would say the same but allows few questions an hour.
func Latest(ctx context.Context, releases, goos, arch string) (Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	resp, err := get(ctx, releases+"/latest/download/SHA256SUMS")
	if err != nil {
		return Release{}, err
	}
	defer resp.Body.Close()
	end := packageEnd(goos, arch)
	lines := bufio.NewScanner(io.LimitReader(resp.Body, 1<<20))
	for lines.Scan() {
		m := reSum.FindStringSubmatch(strings.TrimRight(lines.Text(), "\r"))
		if m != nil && m[4] == end {
			// From the release by its own name, so that one published in between does not mix.
			return Release{Version: m[3], File: m[2], Sum: m[1], URL: releases + "/download/v" + m[3] + "/" + m[2]}, nil
		}
	}
	if err := lines.Err(); err != nil {
		return Release{}, err
	}
	return Release{}, errNoSums
}

// Download fetches the package into dir and checks it. A file that does not match is
// removed. progress is told how many percent have come, when the size is known.
func Download(ctx context.Context, r Release, dir string, progress func(percent int)) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	resp, err := get(ctx, r.URL)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	path := filepath.Join(dir, r.File)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	sum := sha256.New()
	counter := &counter{total: resp.ContentLength, tell: progress}
	n, err := io.Copy(io.MultiWriter(f, sum, counter), io.LimitReader(resp.Body, maxPackage+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	switch {
	case err != nil:
	case n > maxPackage:
		err = errors.New("the package is too big")
	case hex.EncodeToString(sum.Sum(nil)) != r.Sum:
		err = fmt.Errorf("%s does not match SHA256SUMS", r.File)
	}
	if err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return path, nil
}

type counter struct {
	done, total int64
	last        int
	tell        func(int)
}

func (c *counter) Write(p []byte) (int, error) {
	c.done += int64(len(p))
	if c.total > 0 && c.tell != nil {
		if now := int(c.done * 100 / c.total); now != c.last {
			c.last = now
			c.tell(now)
		}
	}
	return len(p), nil
}
