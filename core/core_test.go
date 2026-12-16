package core

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func rule(s string) (ParsedRule, bool) {
	r, err := Parse(s)
	return r, err == nil
}

func TestRules(t *testing.T) {
	cases := []struct {
		in, text string
		ok       bool
	}{
		{"youtube.com", "youtube.com", true},
		{"YouTube.COM.", "youtube.com", true},
		{"*.youtube.com", "youtube.com", true},
		{"*youtube.com*", "youtube.com", true},
		{"*.se", "*.se", true},
		{"*", "*", true},
		{"*.*", "*", true},
		{"*.mp3", "", false},
		{"google.com/maps", "", false},
		{"goo*gle.com", "", false},
		{"*keyword*", "", false},
		{"192.168.1.1", "", false},
		{"localhost", "", false},
	}
	for _, c := range cases {
		r, ok := rule(c.in)
		if ok != c.ok || (ok && r.Text != c.text) {
			t.Errorf("Parse(%q) = %q, %v; want %q, %v", c.in, r.Text, ok, c.text, c.ok)
		}
	}
	if r, _ := rule("körkonventet.se"); !strings.HasPrefix(r.Text, "xn--") || Display(r.Text) != "körkonventet.se" {
		t.Errorf("IDN round trip: %q → %q", r.Text, Display(r.Text))
	}
	if _, err := ParseUserInput("apple.com"); err == nil || err.Code != "protected" {
		t.Error("apple.com must be protected")
	}
	if r, err := ParseUserInput("https://youtube.com/"); err != nil || r.Text != "youtube.com" {
		t.Error("scheme and trailing slash are decoration")
	}
	if _, err := ParseUserInput("https://youtube.com/watch?v=1"); err == nil || err.Code != "path" {
		t.Error("a path in user input must be refused, never widened")
	}
	if h, ok := NormalizeHost("https://www.Example.com:443/a?b"); !ok || h != "www.example.com" {
		t.Errorf("NormalizeHost = %q", h)
	}
}

func list(id string, blocks, exceptions []string) List {
	l := NewList(id, strings.ToUpper(id), "#000000")
	l.Blocks, l.Exceptions = blocks, exceptions
	return l
}

func TestDecision(t *testing.T) {
	at := 2*1440 + 14*60
	banking := list("a", []string{"*.se", "www.smhi.se"}, []string{"smhi.se", "sverigesradio.se"})
	p := Policy{Lists: []List{banking}}
	check := func(host string, want bool, why string) {
		t.Helper()
		if Evaluate(host, p, at).Blocked() != want {
			t.Errorf("%s: %s", host, why)
		}
	}
	check("smhi.se", false, "exception under a TLD block")
	check("www.smhi.se", true, "a more specific block beats a broader exception")
	check("aftonbladet.se", true, "TLD block")
	check("example.com", false, "no rule")
	tie := list("t", []string{"x.com"}, []string{"x.com"})
	if Evaluate("x.com", Policy{Lists: []List{tie}}, at).Blocked() {
		t.Error("an exact tie keeps the exception")
	}
	p.Lists = append(p.Lists, list("b", []string{"sverigesradio.se"}, nil))
	check("www.sverigesradio.se", true, "an exception in one list does not open another list")
	evening := list("c", []string{"youtube.com"}, nil)
	evening.Schedule = []Period{NewPeriod([]int{2}, 19*60, 20*60)}
	if Evaluate("youtube.com", Policy{Lists: []List{evening}}, at).Blocked() {
		t.Error("inactive list")
	}
	if !Evaluate("youtube.com", Policy{Lists: []List{evening}}, 2*1440+19*60+30).Blocked() {
		t.Error("active list")
	}
}

func TestSchedule(t *testing.T) {
	night := NewPeriod([]int{1}, 23*60, 5*60+30)
	c := CoverageOf([]Period{night})
	if !c[1*1440+23*60+10] || !c[2*1440+60] || c[2*1440+6*60] {
		t.Error("overnight coverage")
	}
	if !CoverageOf([]Period{NewPeriod([]int{6}, 22*60, 60)})[30] {
		t.Error("Saturday night runs into Sunday")
	}
	var ivs [][2]int
	for d := 0; d < 7; d++ {
		ivs = append(ivs, [2]int{d*1440 + 21*60 + 30, (d + 1) * 1440}, [2]int{d * 1440, d*1440 + 5*60 + 30})
	}
	ps := PeriodsFromWeekIntervals(ivs)
	if len(ps) != 1 || !ps[0].Overnight() || len(ps[0].Days) != 7 {
		t.Errorf("nightly block should be one overnight period, got %v", ps)
	}
	want := make(Coverage, WeekMinutes)
	for _, iv := range ivs {
		fill(want, iv[0], iv[1])
	}
	if !slices.Equal(CoverageOf(ps), want) {
		t.Error("grouping must keep the exact coverage")
	}
	l := NewList("x", "X", "#000000")
	l.Schedule = []Period{NewPeriod([]int{2}, 19*60, 20*60)}
	if m, ok := MinutesUntilChange(l, 2*1440+18*60); !ok || m != 60 {
		t.Errorf("next change = %d", m)
	}
}

func TestPadlock(t *testing.T) {
	base := Policy{Lists: []List{list("d", []string{"youtube.com"}, []string{"sverigesradio.se"})}}
	const wine = "/Users/x/Applications/CrossOver/Diablo.app"
	base.Lists[0].Apps = []AppRule{{ID: "1", Name: "Steam", Kind: KindTeamID, TeamID: "MXGJJ98X76"},
		{ID: "3", Name: "Diablo", Kind: KindPath, Path: wine}, {ID: "4", Name: "Doom", Kind: KindUnsigned, Path: "/Applications/Doom.app"}}
	base.Lists[0].Schedule = []Period{NewPeriod([]int{1, 2}, 9*60, 17*60)}
	edited := func(f func(l *List)) Policy {
		p := base.Clone()
		f(&p.Lists[0])
		return p
	}
	free := func(p Policy) bool { return len(ReasonsRequiringUnlock(base, p)) == 0 }
	cases := []struct {
		name string
		p    Policy
		free bool
	}{
		{"adding a concrete domain", edited(func(l *List) { l.Blocks = append(l.Blocks, "reddit.com") }), true},
		{"adding a whole TLD", edited(func(l *List) { l.Blocks = append(l.Blocks, "*.ru") }), false},
		{"adding everything", edited(func(l *List) { l.Blocks = append(l.Blocks, "*") }), false},
		{"removing a block", edited(func(l *List) { l.Blocks = nil }), false},
		{"adding an exception", edited(func(l *List) { l.Exceptions = append(l.Exceptions, "smhi.se") }), false},
		{"removing an exception", edited(func(l *List) { l.Exceptions = nil }), false},
		{"adding an app", edited(func(l *List) {
			l.Apps = append(l.Apps, AppRule{ID: "2", Name: "Discord", Kind: KindSigningID, TeamID: "53Q6R32WPB", BundleID: "com.hnc.Discord"})
		}), true},
		{"removing an app", edited(func(l *List) { l.Apps = nil }), false},
		{"renaming an app", edited(func(l *List) { l.Apps[1].Name = "Diablo II" }), true},
		{"taking an app's path away", edited(func(l *List) { l.Apps[1].Name, l.Apps[1].Path = wine, "" }), false},
		{"giving an app a kind that blocks nothing", edited(func(l *List) { l.Apps[2].Kind = "?" }), false},
		{"extending a schedule", edited(func(l *List) { l.Schedule[0].End = 18 * 60 }), false},
		{"shortening a schedule", edited(func(l *List) { l.Schedule[0].End = 16 * 60 }), false},
		{"renaming", edited(func(l *List) { l.Name = "Nytt namn" }), true},
	}
	for _, c := range cases {
		if free(c.p) != c.free {
			t.Errorf("%s: free = %v, want %v", c.name, !c.free, c.free)
		}
	}
	deleted := base.Clone()
	deleted.Lists = nil
	if free(deleted) {
		t.Error("deleting a list needs the padlock")
	}
	added := base.Clone()
	added.Lists = append(added.Lists, list("e", []string{"steampowered.com"}, nil))
	if !free(added) {
		t.Error("a new list with concrete rules is free")
	}
	broad := base.Clone()
	broad.Lists = append(broad.Lists, list("e", []string{"*"}, nil))
	if free(broad) {
		t.Error("a new list with * needs the padlock")
	}
	if len(Validate(base)) != 0 {
		t.Errorf("valid policy: %v", Validate(base))
	}
	bad := edited(func(l *List) { l.Blocks = append(l.Blocks, "apple.com") })
	if len(Validate(bad)) == 0 {
		t.Error("a protected domain is refused")
	}
	bad = edited(func(l *List) { l.Blocks = append(l.Blocks, "YouTube.com") })
	if len(Validate(bad)) == 0 {
		t.Error("non-canonical text is refused")
	}
}

func sameMeaning(a, b Policy) bool {
	if len(a.Lists) != len(b.Lists) {
		return false
	}
	for i := range a.Lists {
		x, y := a.Lists[i], b.Lists[i]
		if x.ID != y.ID || x.Name != y.Name || x.Color != y.Color || x.Purpose != y.Purpose ||
			strings.Join(x.Blocks, ",") != strings.Join(y.Blocks, ",") ||
			strings.Join(x.Exceptions, ",") != strings.Join(y.Exceptions, ",") ||
			strings.Join(x.ColdTurkeyOnly, ",") != strings.Join(y.ColdTurkeyOnly, ",") ||
			!slices.Equal(CoverageOf(x.Schedule), CoverageOf(y.Schedule)) || len(x.Apps) != len(y.Apps) {
			return false
		}
		for j := range x.Apps {
			if x.Apps[j].Key() != y.Apps[j].Key() {
				return false
			}
		}
	}
	return true
}

func TestColdTurkeyImport(t *testing.T) {
	const export = `{
	"1. Distractions": {"enabled": "true", "type": "continuous", "web": ["*.se", "www.smhi.se", "google.com/maps"],
		"exceptions": ["smhi.se", "sverigesradio.se"], "apps": ["file:/Applications/Steam.app"]},
	"2. Evening": {"enabled": "true", "type": "scheduled", "web": ["youtube.com"], "exceptions": [],
		"schedule": [{"id": "0", "startTime": "2,19,0", "endTime": "2,20,0", "break": "none"}]},
	"3. Off": {"enabled": "false", "type": "continuous", "web": ["example.com"]}}`
	p, report, err := ImportColdTurkey([]byte(export))
	if err != nil || len(p.Lists) != 2 || len(report.Lists) != 2 || len(report.Skipped) != 1 || len(Validate(p)) != 0 {
		t.Fatalf("import: %v %+v %+v", err, p.Lists, report)
	}
	a, b := p.Lists[0], p.Lists[1]
	if a.Name != "Distractions" || strings.Join(a.Blocks, ",") != "*.se,www.smhi.se" || strings.Join(a.Exceptions, ",") != "smhi.se,sverigesradio.se" ||
		CoverageOf(a.Schedule).Count() != WeekMinutes {
		t.Errorf("the first list: %+v", a)
	}
	// A path is never widened to its whole domain. It is kept as a note instead.
	if strings.Join(a.ColdTurkeyOnly, ",") != "google.com/maps" || report.Lists[0].ColdTurkeyOnly != 1 {
		t.Errorf("what DNS cannot express must be reported: %+v %+v", a, report.Lists[0])
	}
	if !slices.Equal(WeekIntervals(b.Schedule), [][2]int{{2*1440 + 19*60, 2*1440 + 20*60}}) {
		t.Errorf("the schedule: %+v", b.Schedule)
	}
}

func TestTextFormat(t *testing.T) {
	a := list("a", []string{"*.se", "www.smhi.se"}, []string{"smhi.se"})
	a.Apps = []AppRule{
		{ID: "a1", Name: "Discord", Kind: KindSigningID, TeamID: "53Q6R32WPB", BundleID: "com.hnc.Discord"},
		{ID: "a2", Name: "Steam", Kind: KindPath, Path: "/Users/x/Applications/CrossOver/Steam/Steam.app"},
		{ID: "a3", Name: "Spotify", Kind: KindUnsigned, Cask: "spotify"},
	}
	b := list("b", []string{"youtube.com"}, nil)
	b.Schedule = []Period{NewPeriod([]int{2}, 19*60, 20*60), NewPeriod([]int{1}, 23*60, 5*60+30)}
	sample := EnsureDNSList(Policy{Lists: []List{a, b}})
	if v := Validate(sample); len(v) != 0 {
		t.Fatalf("sample invalid: %v", v)
	}
	back, errs := ParseText(RenderText(sample), sample)
	if len(errs) != 0 || !sameMeaning(back, sample) {
		t.Fatalf("text round trip: %v", errs)
	}
	if r := ReasonsRequiringUnlock(sample, back); len(r) != 0 {
		t.Errorf("an unedited text file changes nothing: %v", r)
	}
	p, errs := ParseText("list: Spel\nschedule:\n  fri-mon 18:00-02:00\nblock:\n  steampowered.com\n", Policy{})
	if len(errs) != 0 || jsonOf(p.Lists[0].Schedule[0].Days) != "[0,1,5,6]" || !p.Lists[0].Schedule[0].Overnight() {
		t.Errorf("wrapping day range: %v %v", errs, p.Lists)
	}
	_, errs = ParseText("list: X\nblock:\n  google.com/maps\n  apple.com\nschedule:\n  mon 25:00-26:00\n", Policy{})
	if len(errs) != 3 || !strings.HasPrefix(errs[0], "Line 3") {
		t.Errorf("errors should name their lines: %v", errs)
	}
	if !Evaluate("mozilla.cloudflare-dns.com", sample, 2000).Blocked() {
		t.Error("DoH subdomains are blocked")
	}
}

func TestPolicyJSON(t *testing.T) {
	const stored = `{"version":1,"lists":[{"id":"list-1","name":"Spel","color":"#1F8A4C","blocks":["steampowered.com"],
	"exceptions":[],"apps":[{"id":"X","name":"Discord","kind":"signingID","teamID":"53Q6R32WPB","bundleID":"com.hnc.Discord"}],
	"schedule":[{"id":"P","days":[0,6],"start":600,"end":1320}],"coldTurkeyOnly":[]}]}`
	var p Policy
	if err := json.Unmarshal([]byte(stored), &p); err != nil || len(Validate(p)) != 0 || p.Lists[0].Apps[0].Key() != "signing:53Q6R32WPB:com.hnc.Discord" {
		t.Fatalf("reading a stored policy: %v %v", err, Validate(p))
	}
	empty := Policy{Lists: []List{{ID: "x", Name: "X", Color: "#000000"}}}
	empty.Normalize()
	out, _ := json.Marshal(empty)
	if strings.Contains(string(out), "null") {
		t.Errorf("empty lists must be written as [], not null: %s", out)
	}
}

func jsonOf(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestPlatformAppsSurviveTheTextFormat(t *testing.T) {
	p := Policy{Version: 1, Lists: []List{NewList("list-1", "A", "#000000")}}
	p.Lists[0].Apps = []AppRule{{ID: "x", Name: "Safari", Kind: KindPlatform, BundleID: "com.apple.Safari"}}
	back, errs := ParseText(RenderText(p), p)
	if len(errs) != 0 || len(back.Lists[0].Apps) != 1 || back.Lists[0].Apps[0].Key() != "platform:com.apple.Safari" || !back.Lists[0].Apps[0].Robust() {
		t.Fatalf("%v %+v", errs, back.Lists[0].Apps)
	}
}

// An app may be called anything, also what the file uses as its own words.
func TestAppNamesSurviveTheTextFormat(t *testing.T) {
	p := Policy{Version: 1, Lists: []List{NewList("list-1", "A", "#000000")}}
	for _, name := range []string{"1=2", "a = b", "Color: Red", "Type: dns", "List: B", "Block:", "x = path"} {
		p.Lists[0].Apps = append(p.Lists[0].Apps, AppRule{ID: name, Name: name, Kind: KindPath, Path: "/Applications/" + name + " = path:x.app"})
	}
	back, errs := ParseText(RenderText(p), p)
	if len(errs) != 0 || len(back.Lists) != 1 || !slices.Equal(back.Lists[0].Apps, p.Lists[0].Apps) {
		t.Fatalf("%v\n%+v", errs, back.Lists)
	}
}

// The terminal menu writes and reads one time at a time. What it shows must read
// back as exactly the same time, and a line it cannot read must say why.
func TestPeriodTextRoundTrip(t *testing.T) {
	for _, line := range []string{"mon-fri 09:00-17:00", "every day 21:30-05:30", "weekdays 08:00-12:00", "weekends 10:00-11:00",
		"sun 15:00-17:00", "mon,wed,fri 00:00-24:00", "fri-mon 18:00-08:00"} {
		p, problem := ParsePeriod(line)
		if problem != "" {
			t.Fatalf("%q: %s", line, problem)
		}
		text := PeriodText(p)
		back, problem := ParsePeriod(text)
		if problem != "" || !slices.Equal(CoverageOf([]Period{back}), CoverageOf([]Period{p})) {
			t.Errorf("%q written as %q reads back differently: %s", line, text, problem)
		}
	}
	for _, bad := range []string{"", "monday", "mon 25:00-26:00", "mon 09:00-09:00", "xyz 09:00-17:00"} {
		if _, problem := ParsePeriod(bad); problem == "" {
			t.Errorf("%q should be refused", bad)
		}
	}
}

func TestDNSCompactText(t *testing.T) {
	const compact = "list: DNS services\ntype: dns\nblock:\n  dns.google\n"
	const full = "list: DNS services\ncolor: #4A4F55\ntype: dns\nschedule:\n  every day 00:00-24:00\nblock:\n  dns.google\nexceptions:\napps:\n"
	for _, input := range []string{compact, full} {
		p, errs := ParseText(input, Policy{})
		if len(errs) != 0 || len(p.Lists) != 1 {
			t.Fatal(errs)
		}
		l := p.Lists[0]
		if l.Purpose != DNSPurpose || l.Color != dnsColor || CoverageOf(l.Schedule).Count() != WeekMinutes {
			t.Fatal(l)
		}
		if got := RenderText(p); !strings.HasSuffix(got, "\n"+compact) {
			t.Fatal(got)
		}
		back, errs := ParseText(compact, p)
		if len(errs) != 0 || len(UnlockReasons(p, back)) != 0 || len(UnlockReasons(back, p)) != 0 {
			t.Fatal("compact form changed policy", errs)
		}
	}
}

func TestDNSExplicitSchedulesAndOrdinaryLists(t *testing.T) {
	for _, period := range []string{"", "  mon 08:00-10:00\n"} {
		text := "list: A\ncolor: #123456\nschedule:\n  every day 00:00-24:00\nlist: DNS services\ntype: dns\nschedule:\n" + period + "block:\n  dns.google\nexceptions:\n  safe.dns.google\napps:\n  Safari = platform:com.apple.Safari\nlist: B\nblock:\n  example.com\n"
		p, errs := ParseText(text, Policy{})
		if len(errs) != 0 {
			t.Fatal(errs)
		}
		out := RenderText(p)
		if !strings.Contains(out, "type: dns\nschedule:\n"+period+"block:") || !strings.Contains(out, "list: A\ncolor: #123456\nschedule:") || len(p.Lists[2].Schedule) != 0 {
			t.Fatal(out)
		}
		back, errs := ParseText(out, p)
		if len(errs) != 0 || len(UnlockReasons(p, back)) != 0 || len(UnlockReasons(back, p)) != 0 {
			t.Fatal(out, errs)
		}
	}
}
