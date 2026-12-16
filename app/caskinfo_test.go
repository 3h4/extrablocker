package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"testing"
	"time"
)

// The size is asked for without fetching the file, kept, and asked for again only when
// the file may have changed. The icon's bundle id survives a new size.
func TestCaskSizeIsAskedForOnceAndKept(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS only")
	}
	t.Setenv("HOME", t.TempDir())
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if r.Method != http.MethodHead {
			t.Errorf("the file was fetched: %s", r.Method)
		}
		if r.URL.Path == "/page" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
		}
		if r.URL.Path == "/gone" {
			w.WriteHeader(404)
			return
		}
		w.Header().Set("Content-Length", "576959429")
	}))
	defer srv.Close()
	use := func(casks ...Cask) {
		caskMu.Lock()
		caskList = casks
		caskMu.Unlock()
	}
	forget := func() { infoMu.Lock(); infoList = nil; infoMu.Unlock() }
	caskMu.Lock()
	old := caskList
	caskMu.Unlock()
	forget()
	defer func() { use(old...); forget() }()

	c := Cask{Token: "app", URL: srv.URL + "/1", SHA: "aa"}
	page, gone := Cask{Token: "page", URL: srv.URL + "/page"}, Cask{Token: "gone", URL: srv.URL + "/gone"}
	use(c, page, gone)
	a := &App{}
	if len(a.KnownCasks()) != 0 {
		t.Error("nothing is known yet")
	}
	keepInfo(c, 0, "com.example.app")
	infoMu.Lock()
	i := infoList["app"]
	i.Asked = time.Now().Add(-8 * 24 * time.Hour)
	infoList["app"] = i
	infoMu.Unlock()
	if k := a.KnownCasks()["app"]; k.Size != nil || k.BundleID != "com.example.app" {
		t.Errorf("an unknown size is asked for again after a week: %+v", k)
	}
	if n := a.CaskSize("app"); n != 576959429 || asked != 1 {
		t.Fatalf("size %d after %d questions", n, asked)
	}
	forget() // as when the app is opened again
	if n := a.CaskSize("app"); n != 576959429 || asked != 1 {
		t.Errorf("not kept: %d after %d questions", n, asked)
	}
	if k := a.KnownCasks()["app"]; k.Size == nil || *k.Size != 576959429 || k.BundleID != "com.example.app" {
		t.Errorf("known: %+v", k)
	}
	if a.CaskSize("page") != 0 || a.CaskSize("gone") != 0 || a.CaskSize("nosuch") != 0 {
		t.Error("a web page or a missing file has no size")
	}
	c.URL = srv.URL + "/2"
	use(c)
	if a.KnownCasks()["app"].Size != nil {
		t.Error("a new version has a new size")
	}
	asked = 0
	if a.CaskSize("app"); asked != 1 {
		t.Error("a new version must be asked for")
	}
	if _, err := os.Stat(infoPath()); err != nil {
		t.Error(err)
	}
}
