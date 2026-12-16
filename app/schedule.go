package main

// Schedules: the week of every list (Overview) and a list's week editor (Schedule). The
// editor works in minutes of the week, 0 being Sunday 00:00, and Go turns a drawn week
// into periods (core.PeriodsFromWeekIntervals).

import (
	"errors"
	"slices"
	"time"

	"extrablocker/core"
)

type PeriodDTO struct {
	ID         string
	Days       []int
	Start, End string
}

func periodDTO(p core.Period) PeriodDTO {
	return PeriodDTO{ID: p.ID, Days: p.Days, Start: core.Clock(p.Start), End: core.Clock(p.End)}
}

type WeekRow struct {
	ID, Name, Color string
	Days            [][][2]int // per day from Sunday, blocked [start, end) minutes
}

// Weeks is the week of every ordinary list, for the chart on Overview.
func (a *App) Weeks() []WeekRow {
	p, err := a.load()
	if err != nil {
		return nil
	}
	var out []WeekRow
	for _, l := range p.Lists {
		if l.Purpose != "" {
			continue
		}
		c := core.CoverageOf(l.Schedule)
		row := WeekRow{ID: l.ID, Name: core.ListName(l.Name), Color: l.Color}
		for d := 0; d < 7; d++ {
			row.Days = append(row.Days, daySegments(c, d))
		}
		out = append(out, row)
	}
	return out
}

// daySegments is when a day is blocked, as [start, end) minutes of the day.
func daySegments(c core.Coverage, day int) [][2]int {
	var segs [][2]int
	minutes := c[day*1440 : (day+1)*1440]
	for m := 0; m < 1440; {
		if !minutes[m] {
			m++
			continue
		}
		start := m
		for m < 1440 && minutes[m] {
			m++
		}
		segs = append(segs, [2]int{start, m})
	}
	return segs
}

// NowMinute is the minute of the week the lists are shown at: now, or the simulated one.
func (a *App) NowMinute() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	m, _ := a.minute(time.Now())
	return m
}

// WeekPeriods turns a drawn week into the list of times the list editor shows: days
// with the same times grouped, an evening and the next morning joined.
func (a *App) WeekPeriods(intervals [][2]int) []PeriodDTO {
	out := []PeriodDTO{}
	for _, p := range core.PeriodsFromWeekIntervals(intervals) {
		out = append(out, periodDTO(p))
	}
	return out
}

// SaveWeek saves a list's schedule drawn in the week editor. Like every schedule
// change it needs the padlock (store.Commit checks).
func (a *App) SaveWeek(id string, intervals, original [][2]int) Result {
	periods := core.PeriodsFromWeekIntervals(intervals) // never nil, and kept inside the week
	return a.changeList(id, func(l *core.List) error {
		// Unrelated rule edits can safely coexist with this draft.
		if !slices.Equal(core.WeekIntervals(l.Schedule), original) {
			return errors.New(T("msg.stale"))
		}
		l.Schedule = periods
		return nil
	}, T("msg.scheduleSaved"))
}
