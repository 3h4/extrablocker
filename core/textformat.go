package core

// The lists as a plain text file, for reading and editing by hand:
//
//	list: Distractions
//	color: #D23A2A
//	schedule:
//	  mon-sat 00:00-24:00
//	  sun 21:30-05:30          (an end before the start runs past midnight)
//	block:
//	  youtube.com
//	exceptions:
//	  smhi.se
//	apps:
//	  Discord = signing:53Q6R32WPB:com.hnc.Discord
//
// Lines starting with # are comments. Saving goes through the same padlock rules as
// every other change.
//
// The words of the file are English: its keys, the days and "every day". The
// comments at the top are in the person's language.

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"extrablocker/locale/lang"
)

var englishDays = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

// RenderText is the policy as the text file, with the comments in the program's
// language (lang.Use).
func RenderText(p Policy) string {
	var out []string
	for i := 1; i <= 5; i++ {
		out = append(out, "# "+lang.T(fmt.Sprintf("text.comment.%d", i)))
	}
	out = append(out, "")
	for _, l := range p.Lists {
		dns := l.Purpose == DNSPurpose
		out = append(out, "list: "+l.Name)
		if !dns {
			out = append(out, "color: "+l.Color)
		}
		if l.Purpose != "" {
			out = append(out, "type: "+l.Purpose)
		}
		// Keep explicit nonstandard schedules visible. Omitting one would
		// silently extend its coverage when the text is saved again.
		if !dns || CoverageOf(l.Schedule).Count() != WeekMinutes {
			out = append(out, "schedule:")
			for _, s := range l.Schedule {
				out = append(out, "  "+PeriodText(s))
			}
		}
		out = append(out, "block:")
		for _, r := range l.Blocks {
			out = append(out, "  "+Display(r))
		}
		if !dns || len(l.Exceptions) > 0 {
			out = append(out, "exceptions:")
		}
		for _, r := range l.Exceptions {
			out = append(out, "  "+Display(r))
		}
		if !dns || len(l.Apps) > 0 {
			out = append(out, "apps:")
		}
		for _, a := range l.Apps {
			out = append(out, "  "+a.Name+" = "+appValue(a))
		}
		out = append(out, "")
	}
	return strings.Join(out, "\n")
}

func textDays(days []int) string {
	set := map[int]bool{}
	for _, d := range days {
		set[d] = true
	}
	if len(set) == 7 {
		return "every day"
	}
	var parts []string
	var run []int
	flush := func() {
		if len(run) >= 3 {
			parts = append(parts, englishDays[run[0]]+"-"+englishDays[run[len(run)-1]])
		} else {
			for _, d := range run {
				parts = append(parts, englishDays[d])
			}
		}
		run = nil
	}
	for _, d := range WeekOrder {
		if set[d] {
			run = append(run, d)
		} else {
			flush()
		}
	}
	flush()
	return strings.Join(parts, ",")
}

func appValue(a AppRule) string {
	switch a.Kind {
	case KindSigningID:
		return "signing:" + a.TeamID + ":" + a.BundleID
	case KindTeamID:
		return "team:" + a.TeamID
	case KindPath:
		return "path:" + a.Path
	case KindPlatform:
		return "platform:" + a.BundleID
	default:
		return "unsigned:" + a.Path
	}
}

var rePeriod = regexp.MustCompile(`^(.+?)\s+(\d{1,2})[:.](\d{2})\s*-\s*(\d{1,2})[:.](\d{2})$`)
var reColor = regexp.MustCompile(`^#[0-9A-F]{6}$`)

// ParseText parses the text. Lists are matched to the previous policy by name, which
// keeps their ids and the imported Cold Turkey notes (not part of the text).
func ParseText(text string, previous Policy) (Policy, []string) {
	p := Policy{Version: 1, Lists: []List{}}
	var errs []string
	var cur *List
	section := ""
	hasSchedule := false
	used := map[string]bool{}
	finish := func() {
		if cur != nil {
			if cur.Purpose == DNSPurpose {
				cur.Color = dnsColor
				if !hasSchedule {
					cur.Schedule = []Period{AllDay()}
				}
			}
			p.Lists = append(p.Lists, *cur)
			cur = nil
		}
	}
	for i, rawLine := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		n := i + 1
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "list:") {
			finish()
			name := strings.TrimSpace(line[len("list:"):])
			if name == "" {
				errs = append(errs, lineError(n, lang.T("text.err.noName")))
				continue
			}
			for _, l := range p.Lists {
				if l.Name == name {
					errs = append(errs, lineError(n, lang.T("text.err.duplicate", "name", name)))
				}
			}
			var old *List
			for j := range previous.Lists {
				if previous.Lists[j].Name == name && !used[previous.Lists[j].ID] {
					old = &previous.Lists[j]
					break
				}
			}
			l := NewList("", name, PaletteColor(len(p.Lists)))
			l.Schedule = []Period{}
			if old != nil {
				l.ID, l.Color = old.ID, old.Color
				l.ColdTurkeyOnly = append([]string{}, old.ColdTurkeyOnly...)
				l.PausedUntil = old.PausedUntil
			} else {
				k := len(previous.Lists) + len(p.Lists) + 1
				for (&previous).Find(fmt.Sprintf("list-%d", k)) != nil || used[fmt.Sprintf("list-%d", k)] {
					k++
				}
				l.ID = fmt.Sprintf("list-%d", k)
			}
			used[l.ID] = true
			cur = &l
			hasSchedule = false
			section = ""
			continue
		}
		if cur == nil {
			errs = append(errs, lineError(n, lang.T("text.err.listFirst")))
			continue
		}
		if strings.HasPrefix(lower, "color:") {
			c := strings.ToUpper(strings.TrimSpace(line[len("color:"):]))
			if reColor.MatchString(c) {
				cur.Color = c
			} else {
				errs = append(errs, lineError(n, lang.T("text.err.color")))
			}
			continue
		}
		if strings.HasPrefix(lower, "type:") {
			t := strings.TrimSpace(lower[len("type:"):])
			if t == DNSPurpose {
				cur.Purpose = t
			} else {
				errs = append(errs, lineError(n, lang.T("text.err.type", "type", t)))
			}
			continue
		}
		switch lower {
		case "schedule:", "block:", "exceptions:", "apps:":
			section = lower
			if section == "schedule:" {
				hasSchedule = true
			}
			continue
		}
		switch section {
		case "block:", "exceptions:":
			r, err := Parse(line)
			if err != nil {
				errs = append(errs, lineError(n, line+": "+err.Message()))
				continue
			}
			if section == "block:" {
				if hits := ProtectedHits(r.Base); len(hits) > 0 {
					errs = append(errs, lineError(n, (&RuleError{Code: "protected", Domains: hits}).Message()))
				} else if !contains(cur.Blocks, r.Text) {
					cur.Blocks = append(cur.Blocks, r.Text)
				}
			} else if !contains(cur.Exceptions, r.Text) {
				cur.Exceptions = append(cur.Exceptions, r.Text)
			}
		case "schedule:":
			per, msg := parsePeriod(line)
			if msg != "" {
				errs = append(errs, lineError(n, msg))
			} else {
				cur.Schedule = append(cur.Schedule, per)
			}
		case "apps:":
			a, msg := parseApp(line, (&previous).Find(cur.ID))
			if msg != "" {
				errs = append(errs, lineError(n, msg))
				continue
			}
			dup := false
			for _, x := range cur.Apps {
				if x.Key() == a.Key() {
					dup = true
				}
			}
			if !dup {
				cur.Apps = append(cur.Apps, a)
			}
		default:
			errs = append(errs, lineError(n, lang.T("text.err.section", "line", line)))
		}
	}
	finish()
	return p, errs
}

// lineError is a problem on line n of the text, in the program's language.
func lineError(n int, problem string) string { return lang.T("text.line", "n", n, "problem", problem) }

// SameText says whether two renderings hold the same lists, whatever language
// their comments are in.
func SameText(a, b string) bool { return withoutComments(a) == withoutComments(b) }

func withoutComments(text string) string {
	var kept []string
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if t := strings.TrimSpace(l); t != "" && !strings.HasPrefix(t, "#") {
			kept = append(kept, strings.TrimRight(l, " \t"))
		}
	}
	return strings.Join(kept, "\n")
}

// ParsePeriod reads one schedule line, such as "mon-fri 09:00-17:00", exactly as the
// text file does. The string is the reason when the line cannot be read, in the
// program's language.
func ParsePeriod(line string) (Period, string) { return parsePeriod(line) }

// PeriodText writes a period the way the text file and ParsePeriod read it, with
// English days, such as "mon-fri 09:00-17:00".
func PeriodText(p Period) string {
	return textDays(p.Days) + " " + Clock(p.Start) + "-" + Clock(p.End)
}

func parsePeriod(line string) (Period, string) {
	normalized := strings.NewReplacer("–", "-", "—", "-").Replace(line)
	m := rePeriod.FindStringSubmatch(normalized)
	if m == nil {
		return Period{}, lang.T("text.err.period")
	}
	days, ok := parseDays(m[1])
	if !ok {
		return Period{}, lang.T("text.err.days", "days", m[1])
	}
	sh, _ := strconv.Atoi(m[2])
	sm, _ := strconv.Atoi(m[3])
	eh, _ := strconv.Atoi(m[4])
	em, _ := strconv.Atoi(m[5])
	if sh > 23 || sm > 59 || eh > 24 || em > 59 || (eh == 24 && em != 0) {
		return Period{}, lang.T("text.err.time", "line", line)
	}
	end := eh*60 + em
	if end == 0 {
		end = 1440
	}
	p := NewPeriod(days, sh*60+sm, end)
	if !p.Valid() {
		return Period{}, lang.T("text.err.same")
	}
	return p, ""
}

func parseDays(s string) ([]int, bool) {
	t := strings.TrimSpace(strings.ToLower(s))
	switch t {
	case "every day", "daily", "all":
		return []int{0, 1, 2, 3, 4, 5, 6}, true
	case "weekdays":
		return []int{1, 2, 3, 4, 5}, true
	case "weekends":
		return []int{0, 6}, true
	}
	set := map[int]bool{}
	for _, token := range strings.Split(t, ",") {
		token = strings.TrimSpace(token)
		ends := strings.Split(token, "-")
		if len(ends) == 1 {
			d, ok := dayIndex(ends[0])
			if !ok {
				return nil, false
			}
			set[d] = true
			continue
		}
		if len(ends) != 2 {
			return nil, false
		}
		a, ok1 := dayIndex(ends[0])
		b, ok2 := dayIndex(ends[1])
		if !ok1 || !ok2 {
			return nil, false
		}
		// Ranges follow the week Monday first, and may wrap (fri-mon).
		ia, ib := slices.Index(WeekOrder, a), slices.Index(WeekOrder, b)
		for i := ia; ; i = (i + 1) % 7 {
			set[WeekOrder[i]] = true
			if i == ib {
				break
			}
		}
	}
	if len(set) == 0 {
		return nil, false
	}
	var out []int
	for d := range set {
		out = append(out, d)
	}
	return sortedUnique(out), true
}

func dayIndex(s string) (int, bool) {
	r := []rune(strings.TrimSpace(strings.ToLower(s)))
	if len(r) > 3 {
		r = r[:3]
	}
	i := slices.Index(englishDays, string(r))
	return i, i >= 0
}

func parseApp(line string, previous *List) (AppRule, string) {
	eq := strings.Index(line, "=")
	if eq < 0 {
		return AppRule{}, lang.T("text.err.app")
	}
	name := strings.TrimSpace(line[:eq])
	value := strings.TrimSpace(line[eq+1:])
	if name == "" {
		return AppRule{}, lang.T("text.err.appName")
	}
	parts := strings.SplitN(value, ":", 3)
	var a AppRule
	switch {
	case parts[0] == "signing" && len(parts) == 3 && parts[1] != "" && parts[2] != "":
		a = AppRule{ID: NewID(), Name: name, Kind: KindSigningID, TeamID: parts[1], BundleID: parts[2]}
	case parts[0] == "platform" && len(parts) >= 2 && parts[1] != "":
		a = AppRule{ID: NewID(), Name: name, Kind: KindPlatform, BundleID: strings.TrimPrefix(value, "platform:")}
	case parts[0] == "team" && len(parts) >= 2 && parts[1] != "":
		a = AppRule{ID: NewID(), Name: name, Kind: KindTeamID, TeamID: parts[1]}
	case parts[0] == "path" || parts[0] == "unsigned":
		path := ""
		if i := strings.Index(value, ":"); i >= 0 {
			path = value[i+1:]
		}
		if parts[0] == "path" && path == "" {
			return AppRule{}, lang.T("text.err.appPath", "name", name)
		}
		kind := KindUnsigned
		if parts[0] == "path" {
			kind = KindPath
		}
		a = AppRule{ID: NewID(), Name: name, Kind: kind, Path: path}
	default:
		return AppRule{}, lang.T("text.err.appKind", "value", value)
	}
	if previous != nil {
		for _, old := range previous.Apps {
			if old.Key() == a.Key() {
				a.ID, a.Cask = old.ID, old.Cask
			}
		}
	}
	return a, ""
}
