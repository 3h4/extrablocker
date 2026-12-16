package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"extrablocker/core"
	"extrablocker/locale"
	"extrablocker/locale/lang"
	"extrablocker/protect"
)

// readLang is a language's texts as the command has them: the shared ones and its own.
func readLang(t *testing.T, code string) map[string]any {
	t.Helper()
	m := map[string]any{}
	for _, dir := range []string{"../../locale/lang", "lang"} {
		data, err := os.ReadFile(filepath.Join(dir, code+".json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatalf("%s %s: %v", dir, code, err)
		}
	}
	return m
}

var placeholder = regexp.MustCompile(`\{[a-zA-Z]+\}`)

func placeholders(v any) []string {
	var s string
	switch x := v.(type) {
	case string:
		s = x
	case map[string]any:
		for _, f := range x {
			if str, ok := f.(string); ok {
				s += str
			}
		}
	}
	found := map[string]bool{}
	for _, p := range placeholder.FindAllString(s, -1) {
		found[p] = true
	}
	var out []string
	for p := range found {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// Every language has every text, with the same things to fill in as English, the
// plural forms the language needs, and no semicolons or dashes.
func TestEveryLanguageIsComplete(t *testing.T) {
	en := readLang(t, "en")
	for _, code := range locale.Languages {
		texts := readLang(t, code)
		for k, v := range en {
			got, ok := texts[k]
			if !ok {
				t.Errorf("%s has no %s", code, k)
				continue
			}
			if have, want := placeholders(got), placeholders(v); !reflect.DeepEqual(have, want) {
				t.Errorf("%s %s fills in %v, English %v", code, k, have, want)
			}
			if forms, ok := got.(map[string]any); ok {
				for _, f := range lang.PluralForms(code) {
					if _, ok := forms[f]; !ok {
						t.Errorf("%s %s needs the plural form %q", code, k, f)
					}
				}
			}
			if strings.HasPrefix(k, "cli.") && strings.ContainsAny(textOf(got), ";–—") {
				t.Errorf("%s %s: no semicolons or dashes in text people read", code, k)
			}
		}
		for k := range texts {
			if _, ok := en[k]; !ok {
				t.Errorf("%s has %s, which English does not", code, k)
			}
		}
	}
}

func textOf(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case map[string]any:
		var b strings.Builder
		for _, f := range x {
			if s, ok := f.(string); ok {
				b.WriteString(s)
			}
		}
		return b.String()
	}
	return ""
}

// Every key the code asks for is there, also those it puts together from a code.
func TestEveryKeyInTheCodeExists(t *testing.T) {
	en := readLang(t, "en")
	files, _ := filepath.Glob("*.go")
	literal := regexp.MustCompile(`T\("([a-zA-Z0-9._-]+)"`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, _ := os.ReadFile(f)
		for _, m := range literal.FindAllStringSubmatch(string(src), -1) {
			if strings.HasSuffix(m[1], ".") {
				continue // put together from a code, checked below
			}
			if _, ok := en[m[1]]; !ok {
				t.Errorf("%s asks for %s, which is missing", f, m[1])
			}
		}
	}
	var made []string
	for d := 0; d < 7; d++ {
		made = append(made, "day."+string(rune('0'+d)))
	}
	for _, c := range []string{"list-removed", "removes-blocks", "adds-exceptions", "removes-exceptions", "unblocks-apps",
		"paused", "schedule-less", "schedule-changed", "adds-broad", "new-list-broad"} {
		made = append(made, "reason."+c)
	}
	for _, c := range []string{"empty", "whitespace", "path", "unknown-tld", "internal-wildcard", "protected", "not-a-domain"} {
		made = append(made, "rule."+c)
	}
	for _, c := range []string{"browser", "firewall", "firewall.windows", "missing-for", "waiting", "not-installed", "not-yet",
		"all-browsers", "files-missing", "registry", "trying", "anchor-loaded", "table-loaded", "rules-present",
		"installed-admin", "installed-root"} {
		made = append(made, "check."+c)
	}
	for _, c := range []string{"practice", "no-answer", "services", "trial", "resolver-down"} {
		made = append(made, "detail."+c)
	}
	made = append(made, "cli.remove.block", "cli.remove.exception")
	for _, k := range made {
		if _, ok := en[k]; !ok {
			t.Errorf("%s is missing", k)
		}
	}
}

// The language follows --lang, and a language without a text falls back to English.
func TestLanguageChoice(t *testing.T) {
	defer setLanguage("en")
	setLanguage("sv-SE")
	if texts().Code != "sv" || T("cli.menu.quit") != "Avsluta" {
		t.Errorf("Swedish: %s %q", texts().Code, T("cli.menu.quit"))
	}
	setLanguage("nb-NO")
	if texts().Code != "en" {
		t.Errorf("Norwegian should fall back to English, got %s", texts().Code)
	}
	setLanguage("de")
	if got := T("cli.activeLists", "active", 1, "n", 1, "time", "x"); strings.Contains(got, "{") {
		t.Errorf("unfilled text %q", got)
	}
}

// The resolver leaves out a list that is paused or turned off, so the command must not
// say that it blocks.
func TestAPausedListBlocksNothing(t *testing.T) {
	setLanguage("en")
	p := core.Policy{Lists: []core.List{core.NewList("x", "Games", "#000000")}}
	p.Lists[0].Blocks = []string{"example.com"}
	hour := time.Now().Add(time.Hour)
	for _, c := range []struct {
		until          int64
		blocks         bool
		status, answer string
	}{
		{0, true, "Blocks around the clock", "example.com is blocked by Games"},
		{hour.Unix(), false, "Paused until " + when(core.MinuteOfWeek(hour), now()), "example.com is allowed right now"},
		{core.PausedForever, false, "Off until you turn it on", "example.com is allowed right now"},
		{time.Now().Add(-time.Hour).Unix(), true, "Blocks around the clock", "example.com is blocked by Games"},
	} {
		p.Lists[0].PausedUntil = c.until
		if l := p.Lists[0]; blocks(l, now()) != c.blocks || !strings.Contains(statusLine(l, now()), c.status) {
			t.Errorf("until %d: blocks %v, %q", c.until, blocks(l, now()), statusLine(l, now()))
		}
		if got := decision("example.com", p); !strings.Contains(got[0], c.answer) || (len(got) == 2) != c.blocks {
			t.Errorf("until %d: %q", c.until, got)
		}
	}
}

// The week lines up with its hours in every language, whatever the width of its day
// names.
func TestWeekBarLinesUp(t *testing.T) {
	defer setLanguage("en")
	for _, code := range locale.Languages {
		setLanguage(code)
		lines := strings.Split(weekBar(core.NewList("x", "x", "#000000"), 3*1440+700), "\n")
		hours := strings.Index(lines[0], "00")
		for _, l := range lines[1:] {
			if w := lang.Width(strings.SplitN(l, "▇", 2)[0]); w != lang.Width(lines[0][:hours]) {
				t.Errorf("%s: %q starts its week at column %d, the hours at %d", code, l, w, lang.Width(lines[0][:hours]))
			}
		}
	}
}

// The app's Install button for the firewall runs `protect apply --firewall`. It must not
// hand the browser profile to macOS too, which asks for the administrator once more.
func TestFirewallLeavesTheProfileAlone(t *testing.T) {
	for _, c := range []struct {
		goos                string
		firewall, profileIn bool
		want                string
	}{
		{"darwin", true, true, "firewall"},
		{"darwin", true, false, "firewall"},
		{"darwin", false, false, "browser"},
		{"darwin", false, true, ""},
		{"linux", false, true, "browser"},
		{"linux", true, true, "browser firewall"},
	} {
		plans, err := protect.Plans(c.goos)
		if err != nil {
			t.Fatal(err)
		}
		var keys []string
		for _, p := range plansToApply(plans, c.goos, c.firewall, c.profileIn) {
			keys = append(keys, p.Key)
		}
		if got := strings.Join(keys, " "); got != c.want {
			t.Errorf("%s firewall=%v profile in=%v applies %q, want %q", c.goos, c.firewall, c.profileIn, got, c.want)
		}
	}
}
