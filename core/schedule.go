package core

// Weekly schedules. Week minutes count from Sunday 00:00, like Cold Turkey's.

import (
	"fmt"
	"slices"
	"time"
)

const WeekMinutes = 7 * 1440

// Coverage marks every blocked minute of the week.
type Coverage []bool

func CoverageOf(periods []Period) Coverage {
	c := make(Coverage, WeekMinutes)
	for _, p := range periods {
		if !p.Valid() {
			continue
		}
		for _, d := range p.Days {
			if p.Overnight() {
				fill(c, d*1440+p.Start, d*1440+1440)
				next := (d + 1) % 7
				fill(c, next*1440, next*1440+p.End)
			} else {
				fill(c, d*1440+p.Start, d*1440+p.End)
			}
		}
	}
	return c
}

func fill(c Coverage, from, to int) {
	for m := from; m < to; m++ {
		c[m] = true
	}
}

func (c Coverage) Count() int {
	n := 0
	for _, v := range c {
		if v {
			n++
		}
	}
	return n
}

// Missing counts minutes covered by c but not by other.
func (c Coverage) Missing(other Coverage) int {
	n := 0
	for i, v := range c {
		if v && !other[i] {
			n++
		}
	}
	return n
}

// Ranges returns the covered stretches as [start, end) week minutes.
func (c Coverage) Ranges() [][2]int {
	var out [][2]int
	for m := 0; m < WeekMinutes; {
		if !c[m] {
			m++
			continue
		}
		start := m
		for m < WeekMinutes && c[m] {
			m++
		}
		out = append(out, [2]int{start, m})
	}
	return out
}

func IsActive(l List, minuteOfWeek int) bool {
	return CoverageOf(l.Schedule)[((minuteOfWeek%WeekMinutes)+WeekMinutes)%WeekMinutes]
}

// PausedForever is the PausedUntil of a list that is off until someone turns it on.
const PausedForever int64 = 1 << 62

// Paused says whether a list is paused at t. The DNS services list never is.
func (l List) Paused(t time.Time) bool {
	return l.Purpose != DNSPurpose && l.PausedUntil > t.Unix()
}

// WithoutPaused is the policy as it blocks at t: the lists paused then left out. Every
// place that blocks (the resolver, Santa, closing apps) goes through it.
func WithoutPaused(p Policy, t time.Time) Policy {
	lists := make([]List, 0, len(p.Lists))
	for _, l := range p.Lists {
		if !l.Paused(t) {
			lists = append(lists, l)
		}
	}
	p.Lists = lists
	return p
}

func MinuteOfWeek(t time.Time) int {
	return int(t.Weekday())*1440 + t.Hour()*60 + t.Minute()
}

// MinutesUntilChange is how long until the list switches between blocking and open.
func MinutesUntilChange(l List, from int) (int, bool) {
	c := CoverageOf(l.Schedule)
	n := c.Count()
	if n == 0 || n == WeekMinutes {
		return 0, false
	}
	now := c[from%WeekMinutes]
	for step := 1; step <= WeekMinutes; step++ {
		if c[(from+step)%WeekMinutes] != now {
			return step, true
		}
	}
	return 0, false
}

type segment struct{ day, start, end int }

// PeriodsFromWeekIntervals groups days with the same times and joins an evening and
// the following early morning into one overnight period, but only for a real night
// (evening after noon, morning before noon).
func PeriodsFromWeekIntervals(intervals [][2]int) []Period {
	c := make(Coverage, WeekMinutes)
	for _, iv := range intervals {
		if iv[1] > iv[0] {
			fill(c, max(0, iv[0]), min(WeekMinutes, iv[1]))
		}
	}
	var segs []segment
	for _, r := range c.Ranges() {
		for s := r[0]; s < r[1]; {
			day := s / 1440
			dayEnd := min(r[1], (day+1)*1440)
			segs = append(segs, segment{day, s - day*1440, dayEnd - day*1440})
			s = dayEnd
		}
	}
	used := make([]bool, len(segs))
	joined := map[int]segment{}
	for i, a := range segs {
		if a.end != 1440 || a.start < 720 || used[i] {
			continue
		}
		next := (a.day + 1) % 7
		for j, b := range segs {
			if !used[j] && j != i && b.day == next && b.start == 0 && b.end <= 720 {
				used[i], used[j] = true, true
				joined[i] = segment{a.day, a.start, b.end}
				break
			}
		}
	}
	var pieces []segment
	for i, s := range segs {
		if j, ok := joined[i]; ok {
			pieces = append(pieces, j)
		} else if !used[i] {
			pieces = append(pieces, s)
		}
	}
	type group struct {
		start, end int
		days       []int
	}
	var order []string
	groups := map[string]*group{}
	for _, p := range pieces {
		key := fmt.Sprintf("%d-%d", p.start, p.end)
		if groups[key] == nil {
			order = append(order, key)
			groups[key] = &group{start: p.start, end: p.end}
		}
		groups[key].days = append(groups[key].days, p.day)
	}
	out := []Period{}
	for _, k := range order {
		g := groups[k]
		out = append(out, NewPeriod(g.days, g.start, g.end))
	}
	return out
}

// WeekIntervals is the week as [start, end) minutes, for drawing it.
func WeekIntervals(periods []Period) [][2]int { return CoverageOf(periods).Ranges() }

// WeekOrder is Monday first, the way the text file and the ISO week read.
var WeekOrder = []int{1, 2, 3, 4, 5, 6, 0}

// NameDays writes a set of days in the order of a week: a run of three or more by its
// ends with span, the others one by one with name.
func NameDays(days, week []int, name func(d int) string, span func(from, to string) string) []string {
	var parts []string
	for i := 0; i < len(week); i++ {
		from := i
		for i < len(week) && slices.Contains(days, week[i]) {
			i++
		}
		if i-from >= 3 {
			parts = append(parts, span(name(week[from]), name(week[i-1])))
			continue
		}
		for _, d := range week[from:i] {
			parts = append(parts, name(d))
		}
	}
	return parts
}

// Clock is a minute of the day with 24 hours, 24:00 at its end.
func Clock(minute int) string { return fmt.Sprintf("%02d:%02d", (minute/60)%25, minute%60) }
