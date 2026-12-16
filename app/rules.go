package main

// A list's domain rules (Websites and the list on DNS protection): adding and removing
// them, what typed text will mean, and why an address is blocked (Overview).

import (
	"errors"
	"slices"
	"strings"
	"time"

	"extrablocker/core"
)

type Rule struct {
	Text, Display string
	Broad         bool
}

func ruleItems(texts []string) []Rule {
	out := []Rule{}
	for _, t := range texts {
		out = append(out, Rule{Text: t, Display: core.Display(t), Broad: core.IsBroad(t)})
	}
	return out
}

// rulesOf is where a list keeps its blocks, or its exceptions.
func rulesOf(l *core.List, exception bool) *[]string {
	if exception {
		return &l.Exceptions
	}
	return &l.Blocks
}

func (a *App) AddRule(id, input string, exception bool) Result {
	r, rerr := core.ParseUserInput(input)
	if rerr != nil {
		return Result{Message: lang().texts.RuleError(rerr)}
	}
	msg := T("msg.ruleAdded", "rule", core.Display(r.Text))
	if exception {
		msg = T("msg.exceptionAdded", "rule", core.Display(r.Text))
	}
	return a.changeList(id, func(l *core.List) error {
		rules := rulesOf(l, exception)
		if slices.Contains(*rules, r.Text) {
			return errors.New(T("msg.exists", "name", core.Display(r.Text)))
		}
		*rules = append([]string{r.Text}, *rules...) // the newest first
		return nil
	}, msg)
}

func (a *App) RemoveRule(id, text string, exception bool) Result {
	return a.changeList(id, func(l *core.List) error {
		rules := rulesOf(l, exception)
		i := slices.Index(*rules, text)
		if i < 0 {
			return errors.New(T("msg.noRule"))
		}
		*rules = slices.Delete(*rules, i, i+1)
		return nil
	}, T("msg.ruleRemoved", "rule", core.Display(text)))
}

// Hint describes what typed text will mean, while typing.
func (a *App) Hint(input string, exception bool) Result {
	if strings.TrimSpace(input) == "" {
		return Result{OK: true}
	}
	r, rerr := core.ParseUserInput(input)
	if rerr != nil {
		return Result{Message: lang().texts.RuleError(rerr)}
	}
	switch r.Kind {
	case core.RuleAll:
		return Result{OK: !exception, Message: T("hint.all")}
	case core.RuleTLD:
		return Result{OK: false, Message: T("hint.tld", "tld", r.Base)}
	}
	msg := T("hint.domain", "rule", core.Display(r.Text))
	switch r.NoteCode {
	case "covered":
		msg += " " + T("hint.covered", "typed", r.NoteFrom, "rule", core.Display(r.Text))
	case "stars":
		msg += " " + T("hint.stars")
	}
	return Result{OK: true, Message: msg}
}

type Why struct {
	Valid, Blocked  bool
	Summary, Change string
	Lines           []string
}

// Why says whether an address is blocked right now, and by which lists.
func (a *App) Why(input string) Why {
	host, ok := core.NormalizeHost(input)
	if !ok {
		return Why{}
	}
	p, err := a.load()
	if err != nil {
		return Why{}
	}
	now := time.Now()
	a.mu.Lock()
	a.endSim()
	simulated := a.sim != "" && a.sim != "now"
	minute := core.MinuteOfWeek(now)
	if simulated {
		minute = a.minute()
	}
	a.mu.Unlock()
	d := core.Evaluate(host, p, minute)
	var current core.Decision
	for _, v := range d.Verdicts {
		if !v.List.Paused(now) {
			current.Verdicts = append(current.Verdicts, v)
		}
	}
	w := Why{Valid: true, Blocked: current.Blocked()}
	if w.Blocked {
		var by []string
		for _, name := range current.BlockedBy() {
			by = append(by, lang().texts.ListName(name))
		}
		w.Summary = T("why.blocked", "host", core.Display(host), "lists", Join(by))
	} else {
		w.Summary = T("why.allowed", "host", core.Display(host))
	}
	if !simulated {
		if next, ok := nextDomainChange(d, now, w.Blocked); ok {
			key := "status.openUntil"
			if w.Blocked {
				key = "status.blockingUntil"
			}
			w.Change = T(key, "when", DayAndClock(core.MinuteOfWeek(next)))
		}
	}
	for _, v := range current.Verdicts {
		w.Lines = append(w.Lines, lang().texts.Why(v, listName(v.List)))
	}
	return w
}

// nextDomainChange follows the combined schedule, including lists that are paused
// now but may resume later. Match the rules once, then inspect only the matching
// lists. Walking real minutes handles a skipped or repeated local hour.
func nextDomainChange(d core.Decision, now time.Time, blocked bool) (time.Time, bool) {
	type schedule struct {
		list     core.List
		coverage core.Coverage
	}
	var schedules []schedule
	for _, v := range d.Verdicts {
		if v.Matches && v.List.PausedUntil != core.PausedForever {
			schedules = append(schedules, schedule{v.List, core.CoverageOf(v.List.Schedule)})
		}
	}
	if len(schedules) == 0 {
		return time.Time{}, false
	}
	start := now.Truncate(time.Minute)
	end := start.AddDate(0, 0, 7)
	for at := start.Add(time.Minute); !at.After(end); at = at.Add(time.Minute) {
		m := core.MinuteOfWeek(at)
		next := false
		for i := range schedules {
			s := &schedules[i]
			if s.coverage[m] && !s.list.Paused(at) {
				next = true
				break
			}
		}
		if next != blocked {
			return at, true
		}
	}
	return time.Time{}, false
}
