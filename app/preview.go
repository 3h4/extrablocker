package main

// Preview mode: EXTRABLOCKER_PREVIEW=127.0.0.1:34115 serves the same interface to an
// ordinary browser instead of opening the window, with the same Go methods behind it.
// For checking the interface (and for screenshots) without the desktop window.
//
// Only the loopback address is accepted, the Host header must match (no DNS
// rebinding), and every call carries a token that only the served page knows, so
// another web page cannot call the methods.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"reflect"
	"runtime"
	"strings"
)

func runPreview(addr string, app *App, content fs.FS) error {
	h, err := previewHandler(addr, app, content)
	if err != nil {
		return err
	}
	app.st = openStore()
	app.preview = true
	log.Printf("preview: http://%s", addr)
	return http.ListenAndServe(addr, h)
}

// previewHandler serves the interface and its calls, for the loopback address addr.
func previewHandler(addr string, app *App, content fs.FS) (http.Handler, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return nil, fmt.Errorf("preview listens on loopback only, not %s", addr)
	}
	var b [16]byte
	_, _ = rand.Read(b[:])
	token := hex.EncodeToString(b[:])

	bridge := `<script>
window.go = { main: { App: new Proxy({}, { get: (_, name) => async (...args) => {
  const r = await fetch('/call/' + name, { method: 'POST', headers: { 'X-ExtraBlocker': '` + token + `' }, body: JSON.stringify(args) });
  if (!r.ok) throw new Error(await r.text());
  return r.json();
} }) } };
window.runtime = { Environment: async () => ({ platform: '` + runtime.GOOS + `' }), EventsOn: (name, fn) => { window.__events = window.__events || {}; window.__events[name] = fn; } };
</script>`
	files := http.FileServer(http.FS(content))
	allowed := map[string]bool{addr: true, "localhost:" + port: true}

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if !allowed[r.Host] {
			http.Error(w, "wrong host", http.StatusForbidden)
			return
		}
		if r.URL.Path != "/" && r.URL.Path != "/index.html" {
			w.Header().Set("Cache-Control", "no-store") // edits show on the next reload
			files.ServeHTTP(w, r)
			return
		}
		page, err := fs.ReadFile(content, "index.html")
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		// The bridge stands in for Wails, so it goes before the interface's first script.
		html := strings.Replace(string(page), `<script src=`, bridge+`<script src=`, 1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(html))
	})
	mux.HandleFunc("/call/", func(w http.ResponseWriter, r *http.Request) {
		if !allowed[r.Host] || r.Method != http.MethodPost || r.Header.Get("X-ExtraBlocker") != token {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/call/")
		m := reflect.ValueOf(app).MethodByName(name)
		if !m.IsValid() {
			http.Error(w, "no such method", http.StatusNotFound)
			return
		}
		var raw []json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
			http.Error(w, "bad arguments", http.StatusBadRequest)
			return
		}
		t := m.Type()
		if len(raw) != t.NumIn() {
			http.Error(w, "wrong number of arguments", http.StatusBadRequest)
			return
		}
		in := make([]reflect.Value, len(raw))
		for i := range raw {
			v := reflect.New(t.In(i))
			if err := json.Unmarshal(raw[i], v.Interface()); err != nil {
				http.Error(w, "bad argument", http.StatusBadRequest)
				return
			}
			in[i] = v.Elem()
		}
		out := m.Call(in)
		// A method that returns (value, error) rejects the promise with the error, as in Wails.
		if n := len(out); n > 0 && t.Out(n-1).Implements(reflect.TypeOf((*error)(nil)).Elem()) {
			if !out[n-1].IsNil() {
				http.Error(w, out[n-1].Interface().(error).Error(), http.StatusInternalServerError)
				return
			}
			out = out[:n-1]
		}
		w.Header().Set("Content-Type", "application/json")
		if len(out) == 0 {
			_, _ = w.Write([]byte("null"))
			return
		}
		_ = json.NewEncoder(w).Encode(out[0].Interface())
	})
	return mux, nil
}
