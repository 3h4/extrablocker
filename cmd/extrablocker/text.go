package main

// The command's languages. Every text a person reads is in lang/<code>.json, one file
// per language, and falls back to English key by key. Texts the app also shows (days,
// rule errors, why a site is blocked, the padlock's reasons, DNS protection) and the
// texts of the installer, the protection plans, the recovery report and the text
// file are the shared ones in locale/lang. The command follows the computer's
// language, --lang or EXTRABLOCKER_LANG choose another.
//
// Times are written with 24 hours and English day names, as the text file has them.

import (
	"embed"
	"errors"
	"strconv"
	"strings"
	"time"

	"extrablocker/core"
	"extrablocker/locale"
	"extrablocker/locale/lang"
	"extrablocker/store"
)

//go:embed lang/*.json
var langFiles embed.FS

var tx *locale.Texts

// setLanguage chooses the language for a tag such as sv, en-GB or the computer's, for
// the command's own texts and for what the packages it uses print.
func setLanguage(tag string) {
	code, _ := locale.Match(tag)
	tx = locale.Load(code, func(c string) ([]byte, error) { return langFiles.ReadFile("lang/" + c + ".json") })
	locale.Use(tx)
}

// texts are the texts of the language in use, the computer's unless chosen.
func texts() *locale.Texts {
	if tx == nil {
		setLanguage(locale.System())
	}
	return tx
}

// T is the text for key in the language in use, with {name} filled in from pairs.
func T(key string, args ...any) string { return texts().T(key, args...) }

// join writes a, b and c in the language.
func join(items []string) string { return texts().Join(items) }

// listName is a list's name, the DNS services list's and the default list's in the
// language.
func listName(name string) string { return texts().ListName(name) }

// Times and days

func dayName(d int) string { return T("day." + strconv.Itoa(d)) }

func timeLabel(m int) string { return dayName(m/1440) + " " + core.Clock(m%1440) }

// when is a moment in the coming week from now: a time today, otherwise with its day.
func when(target, from int) string {
	if target/1440 == from/1440 {
		return T("cli.when.today", "time", core.Clock(target%1440))
	}
	return T("cli.when.day", "day", dayName(target/1440), "time", core.Clock(target%1440))
}

// blocks says whether a list blocks at minute m of the week. One that is paused or turned
// off does not.
func blocks(l core.List, m int) bool { return core.IsActive(l, m) && !l.Paused(time.Now()) }

// statusLine says whether a list blocks and until when, in red or green.
func statusLine(l core.List, m int) string {
	paint := green
	if blocks(l, m) {
		paint = red
	}
	return paint(texts().ListStatus(l, m, time.Now(), when))
}

// decision says whether a site is blocked now, and what each list says about it. A paused
// list says nothing, as in the resolver.
func decision(host string, p core.Policy) []string {
	d := core.Evaluate(host, core.WithoutPaused(p, time.Now()), now())
	line := green(T("why.allowed", "host", core.Display(host)))
	if d.Blocked() {
		var names []string
		for _, n := range d.BlockedBy() {
			names = append(names, listName(n))
		}
		line = red(T("why.blocked", "host", core.Display(host), "lists", join(names)))
	}
	lines := []string{line}
	for _, v := range d.Verdicts {
		lines = append(lines, "  "+dim(texts().Why(v, listName(v.List.Name))))
	}
	return lines
}

// days writes a set of days: every day, weekdays, weekends, or the days with runs of
// three or more as a range, Monday first.
func days(list []int) string {
	set := map[int]bool{}
	for _, d := range list {
		set[d] = true
	}
	switch {
	case len(set) == 7:
		return T("sched.everyDay")
	case len(set) == 5 && set[1] && set[2] && set[3] && set[4] && set[5]:
		return T("sched.weekdays")
	case len(set) == 2 && set[0] && set[6]:
		return T("sched.weekends")
	}
	var parts []string
	var run []int
	flush := func() {
		if len(run) >= 3 {
			parts = append(parts, T("sched.dayRange", "from", dayName(run[0]), "to", dayName(run[len(run)-1])))
		} else {
			for _, d := range run {
				parts = append(parts, dayName(d))
			}
		}
		run = nil
	}
	for _, d := range core.WeekOrder {
		if set[d] {
			run = append(run, d)
		} else {
			flush()
		}
	}
	flush()
	return strings.Join(parts, T("join.sep"))
}

// describe is one time in a schedule in words.
func describe(p core.Period) string {
	if p.Start == 0 && p.End == 1440 {
		return T("sched.allDay", "days", days(p.Days))
	}
	if p.Overnight() {
		return T("sched.periodNext", "days", days(p.Days), "from", core.Clock(p.Start), "to", core.Clock(p.End))
	}
	return T("sched.period", "days", days(p.Days), "from", core.Clock(p.Start), "to", core.Clock(p.End))
}

// periodLine is a time the way it is typed and the text file has it, with English day
// names in every language. Swedish ones are read too.
func periodLine(p core.Period) string { return core.PeriodText(p) }

// Lists, rules and decisions

// lockedError is a change refused by the padlock, its reasons in the language.
type lockedError struct{ reasons []string }

func (e *lockedError) Error() string { return strings.Join(e.reasons, ". ") }

// save commits a change and says a refusal by the padlock in the language.
func save(s store.Store, old, next core.Policy) (core.Policy, error) {
	saved, err := store.Commit(s, old, next)
	var locked *store.LockedError
	if errors.As(err, &locked) {
		var reasons []string
		for _, r := range core.UnlockReasons(old, next) {
			reasons = append(reasons, texts().Reason(r))
		}
		if len(reasons) == 0 {
			reasons = locked.Reasons
		}
		return saved, &lockedError{reasons: reasons}
	}
	return saved, err
}

// pad fills s with spaces to n columns.
func pad(s string, n int) string { return s + strings.Repeat(" ", max(0, n-lang.Width(s))) }
