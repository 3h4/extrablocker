package main

// Checks the App methods on the real Cold Turkey export, and runs the interface suite.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"extrablocker/core"
	"extrablocker/store"
)

func TestAppMethods(t *testing.T) {
	export := filepath.Join("..", "..", "Block Lists - common.ctbbl")
	data, err := os.ReadFile(export)
	if err != nil {
		t.Skip("no export")
	}
	p, _, err := core.ImportColdTurkey(data)
	if err != nil {
		t.Fatal(err)
	}
	p = core.EnsureDNSList(p)
	f := &store.File{Path: filepath.Join(t.TempDir(), "policy.json")}
	if err := f.Save(p); err != nil {
		t.Fatal(err)
	}
	a := &App{st: f}
	st := a.State()
	if st.NeedsSetup || len(st.Lists) != 4 || st.DNS == nil {
		t.Fatalf("state: %+v", st)
	}
	first := st.Lists[0].ID
	if r := a.AddRule(first, "twitch.tv.example", false); !r.OK {
		t.Errorf("adding a concrete domain is free: %s", r.Message)
	}
	if r := a.AddRule(first, "*.ru", false); r.OK {
		t.Error("a broad rule must need the padlock")
	}
	if r := a.RemoveRule(first, "twitch.tv.example", false); r.OK {
		t.Error("removing must need the padlock")
	}
	if r := a.Unlock(); !r.OK {
		t.Fatal(r.Message)
	}
	// Check the original schedule before changing it, with an explicit clock.
	for minute, blocked := range map[int]bool{2*1440 + 14*60 + 10: false, 2*1440 + 80: true} { // Tuesday 14:10 and 01:20
		a.Simulate(minute)
		if w := a.Why("www.skatteverket.se"); !w.Valid || w.Blocked != blocked {
			t.Errorf("an essential site at %s: %+v", DayAndClock(minute), w)
		}
	}
	if r := a.RemoveRule(first, "twitch.tv.example", false); !r.OK {
		t.Errorf("unlocked removal: %s", r.Message)
	}
	workdays := [][2]int{}
	for d := 1; d <= 5; d++ { // Monday to Friday 09:00 to 17:00
		workdays = append(workdays, [2]int{d*1440 + 9*60, d*1440 + 17*60})
	}
	if r := a.SaveWeek(first, workdays, a.ListWeek(first)); !r.OK {
		t.Errorf("schedule: %s", r.Message)
	}
	// The week editor: every list survives a round trip through it unchanged, to the
	// minute (the export has times like 14:57), and drawing needs the padlock.
	for _, l := range a.State().Lists {
		week := a.ListWeek(l.ID)
		if got, want := len(a.WeekPeriods(week)), len(a.List(l.ID).ScheduleText); got != want {
			t.Errorf("%s: %d periods in the list editor, %d in the description", l.Name, got, want)
		}
		before, _ := a.load()
		if r := a.SaveWeek(l.ID, week, a.ListWeek(l.ID)); !r.OK {
			t.Errorf("%s: saving the same week: %s", l.Name, r.Message)
		}
		after, _ := a.load()
		if !slices.Equal(core.CoverageOf(before.Find(l.ID).Schedule), core.CoverageOf(after.Find(l.ID).Schedule)) {
			t.Errorf("%s: the week changed on a round trip", l.Name)
		}
	}
	nights := [][2]int{}
	for d := 1; d <= 5; d++ { // Monday to Friday 22:00 to 06:00 the next morning
		nights = append(nights, [2]int{d*1440 + 22*60, d*1440 + 1440 + 6*60})
	}
	// Drawn nights become one overnight period on weekdays, "Vardagar 22:00-06:00 (nästa dag)".
	if got := a.WeekPeriods(nights); len(got) != 1 || fmt.Sprint(got[0].Days) != "[1 2 3 4 5]" || got[0].Start != "22:00" || got[0].End != "06:00" {
		t.Errorf("drawn nights became %+v", got)
	}
	a.StopSimulating()
	if r := a.Lock(); !r.OK {
		t.Fatalf("locking: %+v", r)
	}
	if r := a.SaveWeek(first, nights, a.ListWeek(first)); r.OK {
		t.Error("drawing a schedule must need the padlock")
	}
	if c := a.CheckText(a.Text()); c.Changed {
		t.Errorf("an unedited text is no change: %+v", c)
	}
	if out := os.Getenv("EB_FIXTURES"); out != "" {
		fixtures := map[string]any{
			"State": a.State(), "List": a.List(first), "DNSList": a.List(st.DNS.ID),
			"Weeks": a.Weeks(), "Why": a.Why("youtube.com"), "Text": a.Text(),
			"ListWeek": a.ListWeek(first), "Choices": choices(),
		}
		js, _ := json.Marshal(fixtures)
		if err := os.WriteFile(out, js, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// The interface suite must run on a clean checkout without a personal export.
func TestFrontend(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("frontend tests need Node")
	}
	l := core.NewList("night", "Night", "#6954c7")
	l.Blocks = []string{"youtube.com"}
	l.Schedule = []core.Period{{ID: "nightly", Days: []int{1, 2}, Start: 1320, End: 360}}
	f := &store.File{Path: filepath.Join(t.TempDir(), "policy.json")}
	if err := f.Save(core.EnsureDNSList(core.Policy{Version: 1, Lists: []core.List{l}})); err != nil {
		t.Fatal(err)
	}
	a := &App{st: f}
	st := a.State()
	fixtures := map[string]any{
		"State": st, "List": a.List(l.ID), "DNSList": a.List(st.DNS.ID),
		"Weeks": a.Weeks(), "Why": a.Why("youtube.com"), "Text": a.Text(),
		"ListWeek": a.ListWeek(l.ID), "Choices": choices(),
	}
	js, err := json.Marshal(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "fixtures.json")
	if err := os.WriteFile(out, js, 0o600); err != nil {
		t.Fatal(err)
	}
	if log, err := exec.Command(node, "smoke_test.js", out).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, log)
	}
}

// The service may be installed while the app is open, so State finds the policy while
// something else reads it. The race detector sees whether that is safe (go test -race).
func TestThePolicyIsFoundWhileTheAppIsOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.json")
	if err := (&store.File{Path: path}).Save(core.EnsureDNSList(core.Policy{Version: 1})); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EXTRABLOCKER_POLICY", path)
	a := &App{}
	if a.Text() != "" {
		t.Fatal("a policy before it was looked for")
	}
	done := make(chan bool)
	go func() {
		defer close(done)
		for a.Text() == "" {
			time.Sleep(time.Millisecond)
		}
	}()
	if a.State().NeedsSetup {
		t.Error("the policy was not found")
	}
	<-done
}

func TestLockFailure(t *testing.T) {
	a := &App{}
	if a.Lock().OK {
		t.Fatal("reported success without a store")
	}
	a.st = &store.File{Path: filepath.Join(t.TempDir(), "missing", "policy.json")}
	if r := a.Lock(); r.OK || r.Message == "" {
		t.Fatalf("failed lock must report the error: %+v", r)
	}
}

// After installing the app is unlocked without a time limit, until the first lock.
func TestOpenUntilTheFirstLock(t *testing.T) {
	f := &store.File{Path: filepath.Join(t.TempDir(), "policy.json")}
	if err := f.Save(core.EnsureDNSList(core.Policy{Version: 1, Lists: []core.List{core.DefaultList("list-1")}})); err != nil {
		t.Fatal(err)
	}
	a := &App{st: f}
	a.PretendAccounts("admin")
	if st := a.State(); !st.Unlocked || !st.Setup || st.UnlockMinutes != 0 {
		t.Fatalf("after installing: unlocked %v, setup %v, %d minutes", st.Unlocked, st.Setup, st.UnlockMinutes)
	}
	if r := a.Lock(); !r.OK {
		t.Fatal(r.Message)
	}
	if st := a.State(); st.Unlocked || st.Setup {
		t.Fatal("still open after the first lock")
	}
	if r := a.Unlock(); !r.OK {
		t.Fatal(r.Message)
	}
	if st := a.State(); !st.Unlocked || st.Setup || st.UnlockMinutes != 15 {
		t.Fatalf("a later unlock is 15 minutes: setup %v, %d minutes", st.Setup, st.UnlockMinutes)
	}
}

func TestSimulatedClockNeedsThePadlock(t *testing.T) {
	f := &store.File{Path: filepath.Join(t.TempDir(), "policy.json")}
	if err := f.Save(core.EnsureDNSList(core.Policy{Version: 1})); err != nil {
		t.Fatal(err)
	}
	a := &App{st: f}
	a.Simulate(80)
	if a.State().Simulating {
		t.Fatal("a time was simulated while locked")
	}
	if r := a.Unlock(); !r.OK {
		t.Fatal(r.Message)
	}
	// Any day and time can be picked, and is shown by its time.
	a.Simulate(5*1440 + 4*60 + 20)
	if st := a.State(); !st.Simulating || a.NowMinute() != 5*1440+4*60+20 || st.SimMinute != a.NowMinute() || st.Time != "fre 04:20" {
		t.Fatalf("picked simulated time: %v %d %s", st.Simulating, st.SimMinute, st.Time)
	}
	a.Simulate(core.WeekMinutes)
	if a.State().Simulating {
		t.Fatal("a minute outside the week must go back to now")
	}
	// Locking goes back to now, and unlocking again stays there.
	a.Simulate(80)
	if r := a.Lock(); !r.OK {
		t.Fatal(r.Message)
	}
	if a.State().Simulating {
		t.Fatal("still simulating after locking")
	}
	if r := a.Unlock(); !r.OK || a.State().Simulating {
		t.Fatal("unlocking brought the simulated time back")
	}
	// The introduction starts at the real time.
	a.Simulate(80)
	a.PretendAccounts("admin")
	if a.State().Simulating {
		t.Fatal("still simulating in the introduction")
	}
	a.Simulate(80)
	a.StopSimulating()
	if a.State().Simulating {
		t.Fatal("the way back to now")
	}
}

// ListWeek is a list's schedule as [start, end) minutes of the week (0 is Sunday 00:00),
// as the week editor draws it. Only the tests ask for it.
func (a *App) ListWeek(id string) [][2]int {
	p, err := a.load()
	if err != nil {
		return [][2]int{}
	}
	l := p.Find(id)
	if l == nil {
		return [][2]int{}
	}
	out := core.WeekIntervals(l.Schedule)
	if out == nil {
		out = [][2]int{}
	}
	return out
}
