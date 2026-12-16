package service

import (
	"errors"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"extrablocker/core"
	"extrablocker/resolver"
	"extrablocker/sysdns"
)

// recorder is a switcher that only writes down what it was asked to do.
type recorder struct {
	mu    sync.Mutex
	calls []string
}

func (r *recorder) add(s string) { r.mu.Lock(); r.calls = append(r.calls, s); r.mu.Unlock() }
func (r *recorder) log() string  { r.mu.Lock(); defer r.mu.Unlock(); return strings.Join(r.calls, ",") }
func (r *recorder) Point(local []string) (int, error) {
	r.add("point " + strings.Join(local, " "))
	return 1, nil
}
func (r *recorder) Restore(reset bool) (sysdns.Report, error) {
	r.add("restore")
	return sysdns.Report{Restored: 1}, nil
}
func (r *recorder) Pointing() (int, int, error) { return 1, 1, nil }
func (r *recorder) NetworkDNS() []string        { return nil }
func (r *recorder) FlushCaches()                { r.add("flush") }

func pol() core.Policy {
	p := core.EnsureDNSList(core.Policy{Version: 1, Lists: []core.List{core.NewList("list-1", "A", "#000000")}})
	p.Lists[0].Blocks = []string{"youtube.com"}
	p.Normalize()
	return p
}

func TestEnginePointsOnlyAfterTheHealthQuery(t *testing.T) {
	rec := &recorder{}
	e := newEngine(resolver.Config{Listen: []string{"127.0.0.1:0"}, Upstreams: []string{"127.0.0.1:9"}}, rec, true)
	e.Local = func(bound []string) []string { return []string{"127.0.0.1"} }
	e.Start(pol())
	defer e.Resolver.Close()
	if got := rec.log(); !strings.HasPrefix(got, "point 127.0.0.1") {
		t.Fatalf("a healthy resolver must be pointed at: %s", got)
	}
	st := e.Status()
	if !st.ResolverAnswering || st.ServicesLine != "1 of 1" || st.Engine != "go" || len(st.Problems) != 0 {
		t.Errorf("status: %+v", st)
	}
	if err := e.Apply(pol()); err != nil || !strings.Contains(rec.log(), "flush") {
		t.Errorf("applying must empty the system's cache: %v %s", err, rec.log())
	}
	e.Stop()
	if got := rec.log(); !strings.Contains(got, "restore") {
		t.Errorf("stopping must give DNS back: %s", got)
	}
}

func TestEngineNeverPointsAtAResolverThatCannotListen(t *testing.T) {
	// Someone else (dnsmasq, for example) holds the address.
	busy, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := busy.LocalAddr().String()
	rec := &recorder{}
	e := newEngine(resolver.Config{Listen: []string{addr}, Upstreams: []string{"127.0.0.1:9"}}, rec, true)
	e.Local = func([]string) []string { return []string{"127.0.0.1"} }
	e.Start(pol())
	if strings.Contains(rec.log(), "point") {
		t.Fatalf("pointed at a resolver that is not running: %s", rec.log())
	}
	st := e.Status()
	if st.ResolverAnswering || len(st.Problems) == 0 || !strings.Contains(st.Problems[0], "could not start") {
		t.Errorf("the problem must be visible: %+v", st)
	}
	// The address becomes free: the next minute's tick starts it and points.
	busy.Close()
	e.Tick(pol())
	defer e.Resolver.Close()
	if !strings.Contains(rec.log(), "point") {
		t.Errorf("the tick must start the resolver and point: %s", rec.log())
	}
}

// slowRestore is a switcher that is still giving the DNS back when the minute's tick comes.
type slowRestore struct {
	recorder
	began, finish chan struct{}
}

func (s *slowRestore) Restore(reset bool) (sysdns.Report, error) {
	close(s.began)
	<-s.finish
	return s.recorder.Restore(reset)
}

func TestNothingIsPointedHereWhileStopping(t *testing.T) {
	sw := &slowRestore{began: make(chan struct{}), finish: make(chan struct{})}
	e := newEngine(resolver.Config{Listen: []string{"127.0.0.1:0"}, Upstreams: []string{"127.0.0.1:9"}}, sw, true)
	e.Local = func([]string) []string { return []string{"127.0.0.1"} }
	e.Start(pol())
	stopped := make(chan struct{})
	go func() { e.Stop(); close(stopped) }()
	<-sw.began
	e.Tick(pol())
	close(sw.finish)
	<-stopped
	e.Tick(pol())
	if log := sw.log(); strings.Count(log, "point") != 1 {
		t.Errorf("the computer would be left without DNS: %s", log)
	}
}

func TestDevModeLeavesTheSystemAlone(t *testing.T) {
	rec := &recorder{}
	e := newEngine(resolver.Config{Listen: []string{"127.0.0.1:0"}, Upstreams: []string{"127.0.0.1:9"}}, rec, false)
	e.Start(pol())
	e.Tick(pol())
	e.Stop()
	if got := rec.log(); strings.Contains(got, "point") || strings.Contains(got, "restore") {
		t.Errorf("dev mode must not touch system DNS: %s", got)
	}
}

func TestConfigDefaults(t *testing.T) {
	c, err := LoadConfig(PathsUnder(t.TempDir()).Config)
	if err != nil || len(c.Resolver.Upstreams) == 0 || c.Resolver.Listen[0] != "127.0.0.1:53" {
		t.Fatalf("defaults: %+v %v", c, err)
	}
}

// failing is a runner where every command fails, like a broken installation.
type failing struct{ ran []string }

func (f *failing) Run(_ time.Duration, name string, args ...string) (string, error) {
	if len(args) == 0 || args[0] != "print" { // launchctl print only asks
		f.ran = append(f.ran, name+" "+strings.Join(args, " "))
	}
	return "", errors.New("failed")
}

func TestRecoverGivesDNSBackWhateverElseFails(t *testing.T) {
	for _, goos := range []string{"darwin", "linux", "windows"} {
		rec := &recorder{}
		run := &failing{}
		out, err := Recover(goos, run, rec)
		if err != nil {
			t.Errorf("%s: %v", goos, err)
		}
		if got := rec.log(); got != "restore,flush" {
			t.Errorf("%s: DNS must be given back and the cache emptied, got %q", goos, got)
		}
		if text := out.Text(); !strings.Contains(text, "Gave the DNS back to 1 network service.") {
			t.Errorf("%s: report:\n%s", goos, text)
		}
		if len(run.ran) == 0 || !(strings.Contains(run.ran[0], "bootout") || strings.Contains(run.ran[0], "systemctl stop") || strings.Contains(run.ran[0], "schtasks")) {
			t.Errorf("%s: the service is stopped first: %v", goos, run.ran)
		}
	}
}

// slowStop is a launchd whose service goes on stopping after bootout has returned.
type slowStop struct {
	rec  *recorder
	left int // how many more times launchd is asked before it is gone
}

func (s *slowStop) Run(_ time.Duration, _ string, args ...string) (string, error) {
	if len(args) == 0 || s.left == 0 {
		return "", errors.New("launchctl: exit status 3: No such process")
	}
	switch args[0] {
	case "bootout":
		s.left--
		if !strings.Contains(s.rec.log(), "bootout") {
			s.rec.add("bootout")
		}
		return "", errors.New("launchctl: exit status 36: Boot-out failed: 36: Operation now in progress")
	case "print":
		return "", nil
	}
	return "", errors.New("failed")
}

// lateSwitcher finds one more network service pointing here the second time it is asked.
type lateSwitcher struct {
	recorder
	reports []sysdns.Report
}

func (l *lateSwitcher) Restore(reset bool) (sysdns.Report, error) {
	_, _ = l.recorder.Restore(reset)
	r := l.reports[0]
	l.reports = l.reports[1:]
	return r, nil
}

func TestStopLooksAgainWhenTheServiceIsGone(t *testing.T) {
	sw := &lateSwitcher{reports: []sysdns.Report{{Restored: 8}, {Reset: []string{"Wi-Fi"}}}}
	out, err := Recover("darwin", &slowStop{rec: &sw.recorder, left: 3}, sw)
	if err != nil {
		t.Fatal(err)
	}
	if got := sw.log(); got != "bootout,restore,flush,restore" {
		t.Errorf("the DNS must come back before the wait, and be looked at after it: %s", got)
	}
	const first, again = "Gave the DNS back to 8 network services.\nStopped the service.\n", "Set automatic DNS on Wi-Fi (there were no saved settings).\n"
	if text := out.Text(); !strings.HasPrefix(text, first+again) {
		t.Errorf("report:\n%s", text)
	}
	// The second look only says what it found.
	sw = &lateSwitcher{reports: []sysdns.Report{{Restored: 8}, {}}}
	out, _ = Recover("darwin", &slowStop{rec: &sw.recorder, left: 1}, sw)
	if text := out.Text(); !strings.HasPrefix(text, first) || strings.Contains(text, "no longer goes") {
		t.Errorf("report:\n%s", text)
	}
}

func TestGivesUpOnAJobThatNeverStops(t *testing.T) {
	run := &slowStop{rec: &recorder{}, left: 1 << 30}
	if err := StopLaunchd(run, "x", 300*time.Millisecond); err == nil {
		t.Error("the job is still there")
	}
}

// launchd has nothing to stop at a first installation, which must not wait.
func TestNothingToStop(t *testing.T) {
	began := time.Now()
	if err := StopLaunchd(&slowStop{rec: &recorder{}}, "x", time.Minute); err != nil || time.Since(began) > 150*time.Millisecond {
		t.Errorf("%v after %v", err, time.Since(began))
	}
}

func TestOnlyARealServiceOnAMacClosesApps(t *testing.T) {
	p := PathsUnder(t.TempDir())
	c := DefaultConfig()
	for _, x := range []struct {
		goos   string
		manage bool
		closes bool
	}{{"darwin", true, true}, {"darwin", false, false}, {"linux", true, false}, {"windows", true, false}} {
		if e := NewEngine(c, p, x.goos, x.manage); (e.Apps != nil) != x.closes {
			t.Errorf("%s manage=%v: closes apps %v", x.goos, x.manage, e.Apps != nil)
		}
	}
}
