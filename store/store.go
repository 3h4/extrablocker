// Package store is where the policy lives. The command and the app talk to a Store and
// never touch the policy in any other way.
//
//   - Service: the root service over the local socket. The service checks every change
//     itself. Changes that need the padlock are made by running the command as an
//     administrator (sudo).
//   - File: a policy file, for development mode. The padlock is simulated so the rules
//     can be tried out. Nothing is blocked.
package store

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"extrablocker/admin"
	"extrablocker/core"
	"extrablocker/files"
	"extrablocker/locale/lang"
	"extrablocker/service"
)

// SocketPath is where the root service listens on this system. EXTRABLOCKER_SOCKET
// points the command and the app at a service in dev mode (extrablockerd run --dev).
var SocketPath = func() string {
	if s := os.Getenv("EXTRABLOCKER_SOCKET"); s != "" {
		return s
	}
	return service.DefaultPaths().Socket
}()

// Modes of a Status, which the app's pages compare with too.
const (
	ModeService  = "service"  // the real service
	ModePractice = "practice" // development mode: a policy file, nothing is blocked
	ModeTrial    = "trial"    // a service in dev mode (extrablockerd run --dev)
)

type Status struct {
	Mode       string // ModeService, ModePractice or ModeTrial
	Protecting bool
	Detail     string // in the program's language
	// From the engine.
	Engine   string
	Queries  uint64
	Blocked  uint64
	Problems []string
	// SantaLeft are the Santa rules the active lists want that Santa does not hold.
	SantaLeft []string
	// Firewall is whether the firewall's rules are loaded, which only the service can read.
	Firewall string
}

// LockedError means the change needs the padlock. There is always a reason.
type LockedError struct{ Reasons []string }

func (e *LockedError) Error() string { return strings.Join(e.Reasons, ". ") }

type Store interface {
	Load() (core.Policy, error)
	// Apply saves new in place of old after checking it.
	Apply(old, new core.Policy) (core.Policy, error)
	Status() Status
	// Unlocked says when the padlock closes. The time is zero when it has no limit: for
	// an administrator, and after a new installation until the first lock.
	Unlocked() (bool, time.Time)
	Unlock() error
	Lock() error
	Where() string
}

// Commit is the one way to change a policy: validate, check the padlock, apply.
func Commit(s Store, old, new core.Policy) (core.Policy, error) {
	new.Normalize()
	if problems := core.Validate(new); len(problems) > 0 {
		return old, errors.New(problems[0])
	}
	reasons := core.ReasonsRequiringUnlock(old, new)
	if len(reasons) > 0 {
		if ok, _ := s.Unlocked(); !ok {
			return old, &LockedError{Reasons: reasons}
		}
	}
	saved, err := s.Apply(old, new)
	var locked *LockedError
	if errors.As(err, &locked) && len(reasons) > 0 {
		locked.Reasons = reasons // the service speaks its own language
	}
	return saved, err
}

// File store

type File struct {
	Path string
}

type fileState struct {
	UnlockedUntil time.Time `json:"unlockedUntil"`
	Setup         bool      `json:"setup,omitempty"` // open until the first lock
}

func (f *File) statePath() string { return f.Path + ".state" }

func (f *File) Where() string { return f.Path }

func (f *File) Load() (core.Policy, error) {
	data, err := os.ReadFile(f.Path)
	if err != nil {
		return core.Policy{}, err
	}
	var p core.Policy
	if err := json.Unmarshal(data, &p); err != nil {
		return core.Policy{}, fmt.Errorf("%s: %w", lang.T("store.unreadable", "path", f.Path), err)
	}
	p.Normalize()
	return p, nil
}

func (f *File) Save(p core.Policy) error {
	p.Normalize()
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return files.Write(f.Path, data, 0o644)
}

func (f *File) Apply(old, new core.Policy) (core.Policy, error) {
	if err := f.Save(new); err != nil {
		return old, err
	}
	return new, nil
}

func (f *File) Status() Status {
	return Status{Mode: ModePractice, Protecting: true, Detail: lang.T("detail.practice")}
}

func (f *File) Unlocked() (bool, time.Time) {
	var st fileState
	if data, err := os.ReadFile(f.statePath()); err == nil {
		_ = json.Unmarshal(data, &st)
	}
	if st.Setup {
		return true, time.Time{}
	}
	return time.Now().Before(st.UnlockedUntil), st.UnlockedUntil
}

func (f *File) Unlock() error {
	data, _ := json.Marshal(fileState{UnlockedUntil: time.Now().Add(service.UnlockMinutes * time.Minute)})
	return os.WriteFile(f.statePath(), data, 0o644)
}

func (f *File) Lock() error {
	data, _ := json.Marshal(fileState{})
	return os.WriteFile(f.statePath(), data, 0o644)
}

// DemoPath is where `extrablocker demo` keeps its practice policy.
func DemoPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".extrablocker-demo", "policy.json")
}

// Service store

type Service struct {
	Socket string
}

func ServiceAvailable() bool {
	_, err := os.Stat(SocketPath)
	return err == nil
}

func (s *Service) Where() string { return lang.T("store.where", "socket", s.Socket) }

func (s *Service) call(req service.Request) (service.Response, error) {
	conn, err := net.DialTimeout("unix", s.Socket, 5*time.Second)
	if err != nil {
		return service.Response{}, fmt.Errorf("%s: %w", lang.T("store.noAnswer"), err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(200 * time.Second))
	data, _ := json.Marshal(req)
	if _, err := conn.Write(append(data, '\n')); err != nil {
		return service.Response{}, err
	}
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return service.Response{}, fmt.Errorf("%s: %w", lang.T("store.noReply"), err)
	}
	var resp service.Response
	if err := json.Unmarshal(line, &resp); err != nil {
		return service.Response{}, err
	}
	return resp, nil
}

func (s *Service) Load() (core.Policy, error) {
	resp, err := s.call(service.Request{Op: "policy"})
	if err != nil {
		return core.Policy{}, err
	}
	if !resp.OK || resp.Policy == nil {
		return core.Policy{}, errors.New(resp.Error)
	}
	resp.Policy.Normalize()
	return *resp.Policy, nil
}

func (s *Service) Apply(old, new core.Policy) (core.Policy, error) {
	if admin.Is() && len(core.UnlockReasons(old, new)) > 0 {
		lock, err := service.UnlockForOneChange(service.DefaultPaths(), service.Trusted)
		if err != nil {
			return old, err
		}
		defer lock()
	}
	resp, err := s.call(service.Request{Op: "apply", Policy: &new})
	if err != nil {
		return old, err
	}
	if len(resp.Reasons) > 0 {
		return old, &LockedError{Reasons: resp.Reasons}
	}
	if !resp.OK || resp.Policy == nil {
		return old, errors.New(cmp.Or(resp.Error, lang.T("store.failed")))
	}
	return *resp.Policy, nil
}

func (s *Service) Status() Status {
	resp, err := s.call(service.Request{Op: "status"})
	if err != nil || resp.Status == nil {
		noAnswer := lang.T("detail.no-answer")
		return Status{Mode: ModeService, Detail: noAnswer, Problems: []string{noAnswer}}
	}
	st := resp.Status
	count, total := 0, 0
	read, _ := fmt.Sscanf(st.ServicesLine, "%d of %d", &count, &total)
	// On Windows it is 0 of 0 without a network: then nothing asks anybody else either.
	pointing := read == 2 && count == total
	out := Status{Mode: ModeService, Protecting: st.ResolverAnswering && pointing && !st.NothingBlocked, Engine: st.Engine,
		Problems: st.Problems, SantaLeft: st.SantaLeft, Firewall: st.Firewall}
	if st.Stats != nil {
		out.Queries, out.Blocked = st.Stats.Queries, st.Stats.Blocked
	}
	switch {
	case st.Engine == "go-dev":
		out.Mode, out.Detail = ModeTrial, lang.T("detail.trial", "where", strings.Join(st.Listening, ", "))
	case !st.ResolverAnswering:
		out.Detail = lang.T("detail.resolver-down")
	default:
		out.Detail = lang.T("detail.services", "count", count, "total", total)
	}
	return out
}

// With the service, the padlock is an unlock file only an administrator can write.
// Running the command as an administrator counts as unlocked.
func (s *Service) Unlocked() (bool, time.Time) {
	if admin.Is() {
		return true, time.Time{}
	}
	resp, err := s.call(service.Request{Op: "unlockStatus"})
	if err != nil || !resp.Unlocked {
		return false, time.Time{}
	}
	if resp.UnlockedUntil == nil {
		return true, time.Time{} // open until the first lock
	}
	return true, *resp.UnlockedUntil
}

func (s *Service) Unlock() error {
	// A service in dev mode runs as the person and trusts their own unlock file.
	if dir := os.Getenv("EXTRABLOCKER_DEV_DIR"); dir != "" {
		_, err := service.WriteUnlock(service.PathsUnder(dir), service.UnlockMinutes*time.Minute)
		return err
	}
	if !admin.Is() {
		if runtime.GOOS == "windows" {
			return errors.New(lang.T("store.unlockWindows"))
		}
		return errors.New(lang.T("store.unlock"))
	}
	_, err := service.WriteUnlock(service.DefaultPaths(), service.UnlockMinutes*time.Minute)
	return err
}

// PretendInstalled opens the padlock as a new installation does, until the first lock.
// Only in development mode: for real the installer does it, as an administrator.
func PretendInstalled(s Store) error {
	if f, ok := s.(*File); ok {
		data, _ := json.Marshal(fileState{Setup: true})
		return os.WriteFile(f.statePath(), data, 0o644)
	}
	if dir := os.Getenv("EXTRABLOCKER_DEV_DIR"); dir != "" {
		return os.WriteFile(service.PathsUnder(dir).Unlock, service.SetupUnlock(), 0o644)
	}
	return nil
}

// DevMode reports whether the command or app talks to a service in dev mode.
func DevMode() bool { return os.Getenv("EXTRABLOCKER_DEV_DIR") != "" }

// Update has the service replace Extra Blocker with the latest version. It answers at
// once, and UpdateStatus tells how far it has come. While the service is replaced there
// is no answer.
func (s *Service) Update() (service.UpdateStatus, string, error) { return s.update("update") }

func (s *Service) UpdateStatus() (service.UpdateStatus, string, error) {
	return s.update("updateStatus")
}

func (s *Service) update(op string) (service.UpdateStatus, string, error) {
	resp, err := s.call(service.Request{Op: op})
	if err != nil {
		return service.UpdateStatus{}, "", err
	}
	if !resp.OK || resp.Update == nil {
		return service.UpdateStatus{}, "", errors.New(resp.Error)
	}
	return *resp.Update, resp.Version, nil
}

func (s *Service) Lock() error {
	resp, err := s.call(service.Request{Op: "lock"})
	if err != nil {
		return err
	}
	if !resp.OK {
		return errors.New(resp.Error)
	}
	return nil
}
