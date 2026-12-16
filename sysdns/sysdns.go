// Package sysdns points the computer's DNS at ExtraBlocker's resolver, and back.
//
// The rules, learned the hard way:
//
//   - The caller checks that the resolver answers its health query before Point.
//   - Every original setting is saved before any one is changed, so a failure half way
//     is still recoverable.
//   - A network service that already uses local DNS without a saved record is refused:
//     its real settings cannot be known any more.
//   - Restore keeps the record of a network service that is missing right now (a
//     detached dock). When it is back it still points here, and gets its record back.
package sysdns

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"extrablocker/files"
	"extrablocker/locale/lang"
)

// Settings is one network service's DNS: "automatic" (from the network) or "manual".
type Settings struct {
	Mode    string   `json:"mode"`
	Servers []string `json:"servers"`
}

// Local says whether the service asks this computer only, and so ExtraBlocker.
func (s Settings) Local() bool {
	if len(s.Servers) == 0 {
		return false
	}
	for _, v := range s.Servers {
		if v != "127.0.0.1" && v != "::1" {
			return false
		}
	}
	return true
}

// Report says what Restore did. Nothing in it is fatal on its own.
type Report struct {
	Restored int      // services given back their saved settings
	Reset    []string // services pointing at ExtraBlocker with no record, set to automatic
	Skipped  []string // saved services that are not present now; their record is kept
	Errors   []string
}

// Empty says that there was nothing to do: no network service pointed at ExtraBlocker.
func (r Report) Empty() bool {
	return r.Restored+len(r.Reset)+len(r.Skipped)+len(r.Errors) == 0
}

// Text is the report in the program's language (lang.Use).
func (r Report) Text() string {
	t := lang.Current()
	var lines []string
	if r.Empty() {
		lines = append(lines, t.T("stop.none"))
	}
	if r.Restored > 0 {
		lines = append(lines, t.T("stop.restored", "n", r.Restored))
	}
	if len(r.Reset) > 0 {
		lines = append(lines, t.T("stop.reset", "services", t.Join(r.Reset)))
	}
	if len(r.Skipped) > 0 {
		lines = append(lines, t.T("stop.skipped", "services", t.Join(r.Skipped)))
	}
	for _, e := range r.Errors {
		lines = append(lines, t.T("stop.error", "error", e))
	}
	return strings.Join(lines, "\n") + "\n"
}

// ErrNotAllRestored is Restore's error when some network services kept Extra Blocker's
// DNS. It is put in words when it is read.
var ErrNotAllRestored error = notAllRestored{}

type notAllRestored struct{}

func (notAllRestored) Error() string { return lang.T("stop.notAll") }

type Switcher interface {
	// Point sends the system's DNS to the local servers and returns how many network
	// services it changed.
	Point(local []string) (int, error)
	// Restore gives every saved service its settings back. With reset, services that
	// still point at ExtraBlocker without a record get automatic DNS (for recovery).
	Restore(reset bool) (Report, error)
	// Pointing counts the services resolving through ExtraBlocker, out of all.
	Pointing() (pointing, total int, err error)
	// NetworkDNS is the DNS servers the current network handed out, for internal zones.
	NetworkDNS() []string
	FlushCaches()
}

// Runner runs system commands. Tests replace it.
type Runner interface {
	Run(timeout time.Duration, name string, args ...string) (string, error)
}

// ExecRunner runs the command with a plain environment. It is killed when the time is
// up, and a child it left holding the output cannot keep Run waiting either.
type ExecRunner struct{}

var safeEnv = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LANG=C", "LC_ALL=C"}

func (ExecRunner) Run(timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	if os.PathSeparator == '/' {
		cmd.Env = safeEnv
	}
	cmd.WaitDelay = time.Second
	res, err := cmd.CombinedOutput()
	out := string(res)
	switch {
	case err == nil:
		return out, nil
	case ctx.Err() != nil:
		return out, fmt.Errorf("%s timed out", name)
	}
	return out, fmt.Errorf("%s %s: %v: %s", name, strings.Join(args, " "), err, strings.TrimSpace(out))
}

// For returns the switcher for an operating system.
func For(goos string) Switcher {
	switch goos {
	case "darwin":
		return &Mac{Run: ExecRunner{}, Backup: MacBackupPath, Unrestored: MacUnrestoredPath}
	case "linux":
		return &Linux{Run: ExecRunner{}}
	case "windows":
		return &Windows{Run: ExecRunner{}, Backup: `C:\ProgramData\ExtraBlocker\original-dns.json`,
			Unrestored: `C:\ProgramData\ExtraBlocker\unrestored-dns.json`}
	}
	return None{}
}

// None changes nothing. Used for trying the service out without touching the system.
type None struct{}

func (None) Point([]string) (int, error)  { return 0, nil }
func (None) Restore(bool) (Report, error) { return Report{}, nil }
func (None) Pointing() (int, int, error)  { return 0, 0, nil }
func (None) NetworkDNS() []string         { return nil }
func (None) FlushCaches()                 {}

// The saved settings file.

type backup struct {
	Version  int                 `json:"version"`
	Services map[string]Settings `json:"services"`
}

func readBackup(path string) (backup, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return backup{Version: 1, Services: map[string]Settings{}}, false, nil
	}
	if err != nil {
		return backup{}, true, err
	}
	var b backup
	if err := json.Unmarshal(data, &b); err != nil || b.Version != 1 || b.Services == nil {
		return backup{}, true, errors.New("the saved DNS settings have an unknown format")
	}
	for name, s := range b.Services {
		if s.Servers == nil {
			s.Servers = []string{}
			b.Services[name] = s
		}
	}
	return b, true, nil
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return files.Write(path, append(data, '\n'), 0o600)
}

// perService is what macOS and Windows have in common: named network services
// (adapters) that each carry a DNS setting.
type perService interface {
	services() (active []string, all map[string]bool, err error)
	get(service string) (Settings, error)
	set(service string, s Settings) error
}

// readAway is the saved settings of the services that were missing when the others got
// theirs back. A file that cannot be read is as good as none.
func readAway(path string) map[string]Settings {
	b, _, err := readBackup(path)
	if err != nil {
		return map[string]Settings{}
	}
	return b.Services
}

func writeAway(path string, away map[string]Settings) error {
	if len(away) > 0 {
		return writeJSON(path, backup{Version: 1, Services: away})
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func pointServices(ps perService, backupPath, unrestoredPath string, local []string) (int, error) {
	if len(local) == 0 {
		return 0, errors.New("no local resolver to point at")
	}
	active, _, err := ps.services()
	if err != nil {
		return 0, err
	}
	b, _, err := readBackup(backupPath)
	if err != nil {
		return 0, err
	}
	away := readAway(unrestoredPath)
	// One service that cannot be read or changed does not keep the others from pointing here.
	var failed, elsewhere []string
	changedRecord, changedAway := false, false
	for _, s := range active {
		current, err := ps.get(s)
		if err != nil {
			failed = append(failed, err.Error())
			continue
		}
		if !current.Local() {
			elsewhere = append(elsewhere, s)
		}
		if _, saved := b.Services[s]; saved {
			continue
		}
		record, wasAway := away[s]
		if current.Local() && !wasAway {
			return 0, fmt.Errorf("the network service %q already uses local DNS, so its real settings cannot be saved", s)
		}
		if !current.Local() {
			record = current
		}
		b.Services[s] = record
		delete(away, s)
		changedRecord, changedAway = true, changedAway || wasAway
	}
	if changedRecord {
		// Every record is on disk before the first change.
		if err := writeJSON(backupPath, b); err != nil {
			return 0, err
		}
	}
	if changedAway {
		if err := writeAway(unrestoredPath, away); err != nil {
			failed = append(failed, err.Error())
		}
	}
	changed := 0
	for _, s := range elsewhere {
		if err := ps.set(s, Settings{Mode: "manual", Servers: local}); err != nil {
			failed = append(failed, err.Error())
			continue
		}
		changed++
	}
	if len(failed) > 0 {
		return changed, errors.New(strings.Join(failed, ", "))
	}
	return changed, nil
}

func restoreServices(ps perService, backupPath, unrestoredPath string, reset bool) (Report, error) {
	var r Report
	b, exists, err := readBackup(backupPath)
	if err != nil {
		if !reset {
			return r, err
		}
		// Recovery goes on without the record: keep the unreadable file for a person
		// to look at, and give the services automatic DNS below.
		r.Errors = append(r.Errors, err.Error())
		_ = os.Rename(backupPath, backupPath+".unreadable")
		b, exists = backup{}, false
	}
	_, all, err := ps.services()
	if err != nil {
		return r, err
	}
	away, changedAway := readAway(unrestoredPath), false
	var failed []string
	giveBack := func(name string, s Settings) bool {
		if err := ps.set(name, s); err != nil {
			failed = append(failed, name+": "+err.Error())
			return false
		}
		r.Restored++
		return true
	}
	for _, name := range slices.Sorted(maps.Keys(b.Services)) {
		if all[name] {
			giveBack(name, b.Services[name])
		} else {
			r.Skipped = append(r.Skipped, name)
		}
	}
	// Those that were missing the last time and are here again still point here, unless
	// somebody has changed them.
	for _, name := range slices.Sorted(maps.Keys(away)) {
		if _, now := b.Services[name]; now || !all[name] {
			continue
		}
		if cur, err := ps.get(name); err == nil && (!cur.Local() || giveBack(name, away[name])) {
			delete(away, name)
			changedAway = true
		}
	}
	r.Errors = append(r.Errors, failed...)
	if len(failed) > 0 && !reset {
		return r, ErrNotAllRestored
	}
	for _, name := range r.Skipped {
		away[name] = b.Services[name]
		changedAway = true
	}
	if changedAway {
		if err := writeAway(unrestoredPath, away); err != nil {
			r.Errors = append(r.Errors, err.Error())
		}
	}
	if exists && len(failed) == 0 {
		_ = os.Remove(backupPath)
	}
	if reset {
		active, _, err := ps.services()
		if err == nil {
			for _, s := range active {
				cur, err := ps.get(s)
				if err == nil && cur.Local() {
					if err := ps.set(s, Settings{Mode: "automatic", Servers: []string{}}); err != nil {
						r.Errors = append(r.Errors, s+": "+err.Error())
					} else {
						r.Reset = append(r.Reset, s)
					}
				}
			}
		}
	}
	return r, nil
}

func countPointing(ps perService) (int, int, error) {
	active, _, err := ps.services()
	if err != nil {
		return 0, 0, err
	}
	n := 0
	for _, s := range active {
		if cur, err := ps.get(s); err == nil && cur.Local() {
			n++
		}
	}
	return n, len(active), nil
}

// cleanServers keeps literal, usable addresses (at most three) from network data.
func cleanServers(raw []string) []string {
	var out []string
	for _, v := range raw {
		ip := net.ParseIP(strings.TrimSpace(strings.SplitN(v, "%", 2)[0]))
		if ip == nil || ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() {
			continue
		}
		if s := ip.String(); !slices.Contains(out, s) {
			out = append(out, s)
		}
		if len(out) == 3 {
			break
		}
	}
	return out
}
