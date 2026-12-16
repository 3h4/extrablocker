package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"extrablocker/core"
	"extrablocker/store"
	"extrablocker/version"
)

func practiceApp(t *testing.T) *App {
	t.Helper()
	f := &store.File{Path: filepath.Join(t.TempDir(), "policy.json")}
	if err := f.Save(core.EnsureDNSList(core.Policy{Version: 1, Lists: []core.List{core.NewList("list-1", "Kväll", "#000000")}})); err != nil {
		t.Fatal(err)
	}
	return &App{st: f, sim: "now"}
}

func TestANewerVersionIsFound(t *testing.T) {
	published := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if published == "" {
			http.NotFound(w, r)
			return
		}
		for _, end := range []string{"macos.pkg", "windows-amd64.zip", "linux-amd64.tar.gz", "linux-arm64.tar.gz"} {
			_, _ = io.WriteString(w, "9b71b6c1294368e886f0b3787187f8cf62653291321bfa7774a23cdea71fa940  ExtraBlocker-"+published+"-"+end+"\n")
		}
	}))
	defer srv.Close()
	t.Setenv("EXTRABLOCKER_UPDATES", srv.URL)
	a := practiceApp(t)
	if info := a.CheckUpdate(); info.OK || info.Latest != "" {
		t.Errorf("no answer: %+v", info)
	}
	published = "99.0.0"
	if info := a.CheckUpdate(); !info.OK || info.Latest != "99.0.0" || info.Current != version.Version || a.found.get() != "99.0.0" {
		t.Errorf("%+v", info)
	}
	published = version.Version
	if info := a.CheckUpdate(); !info.OK || info.Latest != "" || a.found.get() != "" {
		t.Errorf("the version it has is not news: %+v", info)
	}
	if p := a.StartUpdate(); p.OK || p.Message == "" {
		t.Errorf("nothing is installed in development mode: %+v", p)
	}
}

func TestUninstallNeedsThePadlock(t *testing.T) {
	old := uninstallCommand
	defer func() { uninstallCommand = old }()
	ran := 0
	uninstallCommand = func() (string, error) { ran++; return "", nil }

	a := practiceApp(t)
	if r := a.Uninstall(); r.OK || r.Message != T("uninstall.locked") {
		t.Errorf("locked: %+v", r)
	}
	_ = a.st.Unlock()
	if r := a.Uninstall(); r.OK || r.Message != T("uninstall.dev") {
		t.Errorf("development mode: %+v", r)
	}
	if ran != 0 {
		t.Fatal("something was uninstalled")
	}
}
