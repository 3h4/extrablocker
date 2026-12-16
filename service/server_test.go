package service

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"extrablocker/core"
)

type fakeEnforcer struct {
	applied []core.Policy
	fail    bool
}

func (f *fakeEnforcer) Apply(p core.Policy) error {
	if f.fail {
		return errors.New("failed")
	}
	f.applied = append(f.applied, p)
	return nil
}
func (f *fakeEnforcer) Start(core.Policy)     {}
func (f *fakeEnforcer) Tick(core.Policy)      {}
func (f *fakeEnforcer) CloseApps(core.Policy) {}
func (f *fakeEnforcer) Stop()                 {}
func (f *fakeEnforcer) Status() Status {
	return Status{ResolverAnswering: true, ServicesLine: "8 of 8"}
}

func testServer(t *testing.T) (*Server, *fakeEnforcer, Paths) {
	t.Helper()
	dir := t.TempDir()
	p := Paths{Dir: dir, Policy: filepath.Join(dir, "policy.json"), Unlock: filepath.Join(dir, "unlocked-until")}
	base := core.EnsureDNSList(core.Policy{Version: 1, Lists: []core.List{core.NewList("list-1", "Distractions", "#D23A2A")}})
	base.Lists[0].Blocks = []string{"youtube.com"}
	data, _ := json.Marshal(base)
	if err := os.WriteFile(p.Policy, data, 0o644); err != nil {
		t.Fatal(err)
	}
	f := &fakeEnforcer{}
	s := NewServer(p, f)
	s.Trusted = func(string) bool { return true } // tests do not run as root
	return s, f, p
}

func edit(t *testing.T, s *Server, change func(p *core.Policy)) Response {
	t.Helper()
	p := s.Handle(Request{Op: "policy"}).Policy.Clone()
	change(&p)
	return s.Handle(Request{Op: "apply", Policy: &p})
}

func TestPadlockIsEnforcedByTheService(t *testing.T) {
	s, f, p := testServer(t)
	if r := edit(t, s, func(p *core.Policy) { p.Lists[0].Blocks = append(p.Lists[0].Blocks, "reddit.com") }); !r.OK {
		t.Fatalf("a stricter change is free: %+v", r)
	}
	if len(f.applied) != 1 {
		t.Fatal("the enforcer must run")
	}
	r := edit(t, s, func(p *core.Policy) { p.Lists[0].Blocks = nil })
	if r.OK || len(r.Reasons) == 0 {
		t.Fatalf("removing without the padlock must be refused: %+v", r)
	}
	if _, err := WriteUnlock(p, 5*time.Minute); err != nil {
		t.Fatal(err)
	}
	if r := s.Handle(Request{Op: "unlockStatus"}); !r.Unlocked {
		t.Error("unlock status")
	}
	if r := edit(t, s, func(p *core.Policy) { p.Lists[0].Blocks = nil }); !r.OK {
		t.Fatalf("removing while unlocked: %+v", r)
	}
	if r := s.Handle(Request{Op: "lock"}); !r.OK {
		t.Fatal("anyone may lock")
	}
	if r := edit(t, s, func(p *core.Policy) { p.Lists[0].Exceptions = []string{"sverigesradio.se"} }); r.OK {
		t.Error("locked again: an exception needs the padlock")
	}
}

func TestUntrustedOrStaleUnlockIsIgnored(t *testing.T) {
	s, _, p := testServer(t)
	if _, err := WriteUnlock(p, 5*time.Minute); err != nil {
		t.Fatal(err)
	}
	s.Trusted = func(string) bool { return false }
	if r := edit(t, s, func(p *core.Policy) { p.Lists[0].Blocks = nil }); r.OK {
		t.Error("an unlock file someone else could have written must not count")
	}
	s.Trusted = func(string) bool { return true }
	data, _ := json.Marshal(unlockFile{Until: time.Now().Add(48 * time.Hour)})
	_ = os.WriteFile(p.Unlock, data, 0o644)
	if r := edit(t, s, func(p *core.Policy) { p.Lists[0].Blocks = nil }); r.OK {
		t.Error("an unlock far beyond 15 minutes must not be believed")
	}
	data, _ = json.Marshal(unlockFile{Until: time.Now().Add(-time.Minute)})
	_ = os.WriteFile(p.Unlock, data, 0o644)
	if r := edit(t, s, func(p *core.Policy) { p.Lists[0].Blocks = nil }); r.OK {
		t.Error("an expired unlock must not count")
	}
}

// A new installation is open without a time limit, but only until the first lock, and
// only when an administrator wrote the file.
func TestOpenUntilTheFirstLock(t *testing.T) {
	s, _, p := testServer(t)
	if err := os.WriteFile(p.Unlock, SetupUnlock(), 0o644); err != nil {
		t.Fatal(err)
	}
	s.Trusted = func(string) bool { return false }
	if r := s.Handle(Request{Op: "unlockStatus"}); r.Unlocked {
		t.Fatal("a file someone else could have written must not count")
	}
	s.Trusted = func(string) bool { return true }
	if _, err := WriteUnlock(p, 2*time.Minute); err != nil { // sudo extrablocker add
		t.Fatal(err)
	}
	if r := s.Handle(Request{Op: "unlockStatus"}); !r.Unlocked || r.UnlockedUntil != nil {
		t.Fatalf("open without a time limit: %+v", r)
	}
	if r := edit(t, s, func(p *core.Policy) { p.Lists[0].Blocks = nil }); !r.OK {
		t.Fatalf("removing before the first lock: %+v", r)
	}
	if r := s.Handle(Request{Op: "lock"}); !r.OK {
		t.Fatal("anyone may lock")
	}
	if r := s.Handle(Request{Op: "unlockStatus"}); r.Unlocked {
		t.Fatal("still open after the first lock")
	}
	if until, err := WriteUnlock(p, time.Hour); err != nil || until.IsZero() || time.Until(until) > UnlockMinutes*time.Minute {
		t.Fatalf("after the first lock an unlock is 15 minutes: %v %v", until, err)
	}
}

func TestInvalidPoliciesAndFailedEnforcement(t *testing.T) {
	s, f, p := testServer(t)
	if r := edit(t, s, func(p *core.Policy) { p.Lists[0].Blocks = append(p.Lists[0].Blocks, "apple.com") }); r.OK {
		t.Error("a protected domain must be refused")
	}
	before, _ := os.ReadFile(p.Policy)
	f.fail = true
	if r := edit(t, s, func(p *core.Policy) { p.Lists[0].Blocks = append(p.Lists[0].Blocks, "twitch.tv") }); r.OK {
		t.Error("a failed enforcement must be reported")
	}
	after, _ := os.ReadFile(p.Policy)
	if string(before) != string(after) {
		t.Error("a failed enforcement must keep the previous policy file")
	}
	if slices.Contains(s.Handle(Request{Op: "policy"}).Policy.Lists[0].Blocks, "twitch.tv") {
		t.Error("a failed enforcement must keep the previous policy in memory")
	}
}

func TestTrustedNeedsRoot(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "unlocked-until")
	_ = os.WriteFile(path, []byte("{}"), 0o644)
	if os.Geteuid() != 0 && Trusted(path) {
		t.Error("a file the daily account wrote must never be trusted")
	}
}

func TestSocketRoundTrip(t *testing.T) {
	s, _, _ := testServer(t)
	dir, err := os.MkdirTemp("/tmp", "ebsock")
	if err != nil {
		t.Skip(err)
	}
	defer os.RemoveAll(dir)
	ln, err := Listen(filepath.Join(dir, "s.sock"))
	if err != nil {
		t.Skip(err)
	}
	defer ln.Close()
	go s.Serve(ln)
	conn, err := net.Dial("unix", filepath.Join(dir, "s.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_, _ = conn.Write([]byte(`{"op":"policy"}` + "\n"))
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	var r Response
	if json.Unmarshal(line, &r) != nil || !r.OK || r.Policy == nil || len(r.Policy.Lists) != 2 {
		t.Fatalf("socket answer: %s", line)
	}
}

// Any user may connect, so a request that never ends must not be kept in memory.
func TestEndlessRequestIsCutOff(t *testing.T) {
	s, _, _ := testServer(t)
	client, server := net.Pipe()
	defer client.Close()
	go s.serveConn(server)
	go func() {
		chunk := bytes.Repeat([]byte("x"), 1<<20)
		for {
			if _, err := client.Write(chunk); err != nil {
				return
			}
		}
	}()
	_ = client.SetReadDeadline(time.Now().Add(10 * time.Second))
	line, err := bufio.NewReader(client).ReadBytes('\n')
	if err != nil || !bytes.Contains(line, []byte("too large")) {
		t.Fatalf("%q %v", line, err)
	}
}

type fakeUpdater struct{ started int }

func (f *fakeUpdater) Start() { f.started++ }
func (f *fakeUpdater) Status() UpdateStatus {
	return UpdateStatus{Stage: UpdateDownloading, Percent: 7}
}

// Asking how an update goes does not start one, and a request cannot say what to install.
func TestUpdateIsAskedOfTheUpdater(t *testing.T) {
	s, _, _ := testServer(t)
	if r := s.Handle(Request{Op: "update"}); r.OK {
		t.Error("dev mode has nothing to update")
	}
	f := &fakeUpdater{}
	s.Updater = f
	if r := s.Handle(Request{Op: "updateStatus"}); !r.OK || r.Update.Percent != 7 || r.Version == "" || f.started != 0 {
		t.Errorf("%+v, started %d", r, f.started)
	}
	if r := s.Handle(Request{Op: "update"}); !r.OK || f.started != 1 {
		t.Errorf("%+v, started %d", r, f.started)
	}
}
