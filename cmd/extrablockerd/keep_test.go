//go:build unix

package main

// Runs the real service in dev mode, kept running as on Windows. The test program plays
// both parts: started with playVar set it is the one that keeps the service, or the service.

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"extrablocker/resolver"
)

const (
	playVar  = "EXTRABLOCKERD_TEST_PLAY"
	crashVar = "EXTRABLOCKERD_TEST_CRASH" // the service that finds this file takes it away and crashes
)

func TestMain(m *testing.M) {
	switch os.Getenv(playVar) {
	case "keeper":
		os.Setenv(playVar, "service")
		keepWait = 300 * time.Millisecond
		if err := keep(os.Args[1], os.Args[2:]...); err != nil {
			fmt.Println(err)
			os.Exit(3)
		}
	case "service":
		if crash := os.Getenv(crashVar); crash != "" {
			go func() {
				for os.Remove(crash) != nil {
					time.Sleep(20 * time.Millisecond)
				}
				panic("a crash on purpose")
			}()
		}
		main()
	default:
		os.Exit(m.Run())
	}
}

type kept struct {
	t    *testing.T
	cmd  *exec.Cmd
	addr string
	log  string
	done chan error
}

func startKept(t *testing.T, env ...string) *kept {
	t.Helper()
	// A short folder: unix socket paths are limited to about 100 bytes.
	dir, err := os.MkdirTemp("/tmp", "eb-keep-")
	if err != nil {
		t.Fatal(err)
	}
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	pc.Close()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	k := &kept{t: t, addr: pc.LocalAddr().String(), log: filepath.Join(dir, "log"), done: make(chan error, 1)}
	k.cmd = exec.Command(self, k.log, "--dev", dir, "--listen", k.addr, "--upstream", "127.0.0.1:9")
	k.cmd.Env = append(append(os.Environ(), playVar+"=keeper"), env...)
	k.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // so that the cleanup reaches both
	if err := k.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { k.done <- k.cmd.Wait() }()
	t.Cleanup(func() {
		_ = syscall.Kill(-k.cmd.Process.Pid, syscall.SIGKILL)
		_ = os.RemoveAll(dir)
	})
	return k
}

func (k *kept) logged() string {
	data, _ := os.ReadFile(k.log)
	return string(data)
}

func (k *kept) answers() bool { return resolver.Health(k.addr, 200*time.Millisecond) == nil }

// up is a service that has started all the way. It answers DNS before that.
func (k *kept) up() bool { return k.answers() && strings.Contains(k.logged(), "serving on") }

// service is the process id of the service that runs now.
func (k *kept) service() int {
	k.t.Helper()
	out, err := exec.Command("pgrep", "-P", strconv.Itoa(k.cmd.Process.Pid)).Output()
	pid, perr := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil || perr != nil {
		k.t.Fatalf("which one is the service: %v, %q", err, out)
	}
	return pid
}

func (k *kept) wait(what string, ok func() bool) {
	k.t.Helper()
	for end := time.Now().Add(15 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			k.t.Fatalf("%s: not within 15 seconds\n%s", what, k.logged())
		}
	}
}

func TestServiceIsStartedAgainAfterACrash(t *testing.T) {
	crash := filepath.Join(t.TempDir(), "crash")
	k := startKept(t, crashVar+"="+crash)
	k.wait("the service is up", k.up)
	if err := os.WriteFile(crash, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	k.wait("the trace of the crash is in the log", func() bool {
		return strings.Contains(k.logged(), "a crash on purpose") && strings.Contains(k.logged(), "the service has ended: exit status 2")
	})
	k.wait("the next service answers", func() bool { return strings.Count(k.logged(), "serving on") == 2 && k.answers() })
}

// Windows can tell it to stop when somebody logs off, and then it does so in order.
func TestServiceIsStartedAgainAfterAStop(t *testing.T) {
	k := startKept(t)
	k.wait("the service is up", k.up)
	if err := syscall.Kill(k.service(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	k.wait("the service stops in order", func() bool { return strings.Contains(k.logged(), "stopped") })
	k.wait("the next service answers", func() bool { return strings.Count(k.logged(), "serving on") == 2 && k.answers() })
}

// Otherwise it would go on after `extrablocker stop`, with nobody to start it again.
func TestServiceEndsWithItsKeeper(t *testing.T) {
	k := startKept(t)
	k.wait("the service is up", k.up)
	if err := k.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	<-k.done
	k.wait("the service ends", func() bool { return !k.answers() })
	time.Sleep(2 * time.Second)
	if k.answers() || strings.Count(k.logged(), "serving on") != 1 {
		t.Errorf("the service was started again\n%s", k.logged())
	}
	if strings.Contains(k.logged(), "stopping") {
		t.Errorf("it must end as if it were killed\n%s", k.logged())
	}
}

func TestTheLogStartsOver(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log")
	for _, c := range []struct{ size, want int64 }{{100, 105}, {5<<20 + 1, 5}} {
		if err := os.WriteFile(path, make([]byte, c.size), 0o644); err != nil {
			t.Fatal(err)
		}
		f, err := openLog(path)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprint(f, "line\n")
		f.Close()
		if info, err := os.Stat(path); err != nil || info.Size() != c.want {
			t.Errorf("%d bytes became %v: %v", c.size, info.Size(), err)
		}
	}
}
