package core

// Cold Turkey export files (.ctbbl): import into a policy.

import (
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"extrablocker/locale/lang"
)

type ImportedList struct {
	Name                                     string
	Blocks, Exceptions, ColdTurkeyOnly, Apps int
}

type ImportReport struct {
	Lists   []ImportedList
	Skipped []string
}

var reListNumber = regexp.MustCompile(`^\s*\d+\.\s*`)

func ImportColdTurkey(data []byte) (Policy, ImportReport, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return Policy{}, ImportReport{}, errors.New(lang.T("import.notJSON"))
	}
	names := make([]string, 0, len(raw))
	for k := range raw {
		names = append(names, k)
	}
	sort.Strings(names)
	p := Policy{Version: 1, Lists: []List{}}
	var report ImportReport
	for _, name := range names {
		var block map[string]any
		if err := json.Unmarshal(raw[name], &block); err != nil {
			return Policy{}, report, errors.New(lang.T("import.badList", "name", name))
		}
		enabledValue, ok := block["enabled"]
		if !ok {
			enabledValue = "false"
		}
		enabled, err := parseBool(enabledValue, name)
		if err != nil {
			return Policy{}, report, err
		}
		kind, _ := block["type"].(string)
		if kind == "" {
			kind = "continuous"
		}
		if !enabled {
			report.Skipped = append(report.Skipped, lang.T("import.off", "name", name))
			continue
		}
		var schedule []Period
		switch kind {
		case "continuous":
			schedule = []Period{AllDay()}
		case "scheduled":
			ivs, err := parseIntervals(block["schedule"], name)
			if err != nil {
				return Policy{}, report, err
			}
			schedule = PeriodsFromWeekIntervals(ivs)
		default:
			return Policy{}, report, errors.New(lang.T("import.kind", "name", name, "kind", kind))
		}
		web, err := stringList(block["web"], name, "web")
		if err != nil {
			return Policy{}, report, err
		}
		exc, err := stringList(block["exceptions"], name, "exceptions")
		if err != nil {
			return Policy{}, report, err
		}
		blocks, exceptions, only := []string{}, []string{}, []string{}
		for _, r := range web {
			pr, perr := Parse(r)
			switch {
			case perr != nil:
				only = append(only, r)
			case len(ProtectedHits(pr.Base)) > 0:
				only = append(only, r)
			case !contains(blocks, pr.Text):
				blocks = append(blocks, pr.Text)
			}
		}
		for _, r := range exc {
			pr, perr := Parse(r)
			if perr != nil {
				only = append(only, r)
			} else if !contains(exceptions, pr.Text) {
				exceptions = append(exceptions, pr.Text)
			}
		}
		apps := 0
		if a, ok := block["apps"].([]any); ok {
			apps = len(a)
		}
		display := DisplayName(name)
		l := List{ID: p.NewListID(), Name: display, Color: PaletteColor(len(p.Lists)), Blocks: blocks,
			Exceptions: exceptions, Apps: []AppRule{}, Schedule: schedule, ColdTurkeyOnly: only}
		p.Lists = append(p.Lists, l)
		report.Lists = append(report.Lists, ImportedList{display, len(blocks), len(exceptions), len(only), apps})
	}
	return p, report, nil
}

// DisplayName drops Cold Turkey's ordering number: "1. Distractions" → "Distractions".
func DisplayName(name string) string {
	if loc := reListNumber.FindStringIndex(name); loc != nil && loc[1] < len(name) {
		return name[loc[1]:]
	}
	return name
}

func parseBool(v any, name string) (bool, error) {
	switch x := v.(type) {
	case bool:
		return x, nil
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "true":
			return true, nil
		case "false":
			return false, nil
		}
	case float64:
		if x == 0 || x == 1 {
			return x == 1, nil
		}
	}
	return false, errors.New(lang.T("import.bool", "name", name))
}

func stringList(v any, name, field string) ([]string, error) {
	if v == nil {
		return nil, nil
	}
	arr, ok := v.([]any)
	if !ok {
		return nil, errors.New(lang.T("import.notList", "name", name+"."+field))
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		s, ok := item.(string)
		if !ok {
			return nil, errors.New(lang.T("import.notText", "name", name+"."+field))
		}
		out = append(out, s)
	}
	return out, nil
}

func parseIntervals(v any, name string) ([][2]int, error) {
	arr, ok := v.([]any)
	if !ok {
		return nil, errors.New(lang.T("import.schedule", "name", name))
	}
	var out [][2]int
	for _, item := range arr {
		d, ok := item.(map[string]any)
		if !ok {
			return nil, errors.New(lang.T("import.time", "name", name))
		}
		if br, ok := d["break"].(string); ok && br != "" && br != "none" {
			return nil, errors.New(lang.T("import.breaks", "name", name))
		}
		s, err := point(d["startTime"], name)
		if err != nil {
			return nil, err
		}
		e, err := point(d["endTime"], name)
		if err != nil {
			return nil, err
		}
		if s == e {
			return nil, errors.New(lang.T("import.empty", "name", name))
		}
		if s < e {
			out = append(out, [2]int{s, e})
			continue
		}
		if s < WeekMinutes {
			out = append(out, [2]int{s, WeekMinutes})
		}
		if e > 0 {
			out = append(out, [2]int{0, e})
		}
	}
	return out, nil
}

func point(v any, name string) (int, error) {
	s, ok := v.(string)
	if !ok {
		return 0, errors.New(lang.T("import.pointText", "name", name))
	}
	parts := strings.Split(s, ",")
	if len(parts) != 3 {
		return 0, errors.New(lang.T("import.pointFormat", "point", s, "name", name))
	}
	var n [3]int
	for i, part := range parts {
		x, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil {
			return 0, errors.New(lang.T("import.pointFormat", "point", s, "name", name))
		}
		n[i] = x
	}
	day, hour, minute := n[0], n[1], n[2]
	if day < 0 || day > 7 || hour < 0 || hour > 23 || minute < 0 || minute > 59 {
		return 0, errors.New(lang.T("import.pointWeek", "point", s, "name", name))
	}
	if day == 7 && (hour != 0 || minute != 0) {
		return 0, errors.New(lang.T("import.weekEnd", "name", name))
	}
	return day*1440 + hour*60 + minute, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
