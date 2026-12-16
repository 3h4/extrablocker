// Package core is the platform-independent heart of ExtraBlocker: the policy
// document, domain rules, schedules, the padlock rules, the Cold Turkey format and
// the text format. The service, the command and the app share the policy's JSON form,
// in its file and over the socket.
package core

import (
	"cmp"
	"crypto/rand"
	"fmt"
	"sort"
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
		return "signing:" + orQ(a.TeamID) + ":" + orQ(a.BundleID)
	case KindTeamID:
		return "team:" + orQ(a.TeamID)
	case KindPath:
		return "path:" + cmp.Or(a.Path, a.Name)
	case KindPlatform:
		return "platform:" + orQ(a.BundleID)
	default:
		return "unsigned:" + cmp.Or(a.Path, a.BundleID, a.Name)
	}
}

func (a AppRule) Robust() bool {
	return a.Kind == KindSigningID || a.Kind == KindTeamID || a.Kind == KindPlatform
}

// ProtectedApps are never blocked or closed, by signing identifier: what a person
// needs to get the computer back (Terminal for sudo extrablocker stop, System
// Settings, Activity Monitor).
var ProtectedApps = map[string]string{
	"com.apple.Terminal":          "Terminal",
	"com.apple.systempreferences": "System Settings",
	"com.apple.ActivityMonitor":   "Activity Monitor",
}

// Protected reports whether the rule names one of the ProtectedApps.
func (a AppRule) Protected() bool {
	if a.Kind != KindPlatform && a.Kind != KindSigningID {
		return false
	}
	_, ok := ProtectedApps[a.BundleID]
	return ok
}

func orQ(s string) string {
	if s == "" {
		return "?"
	}
	return s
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

// Find returns the list with this id, or nil.
func (p *Policy) Find(id string) *List {
	for i := range p.Lists {
		if p.Lists[i].ID == id {
			return &p.Lists[i]
		}
	}
	return nil
}

func (p Policy) NewListID() string {
	n := len(p.Lists) + 1
	for {
		id := fmt.Sprintf("list-%d", n)
		if (&p).Find(id) == nil {
			return id
		}
		n++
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
	seen := map[int]bool{}
	out := []int{}
	for _, d := range days {
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	sort.Ints(out)
	return out
}

var Palette = []string{"#D23A2A", "#A86400", "#5B4BD6", "#0E8A8F", "#1F8A4C", "#2563D6", "#C2185B", "#4A4F55"}

func PaletteColor(i int) string {
	n := len(Palette)
	return Palette[((i%n)+n)%n]
}
