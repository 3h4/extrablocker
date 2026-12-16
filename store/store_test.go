package store

import (
	"os"
	"path/filepath"
	"testing"

	"extrablocker/core"
	"extrablocker/service"
)

// says is a service with the status it is given.
type says struct{ status service.Status }

func (says) Start(core.Policy)        {}
func (says) Apply(core.Policy) error  { return nil }
func (says) Tick(core.Policy)         {}
func (says) CloseApps(core.Policy)    {}
func (says) Stop()                    {}
func (s says) Status() service.Status { return s.status }

func statusOf(t *testing.T, st service.Status) Status {
	t.Helper()
	// A short folder: unix socket paths are limited to about 100 bytes.
	dir, err := os.MkdirTemp("/tmp", "eb-store-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	paths := service.PathsUnder(dir)
	ln, err := service.Listen(paths.Socket)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() { _ = service.NewServer(paths, says{st}).Serve(ln) }()
	return (&Service{Socket: filepath.Join(dir, "extrablocker.sock")}).Status()
}

func TestProtecting(t *testing.T) {
	for _, c := range []struct {
		what string
		st   service.Status
		want bool
	}{
		{"every network service points here", service.Status{ResolverAnswering: true, ServicesLine: "2 of 2"}, true},
		{"one does not", service.Status{ResolverAnswering: true, ServicesLine: "1 of 2"}, false},
		{"a Windows computer without a network", service.Status{ResolverAnswering: true, ServicesLine: "0 of 0"}, true},
		{"where the DNS points cannot be read", service.Status{ResolverAnswering: true, Problems: []string{"no"}}, false},
		{"the lists cannot be read", service.Status{ResolverAnswering: true, ServicesLine: "2 of 2", NothingBlocked: true}, false},
		{"the resolver does not answer", service.Status{ServicesLine: "2 of 2"}, false},
		{"without a network and a resolver", service.Status{ServicesLine: "0 of 0"}, false},
		{"dev mode", service.Status{ResolverAnswering: true, Engine: "go-dev", ServicesLine: "trial mode, the system's DNS is not changed"}, false},
	} {
		if got := statusOf(t, c.st); got.Protecting != c.want {
			t.Errorf("%s: protecting is %v, %+v", c.what, got.Protecting, got)
		}
	}
}
