package apps

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"extrablocker/core"
	"extrablocker/locale/lang"
)

// world is a pretend Mac: its programs, their signatures, and what was done to them.
type world struct {
	mu       sync.Mutex
	procs    []Proc
	ids      map[string]Identity
	signals  []string
	notes    []string
	stubborn map[int]bool // programs that ignore SIGTERM
}

func (w *world) closer() *Closer {
	return &Closer{
		List: func() ([]Proc, error) {
			w.mu.Lock()
			defer w.mu.Unlock()
			return append([]Proc(nil), w.procs...), nil
		},
		Signal: func(pid int, kill bool) error {
			w.mu.Lock()
			defer w.mu.Unlock()
			name := "TERM"
			if kill {
				name = "KILL"
			}
			w.signals = append(w.signals, fmt.Sprintf("%s %d", name, pid))
			if kill || !w.stubborn[pid] {
				for i, p := range w.procs {
					if p.PID == pid {
						w.procs = append(w.procs[:i], w.procs[i+1:]...)
						break
					}
				}
			}
			return nil
		},
		Notify: func(uid int, message string) {
			w.mu.Lock()
			defer w.mu.Unlock()
			w.notes = append(w.notes, fmt.Sprintf("%d: %s", uid, message))
		},
		// The person at the screen reads Swedish here, whatever the program speaks.
		Language: func(int) *lang.Texts { return lang.In("sv") },
		Identity: func(path string) (Identity, error) {
			if id, ok := w.ids[path]; ok {
				return id, nil
			}
			return Identity{}, errors.New("not signed")
		},
		Grace: 20 * time.Millisecond, Warn: 5, Quiet: 10 * time.Minute,
	}
}

// evening is a list that blocks from 21:30 to 05:30 every day.
func evening(appsInList ...core.AppRule) core.Policy {
	l := core.NewList("list-1", "Kväll", "#000000")
	l.Schedule = nil
	for d := 0; d < 7; d++ {
		l.Schedule = append(l.Schedule, core.Period{Days: []int{d}, Start: 21*60 + 30, End: 5*60 + 30})
	}
	l.Apps = appsInList
	p := core.EnsureDNSList(core.Policy{Version: 1, Lists: []core.List{l}})
	p.Normalize()
	return p
}

// tuesday at a time of day.
func tuesday(hour, minute int) time.Time {
	return time.Date(2026, 12, 8, hour, minute, 0, 0, time.Local)
}

var (
	stats  = core.AppRule{Name: "Stats", Kind: core.KindSigningID, TeamID: "RP2S87B72W", BundleID: "eu.exelban.Stats"}
	google = core.AppRule{Name: "Google", Kind: core.KindTeamID, TeamID: "EQHXZ8M8AV"}
	music  = core.AppRule{Name: "Musik", Kind: core.KindPlatform, BundleID: "com.apple.Music"}
)

// typicalWorld is an evening on a Mac: the person's apps under a test folder, some
// of the system's own at their real places (only read, never touched).
func typicalWorld(t *testing.T) (*world, core.AppRule) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("uses the real places of Apple's apps")
	}
	root := t.TempDir()
	at := func(p string) string { return root + p }
	w := &world{procs: []Proc{
		{PID: 101, UID: 501, Path: at("/Applications/Stats.app/Contents/MacOS/Stats")},
		{PID: 102, UID: 501, Path: at("/Applications/Google Chrome.app/Contents/MacOS/Google Chrome")},
		{PID: 103, UID: 501, Path: at("/Applications/Google Drive.app/Contents/MacOS/Google Drive")},
		{PID: 104, UID: 501, Path: "/System/Applications/Music.app/Contents/MacOS/Music"},
		{PID: 105, UID: 501, Path: at("/Users/x/Games/Spel.app/Contents/MacOS/spel")},
		{PID: 107, UID: 501, Path: at("/Applications/Signal.app/Contents/MacOS/Signal")},
		{PID: 108, UID: 0, Path: at("/Applications/Stats.app/Contents/MacOS/Stats")},
		{PID: 109, UID: 501, Path: "/System/Library/CoreServices/loginwindow.app/Contents/MacOS/loginwindow"},
		{PID: 110, UID: 501, Path: at("/Users/x/Games/Spel.app.bak/Contents/MacOS/spel")},
	}, ids: map[string]Identity{
		at("/Applications/Stats.app/Contents/MacOS/Stats"):                 {ID: "eu.exelban.Stats", Team: "RP2S87B72W"},
		at("/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"): {ID: "com.google.Chrome", Team: "EQHXZ8M8AV"},
		at("/Applications/Google Drive.app/Contents/MacOS/Google Drive"):   {ID: "com.google.drivefs", Team: "EQHXZ8M8AV"},
		"/System/Applications/Music.app/Contents/MacOS/Music":              {ID: "com.apple.Music", Apple: true},
		at("/Applications/Signal.app/Contents/MacOS/Signal"):               {ID: "org.whispersystems.signal-desktop", Team: "U68MSDN6DR"},
	}}
	for _, p := range w.procs {
		if strings.HasPrefix(p.Path, root) {
			_ = os.MkdirAll(filepath.Dir(p.Path), 0o755)
			_ = os.WriteFile(p.Path, []byte("program"), 0o755)
		} else if _, err := os.Stat(p.Path); err != nil {
			t.Skip("this Mac has no " + p.Path)
		}
	}
	game := core.AppRule{Name: "Spel", Kind: core.KindUnsigned, Path: at("/Users/x/Games/Spel.app")}
	return w, game
}

func TestNothingIsClosedWhileTheListIsOpen(t *testing.T) {
	w, game := typicalWorld(t)
	c := w.closer()
	rep := c.Tick(evening(stats, google, music, game), tuesday(14, 10))
	if len(rep.Closed) != 0 || len(w.signals) != 0 || len(w.notes) != 0 {
		t.Fatalf("closed during the day: %+v %v %v", rep, w.signals, w.notes)
	}
}

func TestTheListClosesItsAppsAndOnlyThose(t *testing.T) {
	w, game := typicalWorld(t)
	c := w.closer()
	rep := c.Tick(evening(stats, google, music, game), tuesday(21, 30))
	c.Wait()
	got := strings.Join(w.signals, ",")
	// Stats, both Google programs, Music and the unsigned game. Not Signal,
	// not root's copy of Stats, not loginwindow, not a folder that only starts with
	// the game's name.
	if got != "TERM 101,TERM 102,TERM 103,TERM 104,TERM 105" {
		t.Fatalf("signals %s\nreport %+v", got, rep)
	}
	if len(w.notes) != 1 || !strings.Contains(w.notes[0], "501: Extra Blocker stängde Google, Musik, Spel och Stats. Listan Kväll gäller till 05:30.") {
		t.Fatalf("notes %v", w.notes)
	}
	// Next minute: nothing left to close, nothing more said.
	w.notes = nil
	if rep := c.Tick(evening(stats, google, music, game), tuesday(21, 31)); len(rep.Closed) != 0 || len(w.notes) != 0 {
		t.Fatalf("second tick: %+v %v", rep, w.notes)
	}
}

func TestAStubbornAppIsStoppedAfterTheGrace(t *testing.T) {
	w, _ := typicalWorld(t)
	w.stubborn = map[int]bool{101: true}
	c := w.closer()
	c.Tick(evening(stats), tuesday(22, 0))
	c.Wait()
	if got := strings.Join(w.signals, ","); got != "TERM 101,KILL 101" {
		t.Fatalf("signals %s", got)
	}
}

func TestAPIDTakenByAnotherProgramIsNotKilled(t *testing.T) {
	w, _ := typicalWorld(t)
	w.stubborn = map[int]bool{101: true}
	c := w.closer()
	c.Grace = 50 * time.Millisecond
	c.Tick(evening(stats), tuesday(22, 0))
	// Before the grace is over, pid 101 ends and the number goes to another program.
	w.mu.Lock()
	for i, p := range w.procs {
		if p.PID == 101 {
			w.procs[i].Path = "/Applications/Signal.app/Contents/MacOS/Signal"
		}
	}
	w.mu.Unlock()
	c.Wait()
	if got := strings.Join(w.signals, ","); got != "TERM 101" {
		t.Fatalf("signals %s", got)
	}
}

func TestAWarningFiveMinutesBefore(t *testing.T) {
	w, _ := typicalWorld(t)
	c := w.closer()
	rep := c.Tick(evening(stats, music), tuesday(21, 25))
	if len(w.signals) != 0 {
		t.Fatalf("closed before the list started: %v", w.signals)
	}
	if len(w.notes) != 1 || !strings.Contains(w.notes[0], "Om 5 minuter stängs Musik och Stats. Listan Kväll börjar 21:30.") {
		t.Fatalf("notes %v, report %+v", w.notes, rep)
	}
	// Once per evening, not every minute.
	c.Tick(evening(stats, music), tuesday(21, 26))
	c.Tick(evening(stats, music), tuesday(21, 29))
	if len(w.notes) != 1 {
		t.Fatalf("warned again: %v", w.notes)
	}
	// The next evening warns again.
	c.Tick(evening(stats, music), time.Date(2026, 12, 9, 21, 25, 0, 0, time.Local))
	if len(w.notes) != 2 {
		t.Fatalf("no warning the next evening: %v", w.notes)
	}
}

func TestNoWarningWhenNoneOfTheAppsRuns(t *testing.T) {
	w, _ := typicalWorld(t)
	c := w.closer()
	other := core.AppRule{Name: "Discord", Kind: core.KindSigningID, TeamID: "53Q6R32WPB", BundleID: "com.hnc.Discord"}
	c.Tick(evening(other), tuesday(21, 27))
	if len(w.notes) != 0 {
		t.Fatalf("notes %v", w.notes)
	}
}

func TestRelaunchedAppsAreClosedButAnnouncedOnce(t *testing.T) {
	w, _ := typicalWorld(t)
	c := w.closer()
	path := w.procs[0].Path
	c.Tick(evening(stats), tuesday(22, 0))
	for minute := 1; minute <= 5; minute++ {
		w.mu.Lock()
		w.procs = append(w.procs, Proc{PID: 200 + minute, UID: 501, Path: path})
		w.mu.Unlock()
		c.Tick(evening(stats), tuesday(22, minute))
	}
	c.Wait()
	if len(w.signals) != 6 {
		t.Fatalf("every start must be closed: %v", w.signals)
	}
	if len(w.notes) != 1 {
		t.Fatalf("announced %d times: %v", len(w.notes), w.notes)
	}
}

// An app that was open when it became blocked is asked to quit. One opened while it is
// blocked is stopped at once.
func TestOnlyAppsOpenedWhileBlockedAreStoppedAtOnce(t *testing.T) {
	w, _ := typicalWorld(t)
	c := w.closer()
	path, other := w.procs[0].Path, w.procs[6].Path
	signal := core.AppRule{Name: "Signal", Kind: core.KindSigningID, TeamID: "U68MSDN6DR", BundleID: "org.whispersystems.signal-desktop"}
	start := func(pid int, path string) {
		w.mu.Lock()
		w.procs = append(w.procs, Proc{PID: pid, UID: 501, Path: path})
		w.mu.Unlock()
	}
	c.Tick(evening(stats), tuesday(21, 30)) // the list starts
	start(201, path)
	c.Tick(evening(stats), tuesday(21, 30).Add(15*time.Second))
	c.Tick(evening(stats, signal), tuesday(21, 31)) // Signal is open when it is added
	start(202, other)
	c.Tick(evening(stats, signal), tuesday(21, 31).Add(15*time.Second))
	c.Tick(evening(stats), tuesday(12, 0)) // open during the day
	start(203, path)
	c.Tick(evening(stats), tuesday(21, 30)) // the list starts again
	c.Wait()
	if got := strings.Join(w.signals, ","); got != "TERM 101,KILL 201,TERM 107,KILL 202,TERM 203" {
		t.Fatalf("signals %s", got)
	}
}

func TestNoListWithAppsMeansNoLookingAtPrograms(t *testing.T) {
	looked := false
	c := &Closer{List: func() ([]Proc, error) { looked = true; return nil, nil }, Warn: 5}
	p := evening()
	p.Lists[0].Blocks = []string{"youtube.com"}
	c.Tick(p, tuesday(23, 0))
	if looked {
		t.Fatal("listed the programs although no list has apps")
	}
}

func TestApplesAppsAreClosed(t *testing.T) {
	// Also Terminal, System Settings and Activity Monitor, which are ordinary apps.
	if runtime.GOOS != "darwin" {
		t.Skip("reads real signatures")
	}
	everything := core.AppRule{Name: "Allt", Kind: core.KindPath, Path: "/System/Applications"}
	w := &world{procs: []Proc{
		{PID: 2, UID: 501, Path: "/System/Applications/Utilities/Terminal.app/Contents/MacOS/Terminal"},
		{PID: 3, UID: 501, Path: "/System/Applications/System Settings.app/Contents/MacOS/System Settings"},
		{PID: 4, UID: 501, Path: "/System/Applications/Utilities/Activity Monitor.app/Contents/MacOS/Activity Monitor"},
	}, ids: map[string]Identity{}}
	c := w.closer()
	c.Identity = ReadIdentity
	c.Tick(evening(everything), tuesday(23, 0))
	c.Wait()
	if got := strings.Join(w.signals, ","); got != "TERM 2,TERM 3,TERM 4" {
		t.Fatalf("signals %s", got)
	}
}

func TestTheProtectedAppsAreNeverClosed(t *testing.T) {
	// Even a path rule that covers everything leaves Extra Blocker and Finder running.
	root := t.TempDir()
	w := &world{ids: map[string]Identity{}}
	for i, id := range []Identity{{ID: "se.extrablocker.desktop"}, {ID: "com.apple.finder", Apple: true}, {ID: "eu.exelban.Stats", Team: "RP2S87B72W"}} {
		path := filepath.Join(root, id.ID)
		if err := os.WriteFile(path, []byte("program"), 0o755); err != nil {
			t.Fatal(err)
		}
		w.procs = append(w.procs, Proc{PID: i + 2, UID: 501, Path: path})
		w.ids[path] = id
	}
	c := w.closer()
	c.Tick(evening(core.AppRule{Name: "Allt", Kind: core.KindPath, Path: root}), tuesday(23, 0))
	c.Wait()
	if got := strings.Join(w.signals, ","); got != "TERM 4" {
		t.Fatalf("signals %s", got)
	}
}

func TestUntilAndNames(t *testing.T) {
	sv, en := lang.In("sv"), lang.In("en")
	if got := joinNames(sv, []string{"Stats", "Google", "Musik"}); got != "Google, Musik och Stats" {
		t.Errorf("joinNames: %q", got)
	}
	if got := joinNames(en, []string{"Stats", "Google", "Musik"}); got != "Google, Musik and Stats" {
		t.Errorf("joinNames in English: %q", got)
	}
	always := core.NewList("x", "Alltid", "#000000")
	if got := closedText(sv, always, 100, "Stats"); got != "Extra Blocker stängde Stats. Listan Alltid gäller hela tiden." {
		t.Errorf("always: %q", got)
	}
	weekend := core.NewList("y", "Helg", "#000000")
	weekend.Schedule = []core.Period{{Days: []int{5}, Start: 18 * 60, End: 24 * 60}, {Days: []int{6, 0}, Start: 0, End: 24 * 60}}
	if got := closedText(sv, weekend, 5*1440+19*60, "Stats"); got != "Extra Blocker stängde Stats. Listan Helg gäller till mån 00:00." {
		t.Errorf("weekend: %q", got)
	}
	if got := closedText(en, weekend, 5*1440+19*60, "Stats"); got != "Extra Blocker closed Stats. The list Helg lasts until Mon 00:00." {
		t.Errorf("weekend in English: %q", got)
	}
}

// TestHelperSleep is the program TestClosesARealProgram starts: this test binary,
// copied into a folder of its own, sleeping until it is closed.
func TestHelperSleep(t *testing.T) {
	if os.Getenv("EB_HELPER_SLEEP") != "1" {
		t.Skip("only as a helper")
	}
	time.Sleep(60 * time.Second)
}

// The real thing on this Mac: ps, signals and a program this test starts itself,
// matched by an unsigned rule on its own folder. Nothing else lies there.
func TestClosesARealProgram(t *testing.T) { closesARealProgram(t, false) }

// Started from Terminal inside its own folder (./name), ps shows no folder.
func TestClosesAProgramStartedFromItsOwnFolder(t *testing.T) { closesARealProgram(t, true) }

func closesARealProgram(t *testing.T, fromItsFolder bool) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS")
	}
	if os.Getuid() < firstPersonUID {
		t.Skip("run as a person, not root")
	}
	self, err := os.Executable()
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	prog := filepath.Join(dir, "Sovande.app", "Contents", "MacOS", "sovande")
	_ = os.MkdirAll(filepath.Dir(prog), 0o755)
	data, err := os.ReadFile(self)
	if err != nil {
		t.Skip(err)
	}
	if err := os.WriteFile(prog, data, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(prog, "-test.run=^TestHelperSleep$")
	if fromItsFolder {
		cmd = exec.Command("./sovande", "-test.run=^TestHelperSleep$")
		cmd.Dir = filepath.Dir(prog)
	}
	cmd.Env = append(os.Environ(), "EB_HELPER_SLEEP=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	defer func() { _ = cmd.Process.Kill() }()
	time.Sleep(300 * time.Millisecond) // let it start
	var notes []string
	c := New()
	c.Notify = func(uid int, message string) { notes = append(notes, message) }
	c.Language = func(int) *lang.Texts { return lang.In("sv") }
	c.Grace = 2 * time.Second
	rule := core.AppRule{Name: "Sovande", Kind: core.KindUnsigned, Path: filepath.Join(dir, "Sovande.app")}
	rep := c.Tick(evening(rule), tuesday(23, 0))
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("the program was not closed: %+v", rep)
	}
	c.Wait()
	if len(rep.Closed) != 1 || !strings.HasPrefix(rep.Closed[0], "Sovande (pid ") || len(notes) != 1 {
		t.Fatalf("report %+v, notes %v", rep, notes)
	}
	if !strings.Contains(notes[0], "Extra Blocker stängde Sovande. Listan Kväll gäller till 05:30.") {
		t.Fatalf("note %q", notes[0])
	}
}

func TestAppleAppsAreFoundByTheirSignature(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"Music.app/Contents/MacOS/Music", "Utilities/Console.app/Contents/MacOS/Console", "Other.app/Contents/MacOS/Other"} {
		_ = os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, f), nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	ids := identifiersIn([]string{dir}, func(p string) (Identity, error) {
		name := filepath.Base(p)
		return Identity{ID: name, Apple: name != "Other"}, nil
	})
	if len(ids) != 2 || !ids["Music"] || !ids["Console"] {
		t.Fatal(ids)
	}
	if runtime.GOOS != "darwin" {
		return
	}
	start := time.Now()
	real := AppleApps()
	t.Logf("%d of Apple's apps in %v", len(real), time.Since(start))
	if !real["com.apple.Music"] || !real["com.apple.Safari"] || real["com.apple.sudo"] {
		t.Fatalf("this Mac's: %v", real)
	}
}
