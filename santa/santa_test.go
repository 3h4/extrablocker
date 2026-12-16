package santa

import (
	"errors"
	"io/fs"
	"runtime"
	"testing"
	"time"

	"extrablocker/core"
)

func TestStatus(t *testing.T) {
	old := Stat
	defer func() { Stat = old }()
	Stat = func(string) (fs.FileInfo, error) { return nil, fs.ErrNotExist }
	if got := Status(nil); got != Missing {
		t.Fatalf("no santactl: %s", got)
	}
	Stat = func(string) (fs.FileInfo, error) { return nil, nil }
	for out, want := range map[string]string{
		`{"daemon":{"driver_connected":true,"mode":"Monitor","log_type":"file"},"database":{"binary_rules":0}}`: Running,
		`{"daemon":{"mode":"null"}}`:                                Running,
		"warning: something\n{\"daemon\":{\"mode\":\"Monitor\"}}\n": Running,
		`{"database":{}}`:                                           Waiting,
		"An error occurred communicating with the Santa daemon. Check to make sure it is running.": Waiting,
		"": Waiting,
	} {
		run := func(time.Duration, string, ...string) (string, error) { return out, nil }
		if got := Status(run); got != want {
			t.Errorf("%q: %s, want %s", out, got, want)
		}
	}
	fails := func(time.Duration, string, ...string) (string, error) {
		return `{"daemon":{"mode":"Monitor"}}`, errors.New("exit status 1")
	}
	if got := Status(fails); got != Waiting {
		t.Fatalf("a failing santactl counts as %s", got)
	}
}

// What `santactl rule --check` prints, from SNTRule.mm in Santa 2026.11.
func TestCheck(t *testing.T) {
	for out, want := range map[string]Found{
		"No matching rule exists\n":     None,
		"Blocked (SigningID)\n":         Block,
		"Blocked (TeamID)\n":            Block,
		"Blocked (SigningID, Silent)\n": Other,
		"Blocked (TeamID, Static)\n":    Other,
		"Allowed (SigningID)\n":         Other,
		"CEL (SigningID)\n":             Other,
	} {
		run := func(time.Duration, string, ...string) (string, error) { return out, nil }
		if got, err := Check(run, "teamid X"); got != want || err != nil {
			t.Errorf("%q: %v %v, want %v", out, got, err, want)
		}
	}
	for _, out := range []string{"", "An error occurred\nmore"} {
		run := func(time.Duration, string, ...string) (string, error) {
			if out == "" {
				return "", nil
			}
			return out, errors.New("exit status 1")
		}
		if _, err := Check(run, "teamid X"); err == nil || out != "" && err.Error() != "An error occurred" {
			t.Errorf("%q: %v", out, err)
		}
	}
}

func TestRule(t *testing.T) {
	for _, c := range []struct {
		app  core.AppRule
		want string
	}{
		{core.AppRule{Kind: core.KindSigningID, TeamID: "RP2S87B72W", BundleID: "eu.exelban.Stats"}, "signingid RP2S87B72W:eu.exelban.Stats"},
		{core.AppRule{Kind: core.KindTeamID, TeamID: "EQHXZ8M8AV"}, "teamid EQHXZ8M8AV"},
		{core.AppRule{Kind: core.KindPlatform, BundleID: "com.apple.Music"}, "signingid platform:com.apple.Music"},
		{core.AppRule{Kind: core.KindPlatform, BundleID: "com.apple.Terminal"}, ""},
		{core.AppRule{Kind: core.KindSigningID, BundleID: "no.team"}, ""},
		{core.AppRule{Kind: core.KindTeamID}, ""},
		{core.AppRule{Kind: core.KindPath, Path: "/Applications/CrossOver.app"}, ""},
		{core.AppRule{Kind: core.KindUnsigned, Path: "/x"}, ""},
	} {
		if got, ok := Rule(c.app); got != c.want || ok != (c.want != "") {
			t.Errorf("%+v: %q", c.app, got)
		}
	}
}

func TestExecGivesUp(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no sleep")
	}
	start := time.Now()
	if _, err := Exec(200*time.Millisecond, "/bin/sleep", "5"); err == nil {
		t.Fatal("no error after the time limit")
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("did not give up in time")
	}
}
