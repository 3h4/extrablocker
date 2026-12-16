package protect

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeNft is a pretend Linux whose systemctl loads the rules.
type fakeNft struct {
	calls            []string
	loaded, fails    bool // fails: systemd cannot start the unit
	nothing, dead    bool // the unit loads nothing, or its rules stop the system's DNS
	pointing, silent bool
}

func (f *fakeNft) Run(_ time.Duration, name string, args ...string) (string, error) {
	call := name + " " + strings.Join(args, " ")
	f.calls = append(f.calls, call)
	switch call {
	case "systemctl restart " + linuxUnit:
		if f.fails {
			return "Job failed", errors.New("exit status 1")
		}
		f.loaded = !f.nothing
	case "nft delete table inet extrablocker", "systemctl disable --now " + linuxUnit:
		f.loaded = false
	case "nft list table inet extrablocker":
		if !f.loaded {
			return "", errors.New("exit status 1")
		}
		return "tcp dport 853 reject", nil
	}
	return "", nil
}

func (f *fakeNft) install(t *testing.T) (*nftInstall, *strings.Builder) {
	var out strings.Builder
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(root+linuxDaemon), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(root+linuxDaemon, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	return &nftInstall{Out: &out, Root: root, Run: f,
		Healthy: func() error { return nil },
		Ask:     func(string) (int, int, error) { return 3, 1, nil },
		Pointing: func() (int, int, error) {
			if f.pointing {
				return 1, 1, nil
			}
			return 0, 1, nil
		},
		AsPerson: func() (string, error) {
			if f.silent || f.loaded && f.dead {
				return "refused", errors.New("exit status 1")
			}
			return "", nil
		}}, &out
}

func TestLinuxFirewallInstall(t *testing.T) {
	_, files, folder := LinuxFirewallFiles()
	for name, c := range map[string]struct {
		f    fakeNft
		want string // in the error, empty when it works
	}{
		"works":                      {fakeNft{pointing: true}, ""},
		"the service is not on":      {fakeNft{}, "0 of 1"},
		"no DNS before":              {fakeNft{pointing: true, silent: true}, "nothing was changed"},
		"systemd refuses":            {fakeNft{pointing: true, fails: true}, "rules are gone"},
		"nothing is loaded":          {fakeNft{pointing: true, nothing: true}, "rules are gone"},
		"the rules stop all the DNS": {fakeNft{pointing: true, dead: true}, "rules are gone"},
	} {
		f := c.f
		in, out := f.install(t)
		err := in.Install()
		if (err == nil) != (c.want == "") || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v\n%s", name, err, out)
		}
		if f.loaded != (c.want == "") {
			t.Errorf("%s: loaded is %v", name, f.loaded)
		}
		for _, p := range append(files, folder) {
			if _, err := os.Stat(in.Root + p); (err == nil) != (c.want == "") {
				t.Errorf("%s: %s is wrong: %v", name, p, err)
			}
		}
	}
}

// The service redirects DNS before the rules, and the packet keeps its interface.
// Without these lines the system's own DNS stops.
func TestLinuxRulesLetRedirectedDNSThrough(t *testing.T) {
	var rules string
	for _, s := range linuxFirewall().Steps {
		if s.Path == linuxNftPath {
			rules = s.Content
		}
	}
	for _, l := range []string{"ip daddr 127.0.0.0/8 accept", "ip6 daddr ::1 accept"} {
		if i := strings.Index(rules, l); i < 0 || i > strings.Index(rules, "reject") {
			t.Errorf("%q must come before anything is refused", l)
		}
	}
}

func TestAskServers(t *testing.T) {
	servers := nameservers("# x\nnameserver 127.0.0.53\nsearch lan\nnameserver ::1\n")
	if strings.Join(servers, " ") != "127.0.0.53:53 [::1]:53" {
		t.Fatal(servers)
	}
	reply := func(codes ...int) error {
		return askServers(servers, func(string) (int, int, error) {
			c := codes[0]
			codes = codes[1:]
			return c, 1, nil
		})
	}
	if reply(2, 3) != nil || reply(0) != nil || reply(2, 5) == nil || askServers(nil, nil) == nil {
		t.Error("one server that answers is enough, and none is an error")
	}
}
