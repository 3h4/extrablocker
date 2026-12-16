package core

// Which changes need the padlock (an administrator).
//
// Free, with no password: adding a concrete domain, adding an app, creating a list,
// renaming. Everything else needs the padlock: removing anything, any exception
// change, any schedule change, deleting a list, and broad rules ("*" or a whole
// top-level domain). The service runs the same check and never trusts a client.

import (
	"strings"

	"extrablocker/locale/lang"
)

// UnlockReason is one change that needs the padlock, as data, so that the app can
// say it in the person's language. Items are rule texts, or app names for
// "unblocks-apps". Minutes is how much the schedule's week changes.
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
		n := (&new).Find(o.ID)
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
		newKeys := map[string]bool{}
		for _, a := range n.Apps {
			newKeys[a.Key()] = true
		}
		var gone []string
		for _, a := range o.Apps {
			if !newKeys[a.Key()] {
				gone = append(gone, a.Name)
			}
		}
		if len(gone) > 0 {
			add("unblocks-apps", n.Name, gone, 0)
		}
		if n.PausedUntil > o.PausedUntil && n.Purpose != DNSPurpose {
			add("paused", n.Name, nil, 0)
		}
		oc, nc := CoverageOf(o.Schedule), CoverageOf(n.Schedule)
		if lost := oc.Missing(nc); lost > 0 {
			add("schedule-less", n.Name, nil, lost)
		} else if gained := nc.Missing(oc); gained > 0 {
			add("schedule-changed", n.Name, nil, gained)
		}
		var broad []string
		for _, b := range missing(n.Blocks, o.Blocks) {
			if IsBroad(b) {
				broad = append(broad, b)
			}
		}
		if len(broad) > 0 {
			add("adds-broad", n.Name, broad, 0)
		}
	}
	for _, n := range new.Lists {
		if (&old).Find(n.ID) != nil {
			continue
		}
		var broad []string
		for _, b := range n.Blocks {
			if IsBroad(b) {
				broad = append(broad, b)
			}
		}
		if len(broad) > 0 {
			add("new-list-broad", n.Name, broad, 0)
		}
	}
	return reasons
}

// ReasonsRequiringUnlock is UnlockReasons in the program's language, for the command
// and the service.
func ReasonsRequiringUnlock(old, new Policy) []string {
	var out []string
	for _, r := range UnlockReasons(old, new) {
		out = append(out, r.Text())
	}
	return out
}

// Text is the reason in the program's language (lang.Use), in the words the app uses.
func (r UnlockReason) Text() string {
	t := lang.Current()
	items := names(r.Items)
	if r.Kind == "unblocks-apps" {
		items = t.Join(r.Items)
	}
	list := r.List
	if list == DNSListName {
		list = t.T("list.dns")
	} else if list == DefaultListName {
		list = t.T("list.default")
	}
	if !t.Has("reason." + r.Kind) {
		return list + ": " + r.Kind
	}
	return t.T("reason."+r.Kind, "list", list, "items", items, "time", t.Duration(r.Minutes))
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
					problems = append(problems, lang.T(invalid, "list", l.Name, "rule", text, "problem", err.Message()))
					continue
				}
				if r.Text != text {
					problems = append(problems, lang.T("policy.notCanonical", "list", l.Name, "rule", text, "canonical", r.Text))
				}
				if invalid == "policy.invalidBlock" && len(ProtectedHits(r.Base)) > 0 {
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

// names shows up to three rules, and how many more there are, in the program's
// language.
func names(rules []string) string {
	t := lang.Current()
	shown := []string{}
	for i, r := range rules {
		if i == 3 {
			break
		}
		shown = append(shown, Display(r))
	}
	s := strings.Join(shown, t.T("join.sep"))
	if len(rules) > 3 {
		s = t.T("reason.more", "items", s, "n", len(rules)-3)
	}
	return s
}
