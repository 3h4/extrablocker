package main

// What is known about Homebrew's apps beyond its list: how big the download is, and
// whose saved icon belongs to an app that has been added once.
//
// Homebrew does not say how big a file is, so the server that has it is asked, with a
// HEAD request that fetches nothing. The interface asks only for the rows on screen,
// and the answers are kept, so a server is not asked again for the same file.

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// CaskInfo is what is known about one app in Homebrew's list.
type CaskInfo struct {
	Size     int64     `json:"s"`           // of the download in bytes, 0 when the server does not say
	BundleID string    `json:"b,omitempty"` // once it has been added: its icon is saved under this
	URL      string    `json:"u"`           // the file the size is for
	SHA      string    `json:"h"`
	Asked    time.Time `json:"at"`
}

var (
	infoMu   sync.Mutex
	infoList map[string]CaskInfo // by token, nil until it is read
)

func infoPath() string { return filepath.Join(cacheDir(), "homebrew-info.json") }

// sizeOf tells whether the size is still that of c's download. An address that is
// always the same gets new files without notice, and a server may begin to tell the
// size, so those answers last a week.
func (i CaskInfo) sizeOf(c Cask) bool {
	if i.Asked.IsZero() || i.URL != c.URL || i.SHA != c.SHA {
		return false
	}
	return (i.Size > 0 && c.SHA != "no_check") || time.Since(i.Asked) < 7*24*time.Hour
}

// loadInfo reads the file the first time. infoMu must be held.
func loadInfo() {
	if infoList != nil {
		return
	}
	if data, err := os.ReadFile(infoPath()); err == nil {
		_ = json.Unmarshal(data, &infoList)
	}
	if infoList == nil {
		infoList = map[string]CaskInfo{}
	}
}

// keepInfo saves the size of c's download, and the bundle id when it is known.
func keepInfo(c Cask, size int64, bundleID string) {
	infoMu.Lock()
	defer infoMu.Unlock()
	loadInfo()
	if bundleID == "" {
		bundleID = infoList[c.Token].BundleID
	}
	infoList[c.Token] = CaskInfo{Size: size, BundleID: bundleID, URL: c.URL, SHA: c.SHA, Asked: time.Now()}
	if data, err := json.Marshal(infoList); err == nil {
		_ = os.MkdirAll(cacheDir(), 0o755)
		_ = os.WriteFile(infoPath(), data, 0o644)
	}
}

// KnownCask is what the interface gets at once, without asking any server.
type KnownCask struct {
	Size     *int64 `json:"s"` // null when it has to be asked for (CaskSize)
	BundleID string `json:"b"` // what AppIcon takes
}

// KnownCasks is what is already known about the apps in Homebrew's list, by token.
func (a *App) KnownCasks() map[string]KnownCask {
	out := map[string]KnownCask{}
	list, err := a.HomebrewApps()
	if err != nil {
		return out
	}
	infoMu.Lock()
	defer infoMu.Unlock()
	loadInfo()
	for _, c := range list {
		i, ok := infoList[c.Token]
		if !ok {
			continue
		}
		k := KnownCask{BundleID: i.BundleID}
		if i.sizeOf(c) {
			size := i.Size
			k.Size = &size
		}
		out[c.Token] = k
	}
	return out
}

// CaskSize is how big an app's download is in bytes, 0 when it cannot be told.
func (a *App) CaskSize(token string) int64 {
	c, err := a.findCask(token)
	if err != nil {
		return 0
	}
	infoMu.Lock()
	loadInfo()
	i := infoList[token]
	infoMu.Unlock()
	if i.sizeOf(c) {
		return i.Size
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resp, err := httpAsk(ctx, http.MethodHead, c.URL)
	if err != nil {
		return 0 // no network, perhaps: asked again another time
	}
	resp.Body.Close()
	size := resp.ContentLength
	if size < 0 || resp.StatusCode != 200 || strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") {
		size = 0 // not the file, or not told
	}
	keepInfo(c, size, "")
	return size
}
