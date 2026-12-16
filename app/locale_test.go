package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"extrablocker/core"
	"extrablocker/locale"
	language "extrablocker/locale/lang"
)

// The other tests read the app's answers in Swedish, the language they were written in.
func TestMain(m *testing.M) {
	os.Setenv("EXTRABLOCKER_MAC_LANG", "sv") // the same on every computer
	current = newLanguage("sv-SE")
	os.Exit(m.Run())
}

// readLang is a language's texts as the app has them: the shared ones and its own.
func readLang(t *testing.T, code string) map[string]any {
	t.Helper()
	texts := map[string]any{}
	for _, path := range []string{"../locale/lang/" + code + ".json", "frontend/lang/" + code + ".json"} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%s: %v", code, err)
		}
		if err := json.Unmarshal(data, &texts); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
	return texts
}

var placeholder = regexp.MustCompile(`\{[\w.]+\}`)

func placeholders(v any) []string {
	var all []string
	switch x := v.(type) {
	case string:
		all = placeholder.FindAllString(x, -1)
	case map[string]any:
		for _, f := range x {
			all = append(all, placeholders(f)...)
		}
	}
	slices.Sort(all)
	return slices.Compact(all)
}

// Every language has every key English has, and nothing else, with the same things
// to fill in, the plural forms the language needs, and no semicolons or dashes.
func TestEveryLanguageHasEveryKey(t *testing.T) {
	en := readLang(t, "en")
	if len(locale.Languages) != 9 || locale.Languages[0] != "en" {
		t.Fatalf("want 9 languages with English first: %v", locale.Languages)
	}
	files, _ := filepath.Glob("frontend/lang/*.json")
	if len(files) != len(locale.Languages) {
		t.Errorf("%d language files for %d languages", len(files), len(locale.Languages))
	}
	for _, code := range locale.Languages {
		texts := readLang(t, code)
		var missing, extra []string
		for k := range en {
			if _, ok := texts[k]; !ok {
				missing = append(missing, k)
			}
		}
		for k := range texts {
			if _, ok := en[k]; !ok {
				extra = append(extra, k)
			}
		}
		sort.Strings(missing)
		sort.Strings(extra)
		if len(missing) > 0 {
			t.Errorf("%s is missing %d keys: %v", code, len(missing), missing)
		}
		if len(extra) > 0 {
			t.Errorf("%s has keys English does not: %v", code, extra)
		}
		for k, v := range texts {
			if _, ok := en[k]; !ok {
				continue
			}
			if got, want := placeholders(v), placeholders(en[k]); !slices.Equal(got, want) && k != "time.12h" && k != "time.hour12" {
				t.Errorf("%s %s fills in %v, English %v", code, k, got, want)
			}
			forms := map[string]string{"": ""}
			switch x := v.(type) {
			case string:
				forms = map[string]string{"": x}
			case map[string]any:
				forms = map[string]string{}
				for f, s := range x {
					str, _ := s.(string)
					forms[f] = str
					if !slices.Contains([]string{"zero", "one", "two", "few", "many", "other"}, f) {
						t.Errorf("%s %s: no plural form is called %q", code, k, f)
					}
				}
				for _, f := range language.PluralForms(code) {
					if _, ok := x[f]; !ok {
						t.Errorf("%s %s needs the plural form %q", code, k, f)
					}
				}
			default:
				t.Errorf("%s %s is neither a text nor plural forms", code, k)
			}
			for f, s := range forms {
				if s == "" && k != "lang.machine" {
					t.Errorf("%s %s %s is empty", code, k, f)
				}
				if strings.ContainsAny(s, ";；–—") {
					t.Errorf("%s %s has a semicolon or a dash: %q", code, k, s)
				}
			}
		}
		// The languages translated by machine say so. Swedish and English are written by hand.
		machine, _ := texts["lang.machine"].(string)
		if handWritten := code == "en" || code == "sv"; handWritten != (machine == "") {
			t.Errorf("%s: lang.machine is %q", code, machine)
		}
	}
}

// Every key the code asks for is in English, the language under all others.
func TestEveryKeyInTheCodeExists(t *testing.T) {
	en := readLang(t, "en")
	var keys []string
	families := map[string]bool{}
	for k := range en {
		families[strings.SplitN(k, ".", 2)[0]] = true
	}
	goFiles, _ := filepath.Glob("*.go")
	jsFiles, _ := filepath.Glob("frontend/*.js")
	goKey := regexp.MustCompile(`\bT\("([\w.-]+)"`)
	jsKey := regexp.MustCompile(`\btx?\('([\w.-]+)'`)
	for _, f := range append(goFiles, jsFiles...) {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		data, _ := os.ReadFile(f)
		re := goKey
		if strings.HasSuffix(f, ".js") {
			re = jsKey
		}
		for _, m := range re.FindAllStringSubmatch(string(data), -1) {
			if !strings.HasSuffix(m[1], ".") { // a family, filled in below
				keys = append(keys, m[1])
			}
		}
		// Keys chosen in the interface, t(x ? 'a.b' : 'c.d'): any quoted text that starts
		// like the keys of a family does.
		if strings.HasSuffix(f, ".js") {
			for _, m := range regexp.MustCompile(`'([a-z]+)\.([A-Za-z][\w.-]*)'`).FindAllStringSubmatch(string(data), -1) {
				if families[m[1]] {
					keys = append(keys, m[1]+"."+m[2])
				}
			}
		}
	}
	for d := 0; d < 7; d++ {
		for _, f := range []string{"day.", "dayIn.", "dayMin."} {
			keys = append(keys, f+string(rune('0'+d)))
		}
	}
	for _, c := range []string{"red", "brown", "indigo", "teal", "green", "blue", "pink", "grey"} {
		keys = append(keys, "color."+c)
	}
	for _, p := range []string{"overview", "sites", "apps", "schedule", "dns", "text"} {
		keys = append(keys, "page."+p)
	}
	for _, c := range []string{"waiting", "not-installed", "not-yet", "all-browsers", "registry", "trying", "anchor-loaded", "table-loaded", "rules-present", "installed-admin", "installed-root", "loaded", "not-loaded", "browser", "firewall"} {
		keys = append(keys, "check."+c)
	}
	for _, c := range []string{"practice", "no-answer", "resolver-down"} {
		keys = append(keys, "detail."+c)
	}
	for _, c := range []string{"list-removed", "removes-blocks", "adds-exceptions", "removes-exceptions", "unblocks-apps", "paused", "schedule-less", "schedule-changed", "adds-broad", "new-list-broad"} {
		keys = append(keys, "reason."+c)
	}
	for _, c := range []string{"empty", "whitespace", "path", "internal-wildcard"} {
		keys = append(keys, "rule."+c)
	}
	keys = append(keys, "time.am", "time.pm", "time.12h", "sched.period", "sched.periodNext")
	for _, k := range keys {
		if _, ok := en[k]; !ok {
			t.Errorf("the code asks for %q, which en.json does not have", k)
		}
	}
}

// The computer's language and region decide the texts, the clock and the week.
func TestLanguageFollowsTheComputer(t *testing.T) {
	defer func() { current = newLanguage("sv-SE") }()
	for _, c := range []struct {
		tag, code string
		hour12    bool
		first     int
		clock     string
	}{
		{"en", "en", true, 0, "9:05 PM"},
		{"en-GB", "en", false, 1, "21:05"},
		{"en_US.UTF-8", "en", true, 0, "9:05 PM"},
		{"sv-SE", "sv", false, 1, "21:05"},
		{"zh-Hant-TW", "zh-Hant", true, 0, "下午9:05"},
		{"zh_TW.UTF-8", "zh-Hant", true, 0, "下午9:05"},
		{"zh-HK", "zh-Hant", true, 0, "下午9:05"},
		{"zh-Hant", "zh-Hant", true, 0, "下午9:05"},
		{"zh-Hans-TW", "zh", false, 0, "21:05"},
		{"zh-Hans-HK", "zh", true, 0, ""},
		{"zh-CN", "zh", false, 1, "21:05"},
		{"ar-EG", "en", true, 6, "9:05 PM"},
		{"es-MX", "es", true, 0, ""},
		{"de-AT", "de", false, 1, "21:05"},
		{"ja-JP", "ja", false, 0, "21:05"},
		{"fi-FI", "en", false, 1, "21:05"},
		{"nb-NO", "en", false, 1, "21:05"},
		{"", "en", true, 0, "9:05 PM"},
	} {
		current = newLanguage(c.tag)
		l := lang()
		if l.Code != c.code || l.Hour12 != c.hour12 || l.FirstDay != c.first {
			t.Errorf("%q: %s 12h=%v first=%d", c.tag, l.Code, l.Hour12, l.FirstDay)
		}
		if c.clock != "" && Clock(21*60+5) != c.clock {
			t.Errorf("%q: 21:05 is %q", c.tag, Clock(21*60+5))
		}
		if T("page.overview") == "page.overview" {
			t.Errorf("%q has no texts", c.tag)
		}
	}
	current = newLanguage("en-US")
	if got := T("msg.unlocked", "n", 1); got != "Unlocked for 1 minute." {
		t.Errorf("one: %q", got)
	}
	if got := T("msg.unlocked", "n", 15); got != "Unlocked for 15 minutes." {
		t.Errorf("other: %q", got)
	}
	for _, c := range []struct {
		days       []int
		start, end int
		want       string
	}{
		{[]int{1, 2, 3, 4, 5}, 0, 1440, "Weekdays all day"},
		{[]int{0, 1, 2, 3}, 9 * 60, 17 * 60, "Sun-Wed 9:00 AM-5:00 PM"}, // Sunday starts the week here
		{[]int{0, 6}, 22 * 60, 6 * 60, "Weekends 10:00 PM-6:00 AM (next day)"},
		{[]int{1, 2, 4}, 0, 60, "Mon, Tue, Thu 12:00 AM-1:00 AM"},
	} {
		if got := lang().texts.Period(core.NewPeriod(c.days, c.start, c.end), WeekDays(), Clock); got != c.want {
			t.Errorf("%v: %q, want %q", c.days, got, c.want)
		}
	}
}

// The picker offers the computer's language and then the 9 by their own names, in
// the website's order. A language chosen without a region keeps the computer's, so
// the clock and the week stay as the computer has them, and a whole tag (the
// preview's ?lang=) keeps its own. The window's menu and what Go writes follow.
func TestPickerChoosesTheLanguage(t *testing.T) {
	defer func() { current = newLanguage("sv-SE") }()
	t.Setenv("EXTRABLOCKER_LANG", "en-GB") // the computer's language and region
	a := &App{}
	a.newMenu() // in Swedish, the language of the tests
	want := 10
	if hasShield {
		want++ // Open, which brings the window back
	}
	if len(a.menu.texts) != want {
		t.Fatalf("the menu has %d texts of its own, want %d: View, its two layouts, Appearance and its three choices, and Help and its two", len(a.menu.texts), want)
	}
	view := func() string {
		for item, key := range a.menu.texts {
			if key == "menu.view" {
				return item.Label
			}
		}
		return ""
	}
	if view() != "Visa" {
		t.Errorf("the menu starts in the language in use: %q", view())
	}
	for _, c := range []struct {
		choice, code, tag string
		hour12            bool
		first             int
	}{
		{"", "en", "en-GB", false, 1},   // the computer's
		{"de", "de", "de-GB", false, 1}, // with the computer's region
		{"en", "en", "en-GB", false, 1}, // English chosen keeps the computer's clock and week
		{"zh", "zh", "zh-Hans-GB", false, 1},
		{"zh-Hant", "zh-Hant", "zh-Hant-GB", true, 1},
		{"zh-Hant-TW", "zh-Hant", "zh-Hant-TW", true, 0}, // a whole tag keeps its own region
	} {
		l := a.SetLanguage(c.choice)
		if l.Code != c.code || l.Tag != c.tag || l.Hour12 != c.hour12 || l.FirstDay != c.first || l.System != "en" {
			t.Errorf("%q: %s %s 12h=%v first=%d computer=%s", c.choice, l.Code, l.Tag, l.Hour12, l.FirstDay, l.System)
		}
		texts := readLang(t, c.code)
		if T("page.overview") != texts["page.overview"] {
			t.Errorf("%q: Go writes %q", c.choice, T("page.overview"))
		}
		if view() != texts["menu.view"] {
			t.Errorf("%q: the menu says %q", c.choice, view())
		}
		for item, key := range a.menu.texts {
			if item.Label != texts[key] {
				t.Errorf("%q: %s in the menu is %q", c.choice, key, item.Label)
			}
		}
	}
	l := a.Language()
	if l.System != "en" || len(l.Choices) != len(locale.Languages) || l.Choices[0].Name != "English" || l.Choices[1].Name != "Svenska" {
		t.Fatalf("the computer's language and the choices: %s %v", l.System, l.Choices)
	}
	names := map[string]bool{}
	for i, c := range l.Choices {
		if c.Code != locale.Languages[i] || c.Name == "" || names[c.Name] {
			t.Errorf("choice %d: %+v", i, c)
		}
		names[c.Name] = true
	}
	// Simplified Chinese stays simplified on a computer in Taiwan, and the other way.
	t.Setenv("EXTRABLOCKER_LANG", "zh-Hant-TW")
	if l := a.SetLanguage("zh"); l.Code != "zh" || l.Tag != "zh-Hans-TW" || l.System != "zh-Hant" {
		t.Errorf("simplified Chinese on a computer in Taiwan: %s %s computer=%s", l.Code, l.Tag, l.System)
	}
	t.Setenv("EXTRABLOCKER_LANG", "zh-Hans-CN")
	if l := a.SetLanguage("zh-Hant"); l.Code != "zh-Hant" || l.Tag != "zh-Hant-CN" || l.System != "zh" {
		t.Errorf("traditional Chinese on a computer in China: %s %s computer=%s", l.Code, l.Tag, l.System)
	}
	// A computer without a region gives a chosen language none either.
	t.Setenv("EXTRABLOCKER_LANG", "sv")
	if l := a.SetLanguage("en"); l.Tag != "en" || !l.Hour12 || l.FirstDay != 0 || l.System != "sv" {
		t.Errorf("English on a computer in Swedish without a region: %s 12h=%v first=%d computer=%s", l.Tag, l.Hour12, l.FirstDay, l.System)
	}
	// The details of the apps on the computer follow the language.
	home := t.TempDir()
	t.Setenv("HOME", home)
	fakeApp(t, filepath.Join(home, "Applications", "CrossOver", "Steam", "Eb Steam.app"))
	for _, code := range []string{"en", "de"} {
		a.SetLanguage(code)
		for _, c := range a.InstalledApps() {
			if want := readLang(t, code)["app.path"]; c.Name == "Eb Steam" && c.Detail != want {
				t.Errorf("%s: the app's detail is %q, want %q", code, c.Detail, want)
			}
		}
	}
}
