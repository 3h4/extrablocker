package main

// Apps from Homebrew that are not on this computer, for "From Homebrew" in Apps.
//
// Homebrew's list says what an app is called and where it is downloaded, but not who
// signed it, and the signature is what a block rule needs. So when someone adds one,
// ExtraBlocker downloads the file, checks Homebrew's checksum when there is one, opens
// it read only (dmg, zip, tar or pkg) without running anything, reads the signature
// and the icon, and throws the file away. Nothing is installed and no administrator
// is needed.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"extrablocker/core"
)

const (
	caskMaxBytes = 3 << 30
	caskListAge  = 24 * time.Hour   // before Homebrew's list is fetched again
	caskListRest = 10 * time.Minute // between the tries, when it cannot be
)

// Tests stand in for these.
var (
	caskListURL = "https://formulae.brew.sh/api/cask.json"
	caskRankURL = "https://formulae.brew.sh/api/analytics/cask-install/30d.json"
)

// Cask is one app in the list the interface shows.
type Cask struct {
	Token string   `json:"t"`
	Name  string   `json:"n"`
	Desc  string   `json:"d"`
	Apps  []string `json:"a"` // the app bundles it installs, "Discord.app"
	Rank  int      `json:"r"` // place in Homebrew's install statistics, 0 unknown
	URL   string   `json:"u"`
	SHA   string   `json:"s"` // "no_check" when Homebrew has no checksum
}

type caskCache struct {
	Fetched time.Time `json:"fetched"`
	Casks   []Cask    `json:"casks"`
}

var (
	caskListMu sync.Mutex // held while the list is fetched, so the apps being added have their own
	caskList   caskCache  // as last read, empty until it is asked for
	caskTried  time.Time  // when Homebrew was last asked for it

	caskMu     sync.Mutex
	caskJobs   = map[string]*caskJob{} // the apps being added now, by token
	caskClient = &http.Client{Timeout: 15 * time.Minute}
)

func cacheDir() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "ExtraBlocker")
}

// HomebrewApps is the list for "From Homebrew", most installed first. Fetched from
// Homebrew at most once a day, also while the app stays open, since the addresses in it
// change with each new version of an app. Without a network the last list is used.
func (a *App) HomebrewApps() ([]Cask, error) {
	if runtime.GOOS != "darwin" {
		return nil, errors.New(T("brew.macOnly"))
	}
	caskListMu.Lock()
	defer caskListMu.Unlock()
	path := filepath.Join(cacheDir(), "homebrew-casks.json")
	if len(caskList.Casks) == 0 {
		if data, err := os.ReadFile(path); err == nil {
			_ = json.Unmarshal(data, &caskList)
		}
	}
	have := len(caskList.Casks) > 0
	if have && (time.Since(caskList.Fetched) < caskListAge || time.Since(caskTried) < caskListRest) {
		return caskList.Casks, nil
	}
	caskTried = time.Now()
	fresh, err := fetchCasks()
	if err != nil {
		if have {
			return caskList.Casks, nil
		}
		return nil, fmt.Errorf("%s: %w", T("brew.listFailed"), err)
	}
	caskList = caskCache{Fetched: time.Now().Round(0), Casks: fresh} // by the clock on the wall, which goes on while the computer sleeps
	if data, err := json.Marshal(caskList); err == nil {
		_ = os.MkdirAll(cacheDir(), 0o755)
		_ = os.WriteFile(path, data, 0o644)
	}
	return caskList.Casks, nil
}

// httpGet asks for url the way every request to Homebrew is made.
func httpGet(ctx context.Context, url string) (*http.Response, error) {
	return httpAsk(ctx, http.MethodGet, url)
}

func httpAsk(ctx context.Context, method, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "ExtraBlocker")
	return caskClient.Do(req)
}

func getJSON(url string, v any) error {
	resp, err := httpGet(context.Background(), url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return errors.New(T("brew.status", "code", resp.StatusCode))
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 200<<20)).Decode(v)
}

func fetchCasks() ([]Cask, error) {
	var raw []struct {
		Token     string           `json:"token"`
		Name      []string         `json:"name"`
		Desc      string           `json:"desc"`
		URL       string           `json:"url"`
		SHA256    string           `json:"sha256"`
		Disabled  bool             `json:"disabled"`
		Artifacts []map[string]any `json:"artifacts"`
	}
	if err := getJSON(caskListURL, &raw); err != nil {
		return nil, err
	}
	var rank struct {
		Items []struct {
			Number int    `json:"number"`
			Cask   string `json:"cask"`
		} `json:"items"`
	}
	_ = getJSON(caskRankURL, &rank) // without statistics the list is alphabetical
	ranks := map[string]int{}
	for _, it := range rank.Items {
		ranks[it.Cask] = it.Number
	}
	out := make([]Cask, 0, len(raw))
	for _, c := range raw {
		if c.Disabled || c.URL == "" {
			continue
		}
		var apps []string
		hasPkg := false
		for _, art := range c.Artifacts {
			if list, ok := art["app"].([]any); ok {
				for _, v := range list {
					if s, ok := v.(string); ok && strings.HasSuffix(s, ".app") {
						apps = append(apps, filepath.Base(s))
					}
				}
			}
			if _, ok := art["pkg"]; ok {
				hasPkg = true
			}
		}
		if len(apps) == 0 && !hasPkg {
			continue // fonts, command line tools and the like: nothing to block as an app
		}
		name := c.Token
		if len(c.Name) > 0 {
			name = c.Name[0]
		}
		out = append(out, Cask{Token: c.Token, Name: name, Desc: c.Desc, Apps: apps, Rank: ranks[c.Token], URL: c.URL, SHA: c.SHA256})
	}
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := out[i].Rank, out[j].Rank
		switch {
		case ri > 0 && rj > 0:
			return ri < rj
		case ri > 0 || rj > 0:
			return ri > 0
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// caskJob is one app being added: what it is doing, and how to stop it.
type caskJob struct {
	token  string
	text   string
	cancel context.CancelFunc
}

func startCaskJob(token string) (context.Context, *caskJob) {
	ctx, cancel := context.WithCancel(context.Background())
	job := &caskJob{token: token, cancel: cancel}
	caskMu.Lock()
	caskJobs[token] = job
	caskMu.Unlock()
	return ctx, job
}

func (j *caskJob) say(text string) {
	caskMu.Lock()
	j.text = text
	caskMu.Unlock()
}

// end forgets the job, unless the same app is being added again already.
func (j *caskJob) end() {
	j.cancel()
	caskMu.Lock()
	if caskJobs[j.token] == j {
		delete(caskJobs, j.token)
	}
	caskMu.Unlock()
}

// CaskProgress is what adding a Homebrew app is doing right now, for the row.
func (a *App) CaskProgress(token string) string {
	caskMu.Lock()
	defer caskMu.Unlock()
	if job := caskJobs[token]; job != nil {
		return job.text
	}
	return ""
}

// CancelCask stops adding a Homebrew app. An app that has just been added stays in
// the list and is removed like any other.
func (a *App) CancelCask(token string) {
	caskMu.Lock()
	defer caskMu.Unlock()
	if job := caskJobs[token]; job != nil {
		job.cancel()
		delete(caskJobs, token)
	}
}

// findCask is the app in Homebrew's list with that token.
func (a *App) findCask(token string) (Cask, error) {
	list, err := a.HomebrewApps()
	if err != nil {
		return Cask{}, err
	}
	for _, c := range list {
		if c.Token == token {
			return c, nil
		}
	}
	return Cask{}, errors.New(T("brew.noSuchApp", "name", token))
}

// AddCask downloads a Homebrew app, reads its signature and icon, throws it away
// and adds it to the list. Adding is stricter, so it needs no padlock.
func (a *App) AddCask(id, token string) Result {
	ctx, job := startCaskJob(token)
	defer job.end()
	c, err := a.findCask(token)
	if err != nil {
		return Result{Message: err.Error()}
	}
	sig, err := inspectCask(ctx, c, job.say)
	if ctx.Err() != nil {
		return Result{} // cancelled: nothing was added and there is nothing to tell
	}
	if err != nil {
		return Result{Message: c.Name + ": " + err.Error()}
	}
	rule := core.AppRule{ID: core.NewID(), Name: c.Name, Cask: c.Token, BundleID: sig.bundleID, TeamID: sig.teamID, Kind: core.KindSigningID}
	if sig.apple {
		rule.Kind, rule.TeamID = core.KindPlatform, ""
	}
	if sig.icon != nil {
		// The app is not on the computer, so its icon is kept for the list (AppIcon).
		a.cacheIcon(sig.bundleID, iconURL(sig.icon))
		_ = os.MkdirAll(filepath.Dir(savedIconPath(sig.bundleID)), 0o755)
		_ = os.WriteFile(savedIconPath(sig.bundleID), sig.icon, 0o644)
	}
	keepInfo(c, sig.size, sig.bundleID) // for its row, if it is removed from the list
	note := ""
	if c.SHA == "no_check" {
		note = " " + T("brew.noChecksum")
	}
	return a.addAppRule(id, rule, T("msg.caskAdded", "name", c.Name)+note)
}

func safeName(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == ':' || r < ' ' {
			return '_'
		}
		return r
	}, s)
}

type caskSignature struct {
	signature
	icon []byte
	size int64 // of the download
}

// inspectCask is the download, check, open, read and clean up. Cancelling ctx stops it
// at the step it has come to, and the clean up is done as usual.
func inspectCask(ctx context.Context, c Cask, say func(string)) (caskSignature, error) {
	var sig caskSignature
	work, err := os.MkdirTemp("", "extrablocker-cask-")
	if err != nil {
		return sig, err
	}
	defer os.RemoveAll(work)
	file := filepath.Join(work, "download")
	if err := download(ctx, c, file, say); err != nil {
		return sig, err
	}
	if st, err := os.Stat(file); err == nil {
		sig.size = st.Size()
	}
	say(T("brew.opening"))
	root, detach, err := unpack(ctx, file, work)
	if err != nil {
		return sig, err
	}
	defer detach()
	if ctx.Err() != nil {
		return sig, ctx.Err()
	}
	app := findApp(root, c.Apps)
	if app == "" {
		return sig, errors.New(T("brew.noApp"))
	}
	say(T("brew.reading"))
	sig.signature = readSignature(app)
	if sig.bundleID == "" || (sig.teamID == "" && !sig.apple) {
		return sig, errors.New(T("brew.unsigned"))
	}
	if icon, err := appIconPNG(app); err == nil {
		sig.icon = icon
	}
	return sig, nil
}

type progressWriter struct {
	say         func(string)
	done, total int64
	last        time.Time
}

func (w *progressWriter) Write(p []byte) (int, error) {
	w.done += int64(len(p))
	if time.Since(w.last) > 300*time.Millisecond {
		w.last = time.Now()
		if w.total > 0 {
			w.say(T("brew.percent", "n", int(w.done*100/w.total)))
		} else {
			w.say(T("brew.megabytes", "n", int(w.done>>20)))
		}
	}
	return len(p), nil
}

func download(ctx context.Context, c Cask, file string, say func(string)) error {
	say(T("apps.downloading"))
	resp, err := httpGet(ctx, c.URL)
	if err != nil {
		return fmt.Errorf("%s: %w", T("brew.downloadFailed"), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return errors.New(T("brew.status", "code", resp.StatusCode))
	}
	f, err := os.Create(file)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	pw := &progressWriter{say: say, total: resp.ContentLength}
	n, err := io.Copy(io.MultiWriter(f, h, pw), io.LimitReader(resp.Body, caskMaxBytes+1))
	if err != nil {
		return fmt.Errorf("%s: %w", T("brew.interrupted"), err)
	}
	if n > caskMaxBytes {
		return errors.New(T("brew.tooBig"))
	}
	if c.SHA != "" && c.SHA != "no_check" && !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), c.SHA) {
		return errors.New(T("brew.badChecksum"))
	}
	return nil
}

// unpack opens the download read only and returns the folder to look in, and how
// to clean up (a disk image must be ejected).
func unpack(ctx context.Context, file, work string) (string, func(), error) {
	none := func() {}
	head := make([]byte, 8)
	if f, err := os.Open(file); err == nil {
		_, _ = io.ReadFull(f, head)
		f.Close()
	}
	dest := filepath.Join(work, "open")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return "", none, err
	}
	run := func(name string, args ...string) error {
		out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("%s: %s", filepath.Base(name), strings.TrimSpace(string(out)))
		}
		return nil
	}
	switch {
	case bytes.HasPrefix(head, []byte("PK\x03\x04")):
		return dest, none, run("/usr/bin/ditto", "-x", "-k", file, dest)
	case bytes.HasPrefix(head, []byte("xar!")):
		expanded := filepath.Join(work, "pkg")
		return expanded, none, run("/usr/sbin/pkgutil", "--expand-full", file, expanded)
	case bytes.HasPrefix(head, []byte{0x1f, 0x8b}), bytes.HasPrefix(head, []byte("BZh")), bytes.HasPrefix(head, []byte{0xfd, '7', 'z', 'X', 'Z'}):
		return dest, none, run("/usr/bin/tar", "-xf", file, "-C", dest)
	}
	// A disk image. Some show a licence first: hdiutil gets a "Y" so it never waits.
	// It is not stopped halfway by a cancel, since the image could stay mounted.
	cmd := exec.Command("/usr/bin/hdiutil", "attach", "-nobrowse", "-readonly", "-noautoopen", "-mountpoint", dest, file)
	cmd.Stdin = strings.NewReader(strings.Repeat("Y\n", 20))
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", none, fmt.Errorf("%s: %s", T("brew.openFailed"), firstLineOf(string(out)))
	}
	return dest, func() { _ = exec.Command("/usr/bin/hdiutil", "detach", dest, "-force").Run() }, nil
}

func firstLineOf(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(l); t != "" {
			return t
		}
	}
	return T("msg.unknownError")
}

// findApp looks for the app the cask installs, by name first, then the first app
// bundle it finds (not looking inside apps). A few levels deep is enough for disk
// images, archives and expanded installer packages.
func findApp(root string, names []string) string {
	want := map[string]bool{}
	for _, n := range names {
		want[n] = true
	}
	var first, named string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		if strings.Count(rel, string(os.PathSeparator)) > 6 {
			return filepath.SkipDir
		}
		if d.IsDir() && strings.HasSuffix(d.Name(), ".app") {
			if want[d.Name()] && named == "" {
				named = p
			}
			if first == "" {
				first = p
			}
			return filepath.SkipDir
		}
		return nil
	})
	if named != "" {
		return named
	}
	return first
}
