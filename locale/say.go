package locale

// The words for what the app and the command both show: lists, rules, why a site is
// blocked, the padlock's reasons and the protection's state, from the texts in lang/.

import (
	"runtime"
	"strings"
	"time"

	"extrablocker/core"
	"extrablocker/protect"
	"extrablocker/store"
)

// ListName is a list's name. The DNS services list and the default list have theirs in
// the language.
func (t *Texts) ListName(name string) string {
	if name == core.DNSListName {
		return t.T("list.dns")
	}
	if name == core.DefaultListName {
		return t.T("list.default")
	}
	return name
}

// ListStatus says whether a list blocks at minute m of the week, and until when. A pause
// goes by the real clock, now, also while the app simulates another time. when writes a
// minute of the week as seen from another.
func (t *Texts) ListStatus(l core.List, m int, now time.Time, when func(at, from int) string) string {
	active := core.IsActive(l, m)
	step, changes := core.MinutesUntilChange(l, m)
	switch {
	case l.Paused(now) && l.PausedUntil == core.PausedForever:
		return t.T("status.off")
	case l.Paused(now):
		return t.T("status.pausedUntil", "when", when(core.MinuteOfWeek(time.Unix(l.PausedUntil, 0)), core.MinuteOfWeek(now)))
	case !changes && active:
		return t.T("status.always")
	case !changes:
		return t.T("status.never")
	case active:
		return t.T("status.blockingUntil", "when", when((m+step)%core.WeekMinutes, m))
	}
	return t.T("status.openUntil", "when", when((m+step)%core.WeekMinutes, m))
}

// Why says what one list decides about a site, the list called list.
func (t *Texts) Why(v core.ListVerdict, list string) string {
	block, exception := core.Display(v.Block), core.Display(v.Exception)
	switch {
	case !v.Active:
		return t.T("why.inactive", "list", list)
	case v.Block == "":
		return t.T("why.noRule", "list", list)
	case v.Blocks && v.Exception != "":
		return t.T("why.blocksOver", "list", list, "rule", block, "exception", exception)
	case v.Blocks:
		return t.T("why.blocks", "list", list, "rule", block)
	}
	return t.T("why.excepted", "list", list, "rule", block, "exception", exception)
}

// RuleError says why typed text is not a rule.
func (t *Texts) RuleError(e *core.RuleError) string {
	switch e.Code {
	case "empty", "whitespace", "path", "internal-wildcard":
		return t.T("rule." + e.Code)
	case "unknown-tld":
		return t.T("rule.unknown-tld", "tld", e.Detail)
	case "protected":
		return t.T("rule.protected", "domains", t.Join(e.Domains))
	}
	return t.T("rule.not-a-domain")
}

// Reason says why a change needs the padlock.
func (t *Texts) Reason(r core.UnlockReason) string {
	items := t.ruleNames(r.Items)
	if r.Kind == "unblocks-apps" {
		items = t.Join(r.Items)
	}
	return t.T("reason."+r.Kind, "list", t.ListName(r.List), "items", items, "time", t.Duration(r.Minutes))
}

// ruleNames shows up to three rules, and how many more there are.
func (t *Texts) ruleNames(rules []string) string {
	shown := []string{}
	for _, r := range rules[:min(3, len(rules))] {
		shown = append(shown, core.Display(r))
	}
	s := strings.Join(shown, t.T("join.sep"))
	if len(rules) > 3 {
		s = t.T("reason.more", "items", s, "n", len(rules)-3)
	}
	return s
}

// StatusDetail is the line under the status, from the service or development mode.
func (t *Texts) StatusDetail(st store.Status) string {
	switch st.Code {
	case "services":
		if f := strings.Fields(strings.Join(st.Args, " ")); len(f) == 3 && f[1] == "of" {
			return t.T("detail.services", "count", f[0], "total", f[2])
		}
		return t.T("detail.services", "count", strings.Join(st.Args, " "), "total", "?")
	case "trial":
		return t.T("detail.trial", "where", strings.Join(st.Args, ", "))
	case "practice", "no-answer", "resolver-down":
		return t.T("detail." + st.Code)
	}
	return st.Detail
}

// Checks are this computer's protections, with their titles and details in the
// language.
func (t *Texts) Checks() []protect.Check {
	out := protect.Status()
	for i, c := range out {
		title := "check." + c.Key
		if c.Key == "firewall" && runtime.GOOS == "windows" {
			title = "check.firewall.windows"
		}
		out[i].Title = t.T(title)
		switch c.Code {
		case "on":
			out[i].Detail = t.Join(c.Items)
		case "missing-for":
			out[i].Detail = t.T("check.missing-for", "items", t.Join(c.Items))
		case "files-missing":
			out[i].Detail = t.T("check.files-missing", "n", c.Count, "total", c.Total)
		case "":
		default:
			out[i].Detail = t.T("check." + c.Code)
		}
	}
	return out
}
