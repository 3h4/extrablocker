package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"extrablocker/core"
	"extrablocker/store"
)

// A signed app from this Mac, packed the ways Homebrew's files come (zip, disk image,
// installer package), served by a local server: the whole download, check, open and
// read chain without the internet. macOS only.
func TestHomebrewAppIsReadWithoutInstalling(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS only")
	}
	var src string
	for _, p := range []string{"/Applications/Rectangle.app", "/Applications/TextMate.app", "/Applications/Signal.app"} {
		if _, err := os.Stat(p); err == nil {
			src = p
			break
		}
	}
	if src == "" {
		t.Skip("no signed third-party app to pack")
	}
	want, _ := exec.Command("/usr/bin/codesign", "-dv", "--verbose=2", src).CombinedOutput()
	if !strings.Contains(string(want), "TeamIdentifier=") {
		t.Skip("the app is not signed")
	}
	dir := t.TempDir()
	app := filepath.Join(dir, "stage", filepath.Base(src))
	_ = os.MkdirAll(filepath.Dir(app), 0o755)
	if out, err := exec.Command("/usr/bin/ditto", src, app).CombinedOutput(); err != nil {
		t.Fatalf("copy: %s", out)
	}
	files := map[string][]string{
		"app.zip": {"/usr/bin/ditto", "-c", "-k", "--keepParent", app, filepath.Join(dir, "app.zip")},
		"app.dmg": {"/usr/bin/hdiutil", "create", "-quiet", "-srcfolder", filepath.Dir(app), "-format", "UDZO", filepath.Join(dir, "app.dmg")},
		"app.pkg": {"/usr/bin/pkgbuild", "--quiet", "--component", app, "--install-location", "/Applications", filepath.Join(dir, "app.pkg")},
	}
	for name, cmd := range files {
		if out, err := exec.Command(cmd[0], cmd[1:]...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", name, err, out)
		}
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	for name := range files {
		data, _ := os.ReadFile(filepath.Join(dir, name))
		sum := sha256.Sum256(data)
		c := Cask{Token: "test-" + name, Name: "Test", URL: srv.URL + "/" + name, SHA: hex.EncodeToString(sum[:]), Apps: []string{filepath.Base(src)}}
		sig, err := inspectCask(context.Background(), c, func(string) {})
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if sig.teamID == "" || sig.bundleID == "" || !strings.Contains(string(want), "TeamIdentifier="+sig.teamID) {
			t.Errorf("%s: read %+v", name, sig)
		}
		if len(sig.icon) == 0 {
			t.Errorf("%s: no icon", name)
		}
		t.Logf("%s: team %s, %s", name, sig.teamID, sig.bundleID)
		if name == "app.zip" {
			c.SHA = strings.Repeat("0", 64)
			if _, err := inspectCask(context.Background(), c, func(string) {}); err == nil || !strings.Contains(err.Error(), "kontrollsumma") {
				t.Errorf("a file that does not match the checksum must be refused: %v", err)
			}
		}
	}
}

// A download that never ends is cancelled: AddCask returns at once with nothing to
// tell, the list is unchanged and no file is left.
func TestCancellingAHomebrewDownload(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS only")
	}
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000000")
		_, _ = w.Write(make([]byte, 480000))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	caskMu.Lock()
	old := caskList
	caskList = []Cask{{Token: "slow", Name: "Slow", URL: srv.URL, SHA: "no_check"}}
	caskMu.Unlock()
	defer func() { caskMu.Lock(); caskList = old; caskMu.Unlock() }()

	f := &store.File{Path: filepath.Join(t.TempDir(), "policy.json")}
	if err := f.Save(core.EnsureDNSList(core.Policy{Version: 1, Lists: []core.List{core.NewList("list-1", "Kväll", "#000000")}})); err != nil {
		t.Fatal(err)
	}
	a := &App{st: f, sim: "now"}
	a.CancelCask("slow") // nothing to cancel yet
	done := make(chan Result, 1)
	go func() { done <- a.AddCask("list-1", "slow") }()
	for start := time.Now(); !strings.Contains(a.CaskProgress("slow"), "%"); time.Sleep(5 * time.Millisecond) {
		if time.Since(start) > 5*time.Second {
			t.Fatalf("no progress: %q", a.CaskProgress("slow"))
		}
	}
	a.CancelCask("slow")
	select {
	case r := <-done:
		if r.OK || r.Message != "" {
			t.Errorf("a cancelled app: %+v", r)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancelling did not stop the download")
	}
	if p, _ := f.Load(); len(p.Lists[0].Apps) != 0 {
		t.Errorf("added anyway: %+v", p.Lists[0].Apps)
	}
	if left, _ := filepath.Glob(filepath.Join(tmp, "extrablocker-cask-*")); len(left) != 0 {
		t.Errorf("files left: %v", left)
	}
	if a.CaskProgress("slow") != "" {
		t.Error("the row still shows progress")
	}
}

// Homebrew's real list, when asked for (EB_LIVE=1): it must load and be sorted.
func TestHomebrewListLive(t *testing.T) {
	if os.Getenv("EB_LIVE") == "" {
		t.Skip("set EB_LIVE=1 to fetch from Homebrew")
	}
	list, err := fetchCasks()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) < 3000 || list[0].Rank != 1 && list[0].Rank == 0 {
		t.Fatalf("%d casks, first %+v", len(list), list[0])
	}
	t.Logf("%d casks, first %s (%d)", len(list), list[0].Name, list[0].Rank)
}
