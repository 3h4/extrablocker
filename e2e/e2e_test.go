// Package e2e runs the real programs together, as an ordinary user, without touching
// the computer: extrablockerd in dev mode (its own folder, the resolver on a high port,
// system DNS untouched), the extrablocker command against it, and dig as an independent
// DNS client. Skipped with -short.
package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"extrablocker/core"
	"extrablocker/resolver"
)

func build(t *testing.T, dir, pkg, name string) string {
	t.Helper()
	out := filepath.Join(dir, name)
	cmd := exec.Command("go", "build", "-o", out, pkg)
	cmd.Dir = ".."
	if res, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build %s: %v\n%s", pkg, err, res)
	}
	return out
}

func freePort(t *testing.T) int {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	return pc.LocalAddr().(*net.UDPAddr).Port
}

// upstream answers every name with 192.0.2.1, like a public resolver would.
func upstream(t *testing.T) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		buf := make([]byte, 65535)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			q, err := resolver.ParseQuestion(buf[:n])
			if err != nil {
				continue
			}
			_, _ = pc.WriteTo(resolver.Reply(buf[:n], q, 0, []byte{192, 0, 2, 1}), from)
		}
	}()
	t.Cleanup(func() { pc.Close() })
	return pc.LocalAddr().String()
}

type env struct {
	t      *testing.T
	cli    string
	dir    string
	socket string
	dns    string
}

func (e env) run(args ...string) (string, int) {
	cmd := exec.Command(e.cli, args...)
	cmd.Env = append(os.Environ(), "EXTRABLOCKER_SOCKET="+e.socket, "EXTRABLOCKER_DEV_DIR="+e.dir, "NO_COLOR=1", "EXTRABLOCKER_POLICY=", "EXTRABLOCKER_LANG=sv")
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		e.t.Fatalf("%v: %v", args, err)
	}
	return string(out), code
}

// lookup asks the resolver with dig when there is one, otherwise with Go.
func (e env) lookup(name string) string {
	host, port, _ := net.SplitHostPort(e.dns)
	if _, err := os.Stat("/usr/bin/dig"); err == nil {
		out, _ := exec.Command("/usr/bin/dig", "+time=2", "+tries=1", "@"+host, "-p", port, name, "A").CombinedOutput()
		switch {
		case strings.Contains(string(out), "status: NXDOMAIN"):
			return "NXDOMAIN"
		case strings.Contains(string(out), "status: NOERROR"):
			return "NOERROR"
		}
		return "?" + string(out)
	}
	c, err := net.Dial("udp", e.dns)
	if err != nil {
		return "?" + err.Error()
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(2 * time.Second))
	_, _ = c.Write(resolver.BuildQuery(9, name, 1))
	buf := make([]byte, 1500)
	n, err := c.Read(buf)
	if err != nil || n < 4 {
		return "?no reply"
	}
	if buf[3]&0x0f == 3 {
		return "NXDOMAIN"
	}
	return "NOERROR"
}

func TestProgramsTogether(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	bin := t.TempDir()
	cli := build(t, bin, "./cmd/extrablocker", "extrablocker")
	daemon := build(t, bin, "./cmd/extrablockerd", "extrablockerd")
	// A short folder: unix socket paths are limited to about 100 bytes.
	dir, err := os.MkdirTemp("/tmp", "eb-e2e-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)

	start := core.Policy{Version: 1, Lists: []core.List{core.NewList("list-1", "Distractions", "#D23A2A")}}
	start.Lists[0].Blocks = []string{"youtube.com", "*.se"}
	start.Lists[0].Exceptions = []string{"smhi.se"}
	start = core.EnsureDNSList(start)
	start.Normalize()
	data, _ := json.MarshalIndent(start, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "policy.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}

	addr, dns := fmt.Sprintf("127.0.0.1:%d", freePort(t)), upstream(t)
	e := env{t: t, cli: cli, dir: dir, socket: filepath.Join(dir, "extrablocker.sock"), dns: addr}
	var svc *exec.Cmd
	var log bytes.Buffer
	stopped := true
	startService := func() {
		t.Helper()
		svc = exec.Command(daemon, "run", "--dev", dir, "--listen", addr, "--upstream", dns)
		svc.Stdout, svc.Stderr = &log, &log
		if err := svc.Start(); err != nil {
			t.Fatal(err)
		}
		stopped = false
		for i := 0; i < 50; i++ {
			if _, err := os.Stat(e.socket); err == nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	defer func() {
		if !stopped {
			_ = svc.Process.Kill()
		}
	}()
	startService()

	out, code := e.run("status")
	if code != 0 || !strings.Contains(out, "Provläge") || !strings.Contains(out, addr) {
		t.Fatalf("status (%d):\n%s\n%s", code, out, log.String())
	}
	expect := func(name, want string) {
		t.Helper()
		if got := e.lookup(name); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	expect("www.youtube.com", "NXDOMAIN")
	expect("aftonbladet.se", "NXDOMAIN")
	expect("www.smhi.se", "NOERROR")
	expect("example.com", "NOERROR")
	expect("dns.google", "NXDOMAIN") // the DNS services list
	expect(resolver.HealthName, "NOERROR")

	// Adding is free and takes effect at once.
	if out, code := e.run("add", "twitch.tv", "--list", "Distractions"); code != 0 {
		t.Fatalf("add: %d %s", code, out)
	}
	expect("www.twitch.tv", "NXDOMAIN")

	// Loosening needs the padlock: refused with exit code 2, and nothing changes.
	if out, code := e.run("remove", "twitch.tv", "--list", "Distractions"); code != 2 || !strings.Contains(out, "Låst") {
		t.Fatalf("remove while locked must be refused: %d %s", code, out)
	}
	if out, code := e.run("except", "svt.se", "--list", "Distractions"); code != 2 {
		t.Fatalf("an exception while locked must be refused: %d %s", code, out)
	}
	expect("www.twitch.tv", "NXDOMAIN")
	expect("svt.se", "NXDOMAIN")

	// An unlock file the service trusts (here: the person's own, since it is dev mode).
	if out, code := e.run("unlock"); code != 0 {
		t.Fatalf("unlock: %d %s", code, out)
	}
	if out, code := e.run("remove", "twitch.tv", "--list", "Distractions"); code != 0 {
		t.Fatalf("remove while unlocked: %d %s", code, out)
	}
	if out, code := e.run("except", "svt.se", "--list", "Distractions"); code != 0 {
		t.Fatalf("exception while unlocked: %d %s", code, out)
	}
	expect("www.twitch.tv", "NOERROR")
	expect("svt.se", "NOERROR")
	if out, code := e.run("lock"); code != 0 {
		t.Fatalf("lock: %d %s", code, out)
	}
	if out, code := e.run("remove", "youtube.com", "--list", "Distractions"); code != 2 {
		t.Fatalf("locked again: %d %s", code, out)
	}

	// An unlock file the service must not trust: writable by others.
	until := time.Now().Add(10 * time.Minute).UTC().Format(time.RFC3339)
	unlock := filepath.Join(dir, "unlocked-until")
	_ = os.WriteFile(unlock, []byte(`{"until":"`+until+`"}`), 0o666)
	_ = os.Chmod(unlock, 0o666)
	if out, code := e.run("remove", "youtube.com", "--list", "Distractions"); code != 2 {
		t.Fatalf("a world-writable unlock file must not count: %d %s", code, out)
	}
	_ = os.Remove(unlock)

	// The why command and the text format see the service's policy.
	if out, _ := e.run("why", "www.youtube.com"); !strings.Contains(out, "youtube.com") {
		t.Errorf("why:\n%s", out)
	}
	if out, _ := e.run("text"); !strings.Contains(out, "svt.se") {
		t.Errorf("text:\n%s", out)
	}
	out, _ = e.run("status")
	if !strings.Contains(out, "blockerade sedan tjänsten startade") {
		t.Errorf("status lacks the resolver's numbers:\n%s", out)
	}

	// Stopping: the socket goes away and the service exits cleanly.
	stopService := func() {
		t.Helper()
		_ = svc.Process.Signal(syscall.SIGTERM)
		done := make(chan error, 1)
		go func() { done <- svc.Wait() }()
		select {
		case err := <-done:
			stopped = true
			if err != nil {
				t.Errorf("exit: %v\n%s", err, log.String())
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the service did not stop")
		}
		if _, err := os.Stat(e.socket); !os.IsNotExist(err) {
			t.Error("the socket must be removed")
		}
	}
	stopService()

	// A damaged file does not open everything: the lists as they were last are used.
	if err := os.WriteFile(filepath.Join(dir, "policy.json"), data[:len(data)/2], 0o644); err != nil {
		t.Fatal(err)
	}
	startService()
	expect("www.youtube.com", "NXDOMAIN")
	expect("www.twitch.tv", "NOERROR") // removed above
	if out, code := e.run("status"); code != 0 || !strings.Contains(out, "The stored lists cannot be read") {
		t.Errorf("status with a damaged file (%d):\n%s", code, out)
	}
	stopService()
	if !strings.Contains(log.String(), "system DNS untouched") {
		t.Errorf("log:\n%s", log.String())
	}
}

// On Windows the installer has a window of its own, which closes with the program. With
// --pause it stays until enter, however the installation went.
func TestInstallerWaitsForEnter(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	bin := t.TempDir()
	cli := build(t, bin, "./cmd/extrablocker", "extrablocker")
	build(t, bin, "./cmd/extrablockerd", "extrablockerd")
	const prompt = "Tryck enter för att stänga fönstret."
	for _, c := range []struct {
		what, answer, says string
		code               int
		args               []string
	}{
		{"an error", "", "Fel:", 1, []string{"--from", t.TempDir()}},
		{"no", "n\n", "Avbröt. Inget ändrades.", 0, []string{"--from", bin, "--root", t.TempDir()}},
		{"done", "", "Klart i provmappen", 0, []string{"--from", bin, "--root", t.TempDir(), "--yes"}},
	} {
		cmd := exec.Command(cli, append([]string{"install", "--pause"}, c.args...)...)
		cmd.Env = append(os.Environ(), "NO_COLOR=1", "EXTRABLOCKER_LANG=sv")
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		cmd.Stderr = cmd.Stdout
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		_, _ = in.Write([]byte(c.answer))
		var text []byte
		for buf := make([]byte, 4096); !bytes.Contains(text, []byte(prompt)); {
			n, err := out.Read(buf)
			text = append(text, buf[:n]...)
			if err != nil {
				break // ended, which the next step finds
			}
		}
		if before, _, ok := strings.Cut(string(text), prompt); !ok || !strings.Contains(before, c.says) {
			t.Errorf("%s: %q must come before the question\n%s", c.what, c.says, text)
		}
		ended := make(chan struct{})
		go func() { _, _ = out.Read(make([]byte, 1)); close(ended) }()
		select {
		case <-ended:
			t.Errorf("%s: it did not wait\n%s", c.what, text)
		case <-time.After(300 * time.Millisecond):
		}
		_, _ = in.Write([]byte("\n"))
		select {
		case <-ended:
		case <-time.After(10 * time.Second):
			_ = cmd.Process.Kill()
			t.Fatalf("%s: enter did not end it", c.what)
		}
		_ = cmd.Wait()
		if got := cmd.ProcessState.ExitCode(); got != c.code {
			t.Errorf("%s: exit code %d, want %d", c.what, got, c.code)
		}
	}
}

// The real export through the real service: every answer must match core.Evaluate at
// the time it was asked. Skips without the export.
func TestRealExportThroughTheService(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	raw, err := os.ReadFile(filepath.Join("..", "..", "Block Lists - common.ctbbl"))
	if err != nil {
		t.Skip("no export")
	}
	pol, _, err := core.ImportColdTurkey(raw)
	if err != nil {
		t.Fatal(err)
	}
	pol = core.EnsureDNSList(pol)
	pol.Normalize()
	bin := t.TempDir()
	daemon := build(t, bin, "./cmd/extrablockerd", "extrablockerd")
	dir, _ := os.MkdirTemp("/tmp", "eb-e2e-")
	defer os.RemoveAll(dir)
	data, _ := json.Marshal(pol)
	_ = os.WriteFile(filepath.Join(dir, "policy.json"), data, 0o644)
	addr := fmt.Sprintf("127.0.0.1:%d", freePort(t))
	svc := exec.Command(daemon, "run", "--dev", dir, "--listen", addr, "--upstream", upstream(t))
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = svc.Process.Kill(); _ = svc.Wait() }()
	for i := 0; i < 50 && resolver.Health(addr, 200*time.Millisecond) != nil; i++ {
		time.Sleep(100 * time.Millisecond)
	}
	e := env{t: t, dns: addr}
	hosts := []string{"youtube.com", "www.youtube.com", "google.com", "accounts.google.com", "facebook.com",
		"smhi.se", "www.aftonbladet.se", "github.com", "claude.ai", "chatgpt.com", "reddit.com",
		"svt.se", "trafikverket.se", "sverigesradio.se", "mail.google.com", "dns.google", "cloudflare-dns.com", "apple.com",
		"www.netflix.com", "twitch.tv", "x.com", "news.ycombinator.com", "wikipedia.org", "sj.se"}
	mismatches := 0
	for _, h := range hosts {
		before := core.MinuteOfWeek(time.Now())
		got := e.lookup(h)
		after := core.MinuteOfWeek(time.Now())
		if before != after {
			continue // a minute boundary: the schedule may have switched
		}
		want := "NOERROR"
		if core.Evaluate(h, pol, before).Blocked() {
			want = "NXDOMAIN"
		}
		if got != want {
			mismatches++
			t.Errorf("%s: resolver %s, core %s", h, got, want)
		}
	}
	t.Logf("%d names checked at %s, %d mismatches", len(hosts), time.Now().Format("Mon 15:04"), mismatches)
}
