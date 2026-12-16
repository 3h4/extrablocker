package service

import (
	"encoding/json"
	"log"
	"os"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"extrablocker/apps"
	"extrablocker/core"
	"extrablocker/files"
	"extrablocker/locale/lang"
	"extrablocker/santa"
	"extrablocker/sysdns"
)

// Santa keeps Santa's block rules the same as the apps of the lists that are active
// now (macOS). Santa is optional: without it the apps are only closed (closeApps).
//
// File records the rules Extra Blocker has put there, before each one is added, so
// that none is left behind. A rule that was there already is somebody else's. It is
// never recorded, changed or removed, and its app is only closed.
type Santa struct {
	File string
	Run  santa.Runner
	// AppleApps are the identifiers of Apple's apps, the only ones of Apple's programs
	// that can become rules: closing apps leaves the rest of the system alone too.
	AppleApps func() map[string]bool

	busy    sync.Mutex // one pass at a time
	stopped atomic.Bool
	checked map[string]bool      // recorded rules seen in Santa since it last started
	retry   map[string]time.Time // rules that could not be changed, and when to try again

	mu   sync.Mutex
	left []string
}

// NewSanta is the real Santa of this computer.
func NewSanta(p Paths) *Santa {
	return &Santa{File: p.Santa, Run: sysdns.ExecRunner{}.Run, AppleApps: apps.AppleApps}
}

// Left are the rules the active lists want that Santa does not hold: another rule was
// there already, or Santa refused, as when a company manages it.
func (s *Santa) Left() []string {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.left
}

// SantaRules are the rules the active lists want at a minute of the week.
func SantaRules(pol core.Policy, minute int, appleApps func() map[string]bool) map[string]bool {
	desired := map[string]bool{}
	for _, l := range pol.Lists {
		if !core.IsActive(l, minute) {
			continue
		}
		for _, a := range l.Apps {
			rule, ok := santa.Rule(a)
			if !ok || apps.Protected(a.BundleID) || a.Kind == core.KindPlatform && !appleApps()[a.BundleID] {
				continue
			}
			desired[rule] = true
		}
	}
	return desired
}

// Follow starts a pass in the background, unless one is running. Santa must never
// hold up the padlock, the DNS or closing apps.
func (s *Santa) Follow(pol core.Policy) {
	if s != nil {
		go s.sync(pol, time.Now())
	}
}

// Stop ends the pass that is running after the rule it is on. The rules stay, since
// the service also stops when the computer does. Recover removes them.
func (s *Santa) Stop() {
	if s == nil {
		return
	}
	s.stopped.Store(true)
	s.busy.Lock()
	defer s.busy.Unlock()
}

func (s *Santa) sync(pol core.Policy, now time.Time) {
	if !s.busy.TryLock() {
		return
	}
	defer s.busy.Unlock()
	if s.checked == nil {
		s.checked, s.retry = map[string]bool{}, map[string]time.Time{}
	}
	if !santa.Installed() {
		// The record stays: Santa's rules may still be there if it is installed again.
		s.checked, s.retry = map[string]bool{}, map[string]time.Time{}
		s.setLeft(nil)
		return
	}
	desired := SantaRules(core.WithoutPaused(pol, now), core.MinuteOfWeek(now), s.AppleApps)
	ours := readRules(s.File)
	wait := func(rule string) bool { return now.Before(s.retry[rule]) }
	var add, remove []string
	for _, r := range sortedRules(desired) {
		if !(ours[r] && s.checked[r]) && !wait(r) {
			add = append(add, r)
		}
	}
	for _, r := range sortedRules(ours) {
		if !desired[r] && !wait(r) {
			remove = append(remove, r)
		}
	}
	if len(add)+len(remove) > 0 && santa.Status(s.Run) != santa.Running {
		s.checked = map[string]bool{} // it may come back without the rules
		return
	}
	// Loosening goes first: an app that is free again must not wait for the others.
	for _, r := range remove {
		if s.stopped.Load() {
			return
		}
		if err := s.lift(r, ours); err != nil {
			s.failed(r, now, err)
			continue
		}
		delete(s.retry, r)
	}
	for _, r := range add {
		if s.stopped.Load() {
			return
		}
		held, err := s.hold(r, ours)
		switch {
		case err != nil:
			s.failed(r, now, err)
		case !held:
			s.retry[r] = now.Add(10 * time.Minute)
		default:
			delete(s.retry, r)
		}
	}
	var left []string
	for _, r := range sortedRules(desired) {
		if !(ours[r] && s.checked[r]) {
			left = append(left, r)
		}
	}
	s.setLeft(left)
}

func (s *Santa) failed(rule string, now time.Time, err error) {
	log.Printf("santa: %s: %v", rule, err)
	s.retry[rule] = now.Add(time.Minute)
}

func (s *Santa) setLeft(left []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.left = left
}

// hold makes sure Santa has a rule. held is false when somebody else's is there.
func (s *Santa) hold(rule string, ours map[string]bool) (held bool, err error) {
	found, err := santa.Check(s.Run, rule)
	if err != nil {
		return false, err
	}
	switch {
	case found == santa.Block && ours[rule]:
		s.checked[rule] = true
		return true, nil
	case found != santa.None:
		if ours[rule] { // changed since by someone, so it is theirs now
			delete(ours, rule)
			return false, writeRules(s.File, ours)
		}
		return false, nil
	}
	was := ours[rule]
	ours[rule] = true
	if err := writeRules(s.File, ours); err != nil {
		if !was {
			delete(ours, rule)
		}
		return false, err // never a rule that is not recorded
	}
	if err := santa.Add(s.Run, rule, blockedMessage()); err != nil {
		// It may have been added all the same, such as when the answer took too long.
		// The record stays, and the next pass looks.
		return false, err
	}
	s.checked[rule] = true
	return true, nil
}

// lift removes a rule that Extra Blocker added, if it is still the one it added.
func (s *Santa) lift(rule string, ours map[string]bool) error {
	if err := liftRule(s.Run, rule); err != nil {
		return err
	}
	delete(ours, rule)
	delete(s.checked, rule)
	return writeRules(s.File, ours)
}

func liftRule(run santa.Runner, rule string) error {
	found, err := santa.Check(run, rule)
	if err != nil || found != santa.Block {
		return err
	}
	return santa.Remove(run, rule)
}

// blockedMessage is what Santa's own window says, in the computer's language.
func blockedMessage() string {
	code, _ := lang.Match(lang.System())
	return lang.In(code).T("santa.blocked")
}

// liftSanta removes every rule Extra Blocker has added, for `stop` and uninstalling.
// It stops at the first failure, so a Santa that does not answer cannot hold the
// recovery up for long. It says what it did as a text's key and its values, an empty
// key when there was nothing to do.
func liftSanta(path string, run sysdns.Runner) (string, []any) {
	ours := readRules(path)
	if len(ours) == 0 || !santa.Installed() {
		return "", nil
	}
	total := len(ours)
	if santa.Status(run.Run) != santa.Running {
		// A daemon that is not running stops nothing, but it may start again.
		return "stop.santaLeft", []any{"left", total, "total", total, "reason", "the Santa daemon is not running"}
	}
	var err error
	for _, rule := range sortedRules(ours) {
		if err = liftRule(run.Run, rule); err != nil {
			break
		}
		delete(ours, rule)
	}
	if werr := writeRules(path, ours); err == nil && werr != nil {
		log.Printf("santa: %v", werr) // the next look finds the rules gone
	}
	if err != nil {
		return "stop.santaLeft", []any{"left", len(ours), "total", total, "reason", err.Error()}
	}
	return "stop.santa", []any{"n", total}
}

func readRules(path string) map[string]bool {
	rules := map[string]bool{}
	if data, err := os.ReadFile(path); err == nil {
		var list []string
		_ = json.Unmarshal(data, &list)
		for _, r := range list {
			rules[r] = true
		}
	}
	return rules
}

func writeRules(path string, rules map[string]bool) error {
	data, _ := json.Marshal(sortedRules(rules))
	return files.Write(path, data, 0o644)
}

func sortedRules(m map[string]bool) []string {
	list := []string{}
	for r := range m {
		list = append(list, r)
	}
	sort.Strings(list)
	return list
}
