package main

// The command's languages. Every text a person reads is in lang/<code>.json, one file
// per language, and falls back to English key by key. Texts the app also shows (days,
// rule errors, why a site is blocked, the padlock's reasons, DNS protection) and the
// texts of the installer, the protection plans, the recovery report and the text
// file are the shared ones in locale/lang. The command follows the computer's
// language, --lang or EXTRABLOCKER_LANG choose another.
//
// Times are written with 24 hours. The ones a person types in have English day names, as
// the text file has them.

import (
	"embed"
	"strings"
	"time"

	"extrablocker/core"
	"extrablocker/locale"
	"extrablocker/locale/lang"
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

// Times and days

func timeLabel(m int) string { return texts().Day(m/1440) + " " + core.Clock(m%1440) }

// when is a moment in the coming week from now: a time today, otherwise with its day.
func when(target, from int) string {
	if target/1440 == from/1440 {
		return T("time.at", "time", core.Clock(target%1440))
	}
	return T("time.dayClock", "day", texts().Day(target/1440), "time", core.Clock(target%1440))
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
		line = red(T("why.blocked", "host", core.Display(host), "lists", join(d.BlockedBy())))
	}
	lines := []string{line}
	for _, v := range d.Verdicts {
		lines = append(lines, "  "+dim(texts().Why(v)))
	}
	return lines
}

// pad fills s with spaces to n columns.
func pad(s string, n int) string { return s + strings.Repeat(" ", max(0, n-lang.Width(s))) }
