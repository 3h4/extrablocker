package main

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"extrablocker/core"
	"extrablocker/store"
)

// The preview serves the interface with the bridge before its first script, answers
// only to its own address, and runs a method only for the page that knows the token.
func TestPreviewServesOnlyItsOwnPage(t *testing.T) {
	content, err := fs.Sub(assets, "frontend") // the interface built into the app
	if err != nil {
		t.Fatal(err)
	}
	if _, err := previewHandler("0.0.0.0:34115", NewApp(), content); err == nil {
		t.Error("the preview must refuse an address other than loopback")
	}
	f := &store.File{Path: filepath.Join(t.TempDir(), "policy.json")}
	if err := f.Save(core.EnsureDNSList(core.Policy{Version: 1, Lists: []core.List{core.NewList("list-1", "Kväll", "#000000")}})); err != nil {
		t.Fatal(err)
	}
	h, err := previewHandler("127.0.0.1:34115", &App{st: f, sim: "now"}, content)
	if err != nil {
		t.Fatal(err)
	}
	do := func(method, host, path, token, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = host
		if token != "" {
			r.Header.Set("X-ExtraBlocker", token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	page := do("GET", "127.0.0.1:34115", "/", "", "")
	html := page.Body.String()
	m := regexp.MustCompile(`'X-ExtraBlocker': '([0-9a-f]{32})'`).FindStringSubmatch(html)
	if page.Code != 200 || m == nil {
		t.Fatalf("the page: %d, no token", page.Code)
	}
	token := m[1]
	if bridge, first := strings.Index(html, "window.go = "), strings.Index(html, "<script src="); bridge < 0 || bridge > first {
		t.Error("the bridge must come before the interface's first script")
	}
	if w := do("GET", "localhost:34115", "/base.js", "", ""); w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("a script: %d %q", w.Code, w.Header().Get("Cache-Control"))
	}
	if w := do("GET", "evil.example:34115", "/", "", ""); w.Code != http.StatusForbidden {
		t.Errorf("another host must be refused (DNS rebinding): %d", w.Code)
	}
	if w := do("POST", "127.0.0.1:34115", "/call/State", "", "[]"); w.Code != http.StatusForbidden {
		t.Errorf("a call without the token must be refused: %d", w.Code)
	}
	if w := do("POST", "127.0.0.1:34115", "/call/NoSuchMethod", token, "[]"); w.Code != http.StatusNotFound {
		t.Errorf("an unknown method: %d", w.Code)
	}
	if w := do("POST", "127.0.0.1:34115", "/call/AddRule", token, `["list-1"]`); w.Code != http.StatusBadRequest {
		t.Errorf("too few arguments: %d", w.Code)
	}
	w := do("POST", "127.0.0.1:34115", "/call/AddRule", token, `["list-1", "twitch.tv", false]`)
	var r Result
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil || !r.OK {
		t.Errorf("adding a domain through the preview: %d %s", w.Code, w.Body)
	}
	if p, _ := f.Load(); len(p.Find("list-1").Blocks) != 1 {
		t.Error("the call must reach the policy")
	}
}
