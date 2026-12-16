package core

// Which changes need the padlock (an administrator).
//
// Free, with no password: adding a concrete domain, adding an app, creating a list,
// renaming. Everything else needs the padlock: removing anything, any exception
// change, any schedule change, deleting a list, and broad rules ("*" or a whole
// top-level domain). The service runs the same check and never trusts a client.

import (
	"slices"
	"strings"

	"extrablocker/locale/lang"
)

// UnlockReason is one change that needs the padlock. Items are rule texts, or app names
// for "unblocks-apps". Minutes is how much the schedule's week changes.
type UnlockReason struct {
	Kind    string // list-removed, removes-blocks, adds-exceptions, removes-exceptions, unblocks-apps, paused, schedule-less, schedule-changed, adds-broad, new-list-broad
	List    string
	Items   []string
	Minutes int
}

// UnlockReasons lists the changes from old to new that need the padlock.
func UnlockReasons(old, new Policy) []UnlockReason {
	var reasons []UnlockReason
	add := func(kind, list string, items []string, minutes int) {
		reasons = append(reasons, UnlockReason{Kind: kind, List: list, Items: items, Minutes: minutes})
	}
	for _, o := range old.Lists {
		n := new.Find(o.ID)
		if n == nil {
			add("list-removed", o.Name, nil, 0)
			continue
		}
		if removed := missing(o.Blocks, n.Blocks); len(removed) > 0 {
			add("removes-blocks", n.Name, removed, 0)
		}
		if added := missing(n.Exceptions, o.Exceptions); len(added) > 0 {
			add("adds-exceptions", n.Name, added, 0)
		}
		if removed := missing(o.Exceptions, n.Exceptions); len(removed) > 0 {
			add("removes-exceptions", n.Name, removed, 0)
		}
		var gone []string
		for _, a := range o.Apps {
			if !slices.ContainsFunc(n.Apps, a.sameAs) {
				gone = append(gone, a.Name)
			}
		}
		if len(gone) > 0 {
			add("unblocks-apps", n.Name, gone, 0)
		}
		// Whatever type the list says it has: the next change can take that back for free.
		if n.PausedUntil > o.PausedUntil {
			add("paused", n.Name, nil, 0)
		}
		oc, nc := CoverageOf(o.Schedule), CoverageOf(n.Schedule)
		if lost := oc.Missing(nc); lost > 0 {
			add("schedule-less", n.Name, nil, lost)
		} else if gained := nc.Missing(oc); gained > 0 {
			add("schedule-changed", n.Name, nil, gained)
		}
		if broad := broadIn(missing(n.Blocks, o.Blocks)); len(broad) > 0 {
			add("adds-broad", n.Name, broad, 0)
		}
	}
	for _, n := range new.Lists {
		if broad := broadIn(n.Blocks); len(broad) > 0 && old.Find(n.ID) == nil {
			add("new-list-broad", n.Name, broad, 0)
		}
	}
	return reasons
}

// broadIn are the rules that block everything or a whole top-level domain.
func broadIn(rules []string) []string {
	var broad []string
	for _, r := range rules {
		if IsBroad(r) {
			broad = append(broad, r)
		}
	}
	return broad
}

// ReasonsRequiringUnlock is UnlockReasons in the program's language.
func ReasonsRequiringUnlock(old, new Policy) []string {
	var out []string
	for _, r := range UnlockReasons(old, new) {
		out = append(out, r.Text())
	}
	return out
}

// Text is the reason in the program's language (lang.Use).
func (r UnlockReason) Text() string {
	t := lang.Current()
	items := upToThree(r.Items)
	if r.Kind == "unblocks-apps" {
		items = t.Join(r.Items)
	}
	return t.T("reason."+r.Kind, "list", ListName(r.List), "items", items, "time", t.Duration(r.Minutes))
}

// upToThree names at most three rules, and says how many more there are.
func upToThree(rules []string) string {
	t := lang.Current()
	var shown []string
	for _, r := range rules[:min(3, len(rules))] {
		shown = append(shown, Display(r))
	}
	s := strings.Join(shown, t.T("join.sep"))
	if len(rules) > 3 {
		s = t.T("reason.more", "items", s, "n", len(rules)-3)
	}
	return s
}

// Validate lists problems that make a policy unacceptable whatever the padlock says.
func Validate(p Policy) []string {
	var problems []string
	ids := map[string]bool{}
	for _, l := range p.Lists {
		if ids[l.ID] {
			problems = append(problems, lang.T("policy.sameID", "id", l.ID))
		}
		ids[l.ID] = true
		if strings.TrimSpace(l.Name) == "" {
			problems = append(problems, lang.T("policy.noName"))
		}
		check := func(invalid string, rules []string) {
			for _, text := range rules {
				r, err := Parse(text)
				if err != nil {
					problems = append(problems, lang.T(invalid, "list", l.Name, "rule", text, "problem", err.Error()))
					continue
				}
				if r.Text != text {
					problems = append(problems, lang.T("policy.notCanonical", "list", l.Name, "rule", text, "canonical", r.Text))
				}
				if invalid == "policy.invalidBlock" && len(protectedHits(r.Base)) > 0 {
					problems = append(problems, lang.T("policy.protected", "list", l.Name, "rule", text))
				}
			}
		}
		check("policy.invalidBlock", l.Blocks)
		check("policy.invalidException", l.Exceptions)
		for _, s := range l.Schedule {
			if !s.Valid() {
				problems = append(problems, lang.T("policy.badTime", "list", l.Name))
			}
		}
	}
	return problems
}

// missing returns the items of a that are not in b, in a's order.
func missing(a, b []string) []string {
	set := map[string]bool{}
	for _, x := range b {
		set[x] = true
	}
	var out []string
	for _, x := range a {
		if !set[x] {
			out = append(out, x)
		}
	}
	return out
}
