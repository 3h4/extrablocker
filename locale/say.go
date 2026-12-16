package locale

// The words for what the app and the command both show: lists, times and why a site is
// blocked, from the texts in lang/. Those for a rule that is refused and for the padlock's
// reasons are in core, which the service uses too, and those for the protection's state in
// protect.

import (
	"strconv"
	"strings"
	"time"

	"extrablocker/core"
)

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

// Why says what one list decides about a site.
func (t *Texts) Why(v core.ListVerdict) string {
	list, block, exception := core.ListName(v.List.Name), core.Display(v.Block), core.Display(v.Exception)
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

// Period is one time in a schedule: "Weekdays 22:00-06:00 (next day)". The days run in the
// order of week, and clock writes a minute of the day.
func (t *Texts) Period(p core.Period, week []int, clock func(minute int) string) string {
	days := t.days(p.Days, week)
	if p.Start == 0 && p.End == 1440 {
		return t.T("sched.allDay", "days", days)
	}
	key := "sched.period"
	if p.Overnight() {
		key = "sched.periodNext"
	}
	return t.T(key, "days", days, "from", clock(p.Start), "to", clock(p.End))
}

// days names a set of days: every day, weekdays, weekends, or the days one by one with
// runs of three or more by their ends.
func (t *Texts) days(days, week []int) string {
	set := map[int]bool{}
	for _, d := range days {
		set[d] = true
	}
	switch {
	case len(set) == 7:
		return t.T("sched.everyDay")
	case len(set) == 5 && !set[0] && !set[6]:
		return t.T("sched.weekdays")
	case len(set) == 2 && set[0] && set[6]:
		return t.T("sched.weekends")
	}
	return strings.Join(core.NameDays(days, week, t.Day, func(from, to string) string {
		return t.T("sched.dayRange", "from", from, "to", to)
	}), t.T("join.sep"))
}

// Day is a weekday's short name, 0 being Sunday.
func (t *Texts) Day(d int) string { return t.T("day." + strconv.Itoa(d)) }
