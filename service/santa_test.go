package service

import (
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"extrablocker/core"
	"extrablocker/locale/lang"
	"extrablocker/santa"
)

// fakeSanta stands in for santactl and keeps rules as Santa does.
type fakeSanta struct {
	running bool
	refuse  bool              // rules are managed by someone else
	failAt  int               // the change that fails, counted from 1. 0: none.
	rules   map[string]string // "signingid X": what --check prints
	changes []string
	rec     *recorder
}

func (f *fakeSanta) Run(_ time.Duration, name string, args ...string) (string, error) {
	down := errors.New("exit status 1")
	if name != santa.Ctl {
		return "", errors.New("not santactl")
	}
	if !f.running {
		return "An error occurred communicating with the Santa daemon.", down
	}
	if args[0] == "status" {
		return `{"daemon":{"mode":"Monitor"}}`, nil
	}
	kind, id, what := strings.TrimPrefix(args[1], "--"), args[3], args[4]
	rule := kind + " " + id
	if what == "--check" {
		if s, ok := f.rules[rule]; ok {
			return s + "\n", nil
		}
		return "No matching rule exists\n", nil
	}
	f.changes = append(f.changes, what+" "+rule)
	if f.rec != nil {
		f.rec.add("santactl " + what)
	}
	if f.refuse || f.failAt == len(f.changes) {
		return "(SyncBaseURL/StaticRules is set, rules are managed centrally.)", down
	}
	if what == "--block" {
		f.rules[rule] = map[string]string{"signingid": "Blocked (SigningID)", "teamid": "Blocked (TeamID)"}[kind]
	} else {
		delete(f.rules, rule)
	}
	return "Added rule.", nil
}

// withSanta is a computer with Santa, and what the service does with it.
func withSanta(t *testing.T, f *fakeSanta) (*Santa, *bool) {
	t.Helper()
	installed, old := true, santa.Stat
	t.Cleanup(func() { santa.Stat = old })
	santa.Stat = func(string) (fs.FileInfo, error) {
		if installed {
			return nil, nil
		}
		return nil, fs.ErrNotExist
	}
	if f.rules == nil {
		f.rules = map[string]string{}
	}
	return &Santa{File: filepath.Join(t.TempDir(), "santa-rules.json"), Run: f.Run, AppleApps: appleApps}, &installed
}

func appleApps() map[string]bool { return map[string]bool{"com.apple.Safari": true} }

const (
	safari = "signingid platform:com.apple.Safari"
	stats  = "signingid RP2S87B72W:eu.exelban.Stats"
	google = "teamid EQHXZ8M8AV"
)

func appPolicy() core.Policy {
	p := core.EnsureDNSList(core.Policy{Version: 1, Lists: []core.List{core.NewList("list-1", "Kväll", "#000000")}})
	p.Lists[0].Apps = []core.AppRule{
		{Name: "Stats", Kind: core.KindSigningID, TeamID: "RP2S87B72W", BundleID: "eu.exelban.Stats"},
		{Name: "Google", Kind: core.KindTeamID, TeamID: "EQHXZ8M8AV"},
		{Name: "Safari", Kind: core.KindPlatform, BundleID: "com.apple.Safari"},
		{Name: "Spel", Kind: core.KindPath, Path: "/Applications/CrossOver.app/spel.exe"},
		{Name: "Skript", Kind: core.KindUnsigned, Path: "/Users/x/bin/skript"},
	}
	p.Normalize()
	return p
}

func noApps() core.Policy {
	p := appPolicy()
	p.Lists[0].Apps = nil
	return p
}

func recorded(s *Santa) string { return strings.Join(sortedRules(readRules(s.File)), "|") }

func want(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: got %q, want %q", what, got, want)
	}
}

const all = stats + "|" + safari + "|" + google

func TestSantaRules(t *testing.T) {
	p := appPolicy()
	// Never what a person needs to get the computer back, nor other parts of macOS,
	// which closing apps leaves alone too.
	for _, id := range []string{"com.apple.Terminal", "com.apple.systempreferences", "com.apple.loginwindow", "com.apple.finder", "com.apple.sudo"} {
		p.Lists[0].Apps = append(p.Lists[0].Apps, core.AppRule{Name: id, Kind: core.KindPlatform, BundleID: id})
	}
	p.Lists[0].Apps = append(p.Lists[0].Apps, core.AppRule{Name: "x", Kind: core.KindSigningID, TeamID: "T", BundleID: "se.extrablocker.app"})
	everything := func() map[string]bool {
		return map[string]bool{"com.apple.Safari": true, "com.apple.Terminal": true, "com.apple.finder": true, "com.apple.loginwindow": true}
	}
	want(t, "rules", strings.Join(sortedRules(SantaRules(p, 0, everything)), "|"), all)
	// Only while the list blocks.
	p.Lists[0].Schedule = []core.Period{{Days: []int{1}, Start: 60, End: 120}}
	want(t, "outside the schedule", strings.Join(sortedRules(SantaRules(p, 0, everything)), "|"), "")
}

func TestSantaFollowsTheLists(t *testing.T) {
	f := &fakeSanta{}
	s, _ := withSanta(t, f)
	now := time.Now()
	s.sync(appPolicy(), now)
	if len(f.changes) != 0 || recorded(s) != "" {
		t.Fatalf("rules for a Santa that is not approved: %v", f.changes)
	}
	f.running = true
	s.sync(appPolicy(), now)
	want(t, "recorded", recorded(s), all)
	if len(f.rules) != 3 || len(s.Left()) != 0 {
		t.Fatalf("rules %v, left %v", f.rules, s.Left())
	}
	f.changes = nil
	s.sync(appPolicy(), now)
	if len(f.changes) != 0 {
		t.Fatalf("nothing changed, but: %v", f.changes)
	}
	// A paused list is left out.
	p := appPolicy()
	p.Lists[0].PausedUntil = core.PausedForever
	s.sync(p, now)
	if len(f.rules) != 0 || recorded(s) != "" {
		t.Fatalf("rules %v, recorded %q", f.rules, recorded(s))
	}
}

func TestSantaRulesOfOthersAreLeftAlone(t *testing.T) {
	f := &fakeSanta{running: true, rules: map[string]string{safari: "Allowed (SigningID)", google: "Blocked (TeamID)"}}
	s, _ := withSanta(t, f)
	now := time.Now()
	s.sync(appPolicy(), now)
	want(t, "recorded", recorded(s), stats)
	want(t, "left", strings.Join(s.Left(), "|"), safari+"|"+google)
	s.sync(noApps(), now)
	if len(f.rules) != 2 || f.rules[safari] != "Allowed (SigningID)" || f.rules[google] != "Blocked (TeamID)" {
		t.Fatalf("rules after the list: %v", f.rules)
	}
	// One of ours that somebody changed is theirs from then on.
	s.sync(appPolicy(), now.Add(time.Hour))
	f.rules[stats] = "Allowed (SigningID)"
	s.sync(noApps(), now.Add(time.Hour))
	if f.rules[stats] != "Allowed (SigningID)" || recorded(s) != "" {
		t.Fatalf("rules %v, recorded %q", f.rules, recorded(s))
	}
}

func TestSantaInstalledAgain(t *testing.T) {
	f := &fakeSanta{running: true}
	s, installed := withSanta(t, f)
	now := time.Now()
	s.sync(appPolicy(), now)
	*installed = false
	s.sync(appPolicy(), now)
	want(t, "recorded without Santa", recorded(s), all)
	// Its rules may be there still, or be gone.
	delete(f.rules, safari)
	*installed = true
	s.sync(appPolicy(), now)
	if len(f.rules) != 3 || len(s.Left()) != 0 {
		t.Fatalf("rules %v, left %v", f.rules, s.Left())
	}
	s.sync(noApps(), now)
	if len(f.rules) != 0 {
		t.Fatalf("a rule was left behind: %v", f.rules)
	}
}

// An app must never stay blocked because the service was stopped or got no answer
// between adding its rule and hearing about it.
func TestSantaRulesAreRecordedFirst(t *testing.T) {
	f := &fakeSanta{running: true}
	s, _ := withSanta(t, f)
	run := s.Run
	s.Run = func(d time.Duration, name string, args ...string) (string, error) {
		out, err := run(d, name, args...)
		if slices.Contains(args, "--block") {
			if !readRules(s.File)[args[1][2:]+" "+args[3]] {
				t.Errorf("added without a record: %v", args)
			}
			return "", errors.New("santactl did not answer")
		}
		return out, err
	}
	s.sync(appPolicy(), time.Now())
	if len(f.rules) != 3 {
		t.Fatal(f.rules)
	}
	again := &Santa{File: s.File, Run: f.Run, AppleApps: appleApps} // the service started again
	again.sync(noApps(), time.Now())
	if len(f.rules) != 0 || recorded(again) != "" {
		t.Fatalf("left behind: %v", f.rules)
	}
}

func TestSantaThatSomeoneElseManages(t *testing.T) {
	f := &fakeSanta{running: true, refuse: true}
	s, _ := withSanta(t, f)
	now := time.Now()
	s.sync(appPolicy(), now)
	want(t, "left", strings.Join(s.Left(), "|"), all)
	tried := len(f.changes)
	s.sync(appPolicy(), now.Add(15*time.Second))
	if len(f.changes) != tried {
		t.Fatal("tried again at once")
	}
	s.sync(appPolicy(), now.Add(2*time.Minute))
	if len(f.changes) == tried {
		t.Fatal("never tried again")
	}
}

func TestStopLiftsTheAppRulesAfterDNS(t *testing.T) {
	rec := &recorder{}
	f := &fakeSanta{running: true, rec: rec, rules: map[string]string{google: "Blocked (TeamID)"}}
	s, _ := withSanta(t, f)
	old := santaRules
	santaRules = func(string) string { return s.File }
	defer func() { santaRules = old }()
	s.sync(appPolicy(), time.Now())
	rec.calls = nil
	out, err := Recover("darwin", f, rec)
	if err != nil {
		t.Fatal(err)
	}
	if text := out.Text(); !strings.Contains(text, "Removed Extra Blocker's app rules in Santa (2).") {
		t.Fatalf("report:\n%s", text)
	}
	if log := rec.log(); !strings.HasPrefix(log, "restore,flush,santactl --remove") {
		t.Fatalf("DNS first, then the apps: %s", log)
	}
	if recorded(s) != "" || len(f.rules) != 1 {
		t.Fatalf("recorded %q, rules %v", recorded(s), f.rules)
	}
}

func TestStopGivesUpOnASantaThatDoesNotAnswer(t *testing.T) {
	f := &fakeSanta{running: true}
	s, _ := withSanta(t, f)
	s.sync(appPolicy(), time.Now())
	f.changes, f.failAt = nil, 2
	key, args := liftSanta(s.File, f)
	if len(f.changes) != 2 {
		t.Fatalf("kept trying after a failure: %v", f.changes)
	}
	if msg := lang.T(key, args...); !strings.Contains(msg, "2 of 3 app rules are still there") {
		t.Fatalf("message: %s", msg)
	}
	if got := readRules(s.File); len(got) != 2 {
		t.Fatalf("the rules left must stay recorded, so the service can remove them later: %v", got)
	}
}
