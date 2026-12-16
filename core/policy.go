// Package core is the platform-independent heart of ExtraBlocker: the policy
// document, domain rules, schedules, the padlock rules, the Cold Turkey format and
// the text format. The service, the command and the app share the policy's JSON form,
// in its file and over the socket.
package core

import (
	"cmp"
	"crypto/rand"
	"fmt"
	"slices"

	"extrablocker/locale/lang"
)

type Policy struct {
	Version int    `json:"version"`
	Lists   []List `json:"lists"`
}

type List struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Color      string    `json:"color"`
	Blocks     []string  `json:"blocks"`     // canonical rule texts: "youtube.com", "*.se", "*"
	Exceptions []string  `json:"exceptions"` // scoped to this list, like a Cold Turkey exception
	Apps       []AppRule `json:"apps"`
	Schedule   []Period  `json:"schedule"`
	// Entries imported from Cold Turkey that DNS cannot express. Shown, never exported.
	ColdTurkeyOnly []string `json:"coldTurkeyOnly"`
	// "" for ordinary lists, "dns" for the DNS services list.
	Purpose string `json:"purpose,omitempty"`
	// PausedUntil (Unix seconds): until then the list blocks nothing. Pausing needs
	// the padlock and always ends by itself. A Cold Turkey import leaves it out.
	PausedUntil int64 `json:"pausedUntil,omitempty"`
}

// Period is a weekly period. Days: 0 = Sunday ... 6 = Saturday. Start 0..1439,
// end 1..1440 minutes of the day. An end before the start runs past midnight.
type Period struct {
	ID    string `json:"id"`
	Days  []int  `json:"days"`
	Start int    `json:"start"`
	End   int    `json:"end"`
}

type AppKind string

const (
	KindSigningID AppKind = "signingID" // team ID + bundle ID: one specific app
	KindTeamID    AppKind = "teamID"    // every app from one developer
	KindPath      AppKind = "path"      // apps inside a wrapper such as CrossOver
	KindUnsigned  AppKind = "unsigned"  // only that exact binary
	KindPlatform  AppKind = "platform"  // one of Apple's own apps (no team ID), by bundle ID
)

type AppRule struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Kind     AppKind `json:"kind"`
	TeamID   string  `json:"teamID,omitempty"`
	BundleID string  `json:"bundleID,omitempty"`
	Path     string  `json:"path,omitempty"`
	Cask     string  `json:"cask,omitempty"`
}

// Key is the app's stable identity, used to compare policies.
func (a AppRule) Key() string {
	switch a.Kind {
	case KindSigningID:
		return "signing:" + cmp.Or(a.TeamID, "?") + ":" + cmp.Or(a.BundleID, "?")
	case KindTeamID:
		return "team:" + cmp.Or(a.TeamID, "?")
	case KindPath:
		return "path:" + cmp.Or(a.Path, a.Name)
	case KindPlatform:
		return "platform:" + cmp.Or(a.BundleID, "?")
	default:
		return "unsigned:" + cmp.Or(a.Path, a.BundleID, a.Name)
	}
}

// sameAs says whether b blocks the same app as a. The Key alone does not: it falls back on
// the name when there is no path, and a path rule without its path blocks nothing.
func (a AppRule) sameAs(b AppRule) bool {
	return a.Kind == b.Kind && a.Key() == b.Key() && (a.Robust() || a.Path == b.Path)
}

// Robust says whether the rule follows the app's signature, so that a copy with another
// name or in another folder is blocked too.
func (a AppRule) Robust() bool {
	return a.Kind == KindSigningID || a.Kind == KindTeamID || a.Kind == KindPlatform
}

func NewID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%X-%X-%X-%X-%X", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func NewPeriod(days []int, start, end int) Period {
	return Period{ID: NewID(), Days: sortedUnique(days), Start: start, End: end}
}

func AllDay() Period { return NewPeriod([]int{0, 1, 2, 3, 4, 5, 6}, 0, 1440) }

func (p Period) Overnight() bool { return p.End < p.Start }

func (p Period) Valid() bool {
	if len(p.Days) == 0 || p.Start < 0 || p.Start > 1439 || p.End < 1 || p.End > 1440 || p.Start == p.End {
		return false
	}
	for _, d := range p.Days {
		if d < 0 || d > 6 {
			return false
		}
	}
	return true
}

func NewList(id, name, color string) List {
	return List{ID: id, Name: name, Color: color, Blocks: []string{}, Exceptions: []string{},
		Apps: []AppRule{}, Schedule: []Period{AllDay()}, ColdTurkeyOnly: []string{}}
}

// ListName is a list's name as people read it. The DNS services list and the list a new
// installation starts with have theirs in the program's language, until they are renamed.
func ListName(name string) string {
	switch name {
	case DNSListName:
		return lang.T("list.dns")
	case DefaultListName:
		return lang.T("list.default")
	}
	return name
}

// rules is where a list keeps its blocks, or its exceptions.
func (l *List) rules(exception bool) *[]string {
	if exception {
		return &l.Exceptions
	}
	return &l.Blocks
}

// AddRule puts a rule first among the list's blocks, or its exceptions. It says no when
// the rule is there already.
func (l *List) AddRule(text string, exception bool) bool {
	rules := l.rules(exception)
	if slices.Contains(*rules, text) {
		return false
	}
	*rules = slices.Insert(*rules, 0, text)
	return true
}

// RemoveRule takes a rule out of the list's blocks, or its exceptions. It says no when the
// rule is not there.
func (l *List) RemoveRule(text string, exception bool) bool {
	rules := l.rules(exception)
	i := slices.Index(*rules, text)
	if i < 0 {
		return false
	}
	*rules = slices.Delete(*rules, i, i+1)
	return true
}

// Find returns the list with this id, or nil.
func (p *Policy) Find(id string) *List {
	for i := range p.Lists {
		if p.Lists[i].ID == id {
			return &p.Lists[i]
		}
	}
	return nil
}

// RemoveList takes the list with this id out of the policy.
func (p *Policy) RemoveList(id string) {
	p.Lists = slices.DeleteFunc(p.Lists, func(l List) bool { return l.ID == id })
}

func (p Policy) NewListID() string {
	for n := len(p.Lists) + 1; ; n++ {
		if id := fmt.Sprintf("list-%d", n); p.Find(id) == nil {
			return id
		}
	}
}

// Clone makes a deep copy, so edits never reach the original.
func (p Policy) Clone() Policy {
	out := Policy{Version: p.Version, Lists: make([]List, len(p.Lists))}
	for i, l := range p.Lists {
		c := l
		c.Blocks = append([]string{}, l.Blocks...)
		c.Exceptions = append([]string{}, l.Exceptions...)
		c.Apps = append([]AppRule{}, l.Apps...)
		c.ColdTurkeyOnly = append([]string{}, l.ColdTurkeyOnly...)
		c.Schedule = make([]Period, len(l.Schedule))
		for j, s := range l.Schedule {
			s.Days = append([]int{}, s.Days...)
			c.Schedule[j] = s
		}
		out.Lists[i] = c
	}
	return out
}

// Normalize makes nil slices empty, so that the JSON has no null, and sorts days.
func (p *Policy) Normalize() {
	if p.Version == 0 {
		p.Version = 1
	}
	if p.Lists == nil {
		p.Lists = []List{}
	}
	for i := range p.Lists {
		l := &p.Lists[i]
		if l.Blocks == nil {
			l.Blocks = []string{}
		}
		if l.Exceptions == nil {
			l.Exceptions = []string{}
		}
		if l.Apps == nil {
			l.Apps = []AppRule{}
		}
		if l.Schedule == nil {
			l.Schedule = []Period{}
		}
		if l.ColdTurkeyOnly == nil {
			l.ColdTurkeyOnly = []string{}
		}
		for j := range l.Schedule {
			l.Schedule[j].Days = sortedUnique(l.Schedule[j].Days)
			if l.Schedule[j].ID == "" {
				l.Schedule[j].ID = NewID()
			}
		}
	}
}

func sortedUnique(days []int) []int {
	out := append([]int{}, days...)
	slices.Sort(out)
	return slices.Compact(out)
}

var palette = []string{"#D23A2A", "#A86400", "#5B4BD6", "#0E8A8F", "#1F8A4C", "#2563D6", "#C2185B", "#4A4F55"}

// PaletteColor is the color of list number i, counted from 0.
func PaletteColor(i int) string { return palette[i%len(palette)] }
