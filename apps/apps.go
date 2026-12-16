package apps

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"extrablocker/core"
	"extrablocker/locale/lang"
)

// Proc is a running program.
type Proc struct {
	PID  int
	UID  int
	Path string // the program file
}

// firstPersonUID is the first uid macOS gives a person. Lower uids are the system's.
const firstPersonUID = 501

// systemPlaces hold only the system's own programs: Finder, the Dock, loginwindow
// and every helper behind them. Apple's apps under /System are the exception, so a
// list can block Music or Safari like any other app.
var (
	systemPlaces = []string{"/System/", "/usr/", "/bin/", "/sbin/", "/Library/Apple/"}
	appleApps    = []string{"/System/Applications/", "/System/Cryptexes/App/System/Applications/",
		"/System/Volumes/Preboot/Cryptexes/App/System/Applications/"}
)

// protectedIDs are never closed, whatever a rule says: the apps in
// core.ProtectedApps, and the parts of macOS and ExtraBlocker that a person
// cannot do without.
var (
	protectedIDs      = []string{"com.apple.loginwindow", "com.apple.finder", "com.apple.dock", "com.apple.WindowServer"}
	protectedPrefixes = []string{"se.extrablocker"}
)

// closable is a program of a person, outside the system's own places.
func closable(p Proc) bool {
	if p.UID < firstPersonUID || p.PID <= 1 || !strings.HasPrefix(p.Path, "/") {
		return false
	}
	for _, a := range appleApps {
		if strings.HasPrefix(p.Path, a) {
			return true
		}
	}
	for _, s := range systemPlaces {
		if strings.HasPrefix(p.Path, s) {
			return false
		}
	}
	return true
}

// Protected says whether the program with a signing identifier is never blocked.
func Protected(id string) bool {
	if _, ok := core.ProtectedApps[id]; ok {
		return true
	}
	for _, p := range protectedIDs {
		if id == p {
			return true
		}
	}
	for _, p := range protectedPrefixes {
		if strings.HasPrefix(id, p) {
			return true
		}
	}
	return false
}

// Matches reports whether a running program is the app a rule names. Signed apps
// match by their signature, wherever they lie: signing identifier and team,
// every program of a team, or one of Apple's own by identifier. Path and unsigned
// apps match by where the program lies, never wider than the rule's path.
func Matches(r core.AppRule, path string, id Identity, idErr error) bool {
	switch r.Kind {
	case core.KindSigningID:
		return idErr == nil && r.TeamID != "" && id.Team == r.TeamID && id.ID == r.BundleID
	case core.KindTeamID:
		return idErr == nil && r.TeamID != "" && id.Team == r.TeamID
	case core.KindPlatform:
		return idErr == nil && id.Apple && id.ID == r.BundleID
	case core.KindPath, core.KindUnsigned:
		if within(path, r.Path) {
			return true
		}
		// The kernel names the real file, the rule may go through a link.
		real, err := filepath.EvalSymlinks(r.Path)
		return err == nil && within(path, real)
	}
	return false
}

func within(path, dir string) bool {
	dir = strings.TrimSuffix(dir, "/")
	return dir != "" && (path == dir || strings.HasPrefix(path, dir+"/"))
}

// Closer closes the apps of the lists that are active, every time Tick is called, and
// warns a few minutes before a list with apps starts. An app that was open when its
// list started (or when it was added to the list) gets SIGTERM and, if it is still
// there after Grace, SIGKILL. One that is opened while it is already blocked has
// nothing to save and is stopped at once.
type Closer struct {
	List     func() ([]Proc, error)
	Signal   func(pid int, kill bool) error
	Notify   func(uid int, message string)
	Identity func(path string) (Identity, error)
	// Language is the texts for the person with a user id, for the notifications.
	// Nil: the program's language.
	Language func(uid int) *lang.Texts
	Grace    time.Duration // between asking a program to quit and stopping it
	Warn     int           // minutes of warning before a list starts, 0 for none
	Quiet    time.Duration // the same app is not announced again within this time

	mu     sync.Mutex
	ids    map[string]cachedIdentity
	warned map[string]time.Time // list and start already warned about, with the start
	told   map[string]time.Time
	held   map[string]bool // the apps blocked at the last tick, by list and rule
	wg     sync.WaitGroup
}

type cachedIdentity struct {
	size int64
	mod  time.Time
	id   Identity
	err  error
}

// New is a Closer for this computer.
func New() *Closer {
	return &Closer{List: listProcs, Signal: signal, Notify: notify, Identity: ReadIdentity, Language: lang.Person,
		Grace: 10 * time.Second, Warn: 5, Quiet: 10 * time.Minute}
}

// texts are the words for the person with the user id uid.
func (c *Closer) texts(uid int) *lang.Texts {
	if c.Language == nil {
		return lang.Current()
	}
	return c.Language(uid)
}

// Report is what one tick did.
type Report struct {
	Closed []string // "name (pid N, list L)"
	Warned []string // the apps a warning named
}

type target struct {
	list core.List
	rule core.AppRule
}

func (t target) key() string { return t.list.ID + " " + t.rule.Key() }

// Tick closes the running apps of the lists active at now, and warns about the lists
// with apps that start within Warn minutes. With no app in any of those lists it
// does not even look at the running programs.
func (c *Closer) Tick(pol core.Policy, now time.Time) Report {
	var rep Report
	pol = core.WithoutPaused(pol, now)
	minute := core.MinuteOfWeek(now)
	var active, soon []target
	soonIn := map[string]int{}
	c.mu.Lock()
	if c.warned == nil {
		c.warned, c.told, c.ids = map[string]time.Time{}, map[string]time.Time{}, map[string]cachedIdentity{}
	}
	for key, start := range c.warned {
		if now.Sub(start) > time.Hour {
			delete(c.warned, key)
		}
	}
	for _, l := range pol.Lists {
		if len(l.Apps) == 0 {
			continue
		}
		var rules []core.AppRule
		for _, a := range l.Apps {
			if !a.Protected() {
				rules = append(rules, a)
			}
		}
		if core.IsActive(l, minute) {
			for _, a := range rules {
				active = append(active, target{l, a})
			}
			continue
		}
		mins, ok := core.MinutesUntilChange(l, minute)
		if !ok || mins > c.Warn {
			continue
		}
		start := now.Truncate(time.Minute).Add(time.Duration(mins) * time.Minute)
		key := l.ID + "@" + start.Format("2006-01-02 15:04")
		if _, done := c.warned[key]; done {
			continue
		}
		c.warned[key] = start
		soonIn[l.ID] = mins
		for _, a := range rules {
			soon = append(soon, target{l, a})
		}
	}
	before := c.held
	c.held = make(map[string]bool, len(active))
	for _, t := range active {
		c.held[t.key()] = true
	}
	c.mu.Unlock()
	if len(active) == 0 && len(soon) == 0 {
		return rep
	}
	procs, err := c.List()
	if err != nil {
		log.Printf("apps: cannot list programs: %v", err)
		return rep
	}

	type hit struct {
		proc Proc
		t    target
	}
	var closing, warning []hit
	for _, p := range procs {
		if !closable(p) {
			continue
		}
		id, idErr := c.identity(p.Path)
		if idErr == nil && Protected(id.ID) {
			continue
		}
		for _, t := range active {
			if Matches(t.rule, p.Path, id, idErr) {
				closing = append(closing, hit{p, t})
				break
			}
		}
		for _, t := range soon {
			if Matches(t.rule, p.Path, id, idErr) {
				warning = append(warning, hit{p, t})
				break
			}
		}
	}

	// Close: stop what was opened while blocked, ask the others to quit first.
	var asked []Proc
	byPerson := map[int]map[string][]string{} // uid, list name, app names
	lists := map[string]core.List{}
	c.mu.Lock()
	for _, h := range closing {
		atOnce := before[h.t.key()]
		if err := c.Signal(h.proc.PID, atOnce); err != nil {
			log.Printf("apps: cannot close %s (pid %d): %v", h.t.rule.Name, h.proc.PID, err)
			continue
		}
		if !atOnce {
			asked = append(asked, h.proc)
		}
		rep.Closed = append(rep.Closed, fmt.Sprintf("%s (pid %d, %s)", h.t.rule.Name, h.proc.PID, h.t.list.Name))
		key := fmt.Sprintf("%d %s", h.proc.UID, h.t.rule.Key())
		if last, ok := c.told[key]; ok && now.Sub(last) < c.Quiet {
			continue
		}
		c.told[key] = now
		if byPerson[h.proc.UID] == nil {
			byPerson[h.proc.UID] = map[string][]string{}
		}
		byPerson[h.proc.UID][h.t.list.Name] = appendOnce(byPerson[h.proc.UID][h.t.list.Name], h.t.rule.Name)
		lists[h.t.list.Name] = h.t.list
	}
	c.mu.Unlock()
	if len(asked) > 0 {
		c.wg.Add(1)
		go func() {
			defer c.wg.Done()
			time.Sleep(c.Grace)
			c.stopRemaining(asked)
		}()
	}
	for uid, closed := range byPerson {
		t := c.texts(uid)
		for list, names := range closed {
			c.Notify(uid, closedText(t, lists[list], minute, joinNames(t, names)))
		}
	}

	// Warn: one message per person and list.
	warnPerson := map[int]map[string][]string{}
	starts := map[string][2]int{} // list name: minutes until it starts, and the minute
	for _, h := range warning {
		if warnPerson[h.proc.UID] == nil {
			warnPerson[h.proc.UID] = map[string][]string{}
		}
		warnPerson[h.proc.UID][h.t.list.Name] = appendOnce(warnPerson[h.proc.UID][h.t.list.Name], h.t.rule.Name)
		mins := soonIn[h.t.list.ID]
		starts[h.t.list.Name] = [2]int{mins, (minute + mins) % 1440}
	}
	for uid, warned := range warnPerson {
		t := c.texts(uid)
		for list, names := range warned {
			rep.Warned = append(rep.Warned, names...)
			c.Notify(uid, t.T("notify.warn", "apps", joinNames(t, names), "n", starts[list][0], "list", list,
				"time", core.Clock(starts[list][1])))
		}
	}
	return rep
}

// stopRemaining stops the programs that did not quit when asked, if they are still
// the same programs.
func (c *Closer) stopRemaining(asked []Proc) {
	procs, err := c.List()
	if err != nil {
		return
	}
	still := map[int]string{}
	for _, p := range procs {
		still[p.PID] = p.Path
	}
	for _, p := range asked {
		if path, ok := still[p.PID]; ok && path == p.Path {
			if err := c.Signal(p.PID, true); err != nil {
				log.Printf("apps: cannot stop pid %d: %v", p.PID, err)
			}
		}
	}
}

// Wait waits for the programs asked to quit to be stopped if they had to be (tests).
func (c *Closer) Wait() { c.wg.Wait() }

// identity reads a program's signature once per version of the file.
func (c *Closer) identity(path string) (Identity, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Identity{}, err
	}
	c.mu.Lock()
	cached, ok := c.ids[path]
	c.mu.Unlock()
	if ok && cached.size == info.Size() && cached.mod.Equal(info.ModTime()) {
		return cached.id, cached.err
	}
	id, err := c.Identity(path)
	c.mu.Lock()
	c.ids[path] = cachedIdentity{size: info.Size(), mod: info.ModTime(), id: id, err: err}
	c.mu.Unlock()
	return id, err
}

// lowerDays are the languages that write a day's name in lower case inside a
// sentence, unlike on its own as a label.
var lowerDays = map[string]bool{"es": true, "fr": true, "pt": true, "ru": true, "sv": true}

// closedText tells the person that apps were closed, and how long the list that is
// active now lasts.
func closedText(t *lang.Texts, l core.List, minute int, apps string) string {
	mins, ok := core.MinutesUntilChange(l, minute)
	if !ok {
		return t.T("notify.closedAlways", "apps", apps, "list", l.Name)
	}
	end := (minute + mins) % core.WeekMinutes
	at := core.Clock(end % 1440)
	if mins >= 1440 {
		day := t.T(fmt.Sprintf("day.%d", end/1440))
		if lowerDays[t.Code] {
			day = strings.ToLower(day)
		}
		at = t.T("notify.dayTime", "day", day, "time", at)
	}
	return t.T("notify.closed", "apps", apps, "list", l.Name, "time", at)
}

func appendOnce(list []string, name string) []string {
	for _, n := range list {
		if n == name {
			return list
		}
	}
	return append(list, name)
}

// joinNames writes "A", "A and B", "A, B and C" in the person's language.
func joinNames(t *lang.Texts, names []string) string {
	names = append([]string(nil), names...)
	sort.Strings(names)
	return t.Join(names)
}
