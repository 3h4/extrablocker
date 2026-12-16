package main

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"extrablocker/store"
)

// says runs a command as the person would and gives what it writes.
func says(t *testing.T, args ...string) (string, int) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	out, errs := os.Stdout, os.Stderr
	defer func() { os.Stdout, os.Stderr = out, errs }()
	os.Stdout, os.Stderr = w, w
	code := run(parseArgs(append(args, "--lang", "en")))
	w.Close()
	text, _ := io.ReadAll(r)
	return string(text), code
}

// A service that is starting or stopped is not one that is not installed. The development
// mode's lists must not take its place: a block added there would block nothing.
func TestInstalledServiceThatDoesNotAnswer(t *testing.T) {
	socket, installed := store.SocketPath, serviceInstalled
	defer func() { store.SocketPath, serviceInstalled = socket, installed; setLanguage("en") }()
	// A short folder: unix socket paths are limited to about 100 bytes.
	dir, err := os.MkdirTemp("/tmp", "eb-silent-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	for _, v := range []string{"EXTRABLOCKER_SOCKET", "EXTRABLOCKER_POLICY"} {
		t.Setenv(v, "")
	}
	for _, v := range []string{"HOME", "USERPROFILE"} {
		t.Setenv(v, dir)
	}
	store.SocketPath = filepath.Join(dir, "s")
	there := true
	serviceInstalled = func() bool { return there }
	silent := func(when string, args ...string) {
		t.Helper()
		out, code := says(t, args...)
		if code != 1 || !strings.Contains(out, "The service does not answer. It may still be starting.") || !strings.Contains(out, "extrablocker start") {
			t.Errorf("%s, %v (%d): %s", when, args, code, out)
		}
	}

	silent("no socket", "status")
	if out, code := says(t, "demo"); code != 0 {
		t.Fatalf("demo (%d): %s", code, out)
	}
	lists, err := os.ReadFile(store.DemoPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"status"}, {"add", "example.org"}, {"lock"}} {
		silent("with development lists", args...)
	}
	if now, _ := os.ReadFile(store.DemoPath()); string(now) != string(lists) {
		t.Error("the development lists were changed")
	}

	// A service that is killed leaves its socket behind.
	ln, err := net.Listen("unix", store.SocketPath)
	if err != nil {
		t.Fatal(err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	ln.Close()
	silent("nobody listens", "status")
	if err := os.Remove(store.SocketPath); err != nil {
		t.Fatal(err)
	}

	// Without the service it is the development mode, and without that nothing.
	there = false
	if out, code := says(t, "status"); code != 0 || !strings.Contains(out, "Development mode") {
		t.Errorf("development mode (%d): %s", code, out)
	}
	if err := os.Remove(store.DemoPath()); err != nil {
		t.Fatal(err)
	}
	if out, code := says(t, "status"); code != 1 || !strings.Contains(out, "The service is not installed.") {
		t.Errorf("nothing (%d): %s", code, out)
	}
}
