// Package service is the root service behind the command and the app: it owns the
// policy, answers on a local socket and enforces changes.
//
// Trust: the socket is open to every local user, so nothing a client says is taken
// on faith. Every policy is validated and every change is classified here. Changes
// that need the padlock are accepted only while an unlock file exists that only an
// administrator can write (`sudo extrablocker unlock` writes it, the app asks the system
// for an administrator to run that). The file is trusted only when root owns it and
// nobody else can write it or its folder.
//
// Enforcement goes through an Enforcer. The engine (engine.go) runs ExtraBlocker's own
// resolver and points the system's DNS at it, as config.json in the service folder says.
package service

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"extrablocker/core"
	"extrablocker/files"
	"extrablocker/locale/lang"
	"extrablocker/resolver"
)

// Paths for each system.
type Paths struct {
	Dir    string // root-owned folder
	Policy string
	// PolicyCopy is the last policy that could be read, for when Policy cannot.
	PolicyCopy string
	Config     string // config.json: the resolver's settings
	Unlock     string // written by an administrator, read by the service
	Santa      string // the Santa rules the service has added (macOS)
	// Installation tells one installation from the next, for the app. Installing over an
	// earlier one leaves it, and uninstalling removes it.
	Installation string
	Socket       string
}

func PathsFor(goos string) Paths {
	slash := func(dir, name string) string { return dir + "/" + name }
	switch goos {
	case "darwin":
		p := pathsIn("/Library/Application Support/ExtraBlocker/app", slash)
		p.Socket = "/var/run/se.extrablocker.appd.sock"
		return p
	case "windows":
		return pathsIn(`C:\ProgramData\ExtraBlocker`, func(dir, name string) string { return dir + `\` + name })
	default:
		p := pathsIn("/var/lib/extrablocker", slash)
		p.Socket = "/run/extrablocker.sock"
		return p
	}
}

// PathsUnder puts everything in one folder, for trying the service out as an ordinary
// user (extrablockerd run --dev DIR). Nothing outside the folder is touched.
func PathsUnder(dir string) Paths {
	return pathsIn(dir, func(dir, name string) string { return filepath.Join(dir, name) })
}

func pathsIn(dir string, join func(dir, name string) string) Paths {
	j := func(name string) string { return join(dir, name) }
	return Paths{Dir: dir, Policy: j("policy.json"), PolicyCopy: j("policy-copy.json"), Config: j("config.json"), Unlock: j("unlocked-until"),
		Santa: j("santa-rules.json"), Installation: j("installation"), Socket: j("extrablocker.sock")}
}

func DefaultPaths() Paths { return PathsFor(runtime.GOOS) }

// UnlockMinutes is how long the padlock stays open.
const UnlockMinutes = 15

type unlockFile struct {
	Until time.Time `json:"until"`
	// Setup is a new installation, open without a time limit until the first lock, so
	// that the person can set up their lists first. Locking removes the file, and only
	// the installer writes it.
	Setup bool `json:"setup,omitempty"`
}

// SetupUnlock is the unlock file of a new installation, open until the first lock.
func SetupUnlock() []byte {
	data, _ := json.Marshal(unlockFile{Setup: true})
	return data
}

// WriteUnlock opens the padlock until now+d. Only an administrator can write the file.
// A new installation that nobody has locked yet stays open without a time limit, and
// the time is then zero.
func WriteUnlock(p Paths, d time.Duration) (time.Time, error) {
	var open unlockFile
	if data, err := os.ReadFile(p.Unlock); err == nil && json.Unmarshal(data, &open) == nil && open.Setup {
		return time.Time{}, nil
	}
	if d > UnlockMinutes*time.Minute {
		d = UnlockMinutes * time.Minute
	}
	until := time.Now().Add(d)
	data, _ := json.Marshal(unlockFile{Until: until})
	if err := files.Write(p.Unlock, data, 0o644); err != nil {
		return time.Time{}, errors.New(lang.T("store.unlockFailed", "error", err.Error()))
	}
	return until, nil
}

// UnlockForOneChange opens the padlock for a change that an administrator makes with the
// command. The function it returns closes it after that. A padlock that is open already
// stays as it is, for as long as it was going to.
func UnlockForOneChange(p Paths, trusted func(string) bool) (lock func(), err error) {
	if until, open := ReadUnlock(p, trusted); open && (until.IsZero() || time.Until(until) > time.Minute) {
		return func() {}, nil
	}
	if _, err := WriteUnlock(p, 2*time.Minute); err != nil {
		return nil, err
	}
	return func() { _ = ClearUnlock(p) }, nil
}

func ClearUnlock(p Paths) error {
	err := os.Remove(p.Unlock)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// ReadUnlock returns when the padlock closes, if the file is present, trusted and
// current. The time is zero when it is open until the first lock.
func ReadUnlock(p Paths, trusted func(string) bool) (time.Time, bool) {
	data, err := os.ReadFile(p.Unlock)
	if err != nil || !trusted(p.Unlock) {
		return time.Time{}, false
	}
	var u unlockFile
	if json.Unmarshal(data, &u) != nil {
		return time.Time{}, false
	}
	if u.Setup {
		return time.Time{}, true
	}
	// A time further ahead than the longest unlock is not believed.
	if time.Now().After(u.Until) || time.Until(u.Until) > UnlockMinutes*time.Minute+time.Minute {
		return time.Time{}, false
	}
	return u.Until, true
}

// Trusted reports whether only an administrator could have written path: root owns
// it and its folder, and neither is writable by anyone else. (Windows relies on the
// folder's permissions, set when installing.)
func Trusted(path string) bool { return TrustedBy(0)(path) }

// TrustedBy is Trusted for another owner. Only dev mode uses it, with the person's own
// account: there the service runs as that person and protects nothing.
func TrustedBy(uid int) func(string) bool {
	return func(path string) bool {
		if runtime.GOOS == "windows" {
			return true
		}
		for _, p := range []string{path, filepath.Dir(path)} {
			info, err := os.Lstat(p)
			if err != nil || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0o022 != 0 || !ownedBy(info, uid) {
				return false
			}
		}
		return true
	}
}

// Requests and responses, one JSON line each.

type Request struct {
	Op     string       `json:"op"`
	Policy *core.Policy `json:"policy,omitempty"`
}

type Status struct {
	ResolverAnswering bool   `json:"resolverAnswering"`
	ServicesLine      string `json:"servicesLine"` // "N of M", empty when it cannot be read
	// Engine is "go", or "go-dev" in dev mode, where the system's DNS is left alone.
	Engine    string          `json:"engine,omitempty"`
	Stats     *resolver.Stats `json:"stats,omitempty"`
	Listening []string        `json:"listening,omitempty"`
	Problems  []string        `json:"problems,omitempty"`
	// NothingBlocked is when there are no lists because they could not be read.
	NothingBlocked bool `json:"nothingBlocked,omitempty"`
	// SantaLeft are the Santa rules the active lists want that Santa does not hold.
	SantaLeft []string `json:"santaLeft,omitempty"`
	// Firewall is whether its rules are loaded, see protect.FirewallState.
	Firewall string `json:"firewall,omitempty"`
}

// UpdateStatus is how far an update has come (package update).
type UpdateStatus struct {
	Stage   string `json:"stage,omitempty"` // empty when there has been none
	Version string `json:"version,omitempty"`
	Percent int    `json:"percent,omitempty"`
	Error   string `json:"error,omitempty"`
}

const (
	UpdateDownloading = "downloading"
	UpdateInstalling  = "installing"
	UpdateDone        = "done"
	UpdateFailed      = "failed"
)

type Response struct {
	OK            bool          `json:"ok"`
	Error         string        `json:"error,omitempty"`
	Reasons       []string      `json:"reasons,omitempty"`
	Policy        *core.Policy  `json:"policy,omitempty"`
	Status        *Status       `json:"status,omitempty"`
	Unlocked      bool          `json:"unlocked,omitempty"`
	UnlockedUntil *time.Time    `json:"unlockedUntil,omitempty"` // left out when open until the first lock
	Update        *UpdateStatus `json:"update,omitempty"`
	Version       string        `json:"version,omitempty"` // the service's, with Update
}
