// Package lang is what every part of Extra Blocker shares about languages: the 9
// languages it speaks, which of them the computer asks for, CLDR's plural forms,
// texts with {name} filled in, and the shared texts in this folder, one JSON file per
// language. It imports nothing of Extra Blocker's own, so every package can speak the
// person's language. A program chooses the language once with Use, and T is a text
// in it, English until then. Each program keeps its own texts beside these, and a
// text missing in a language falls back to English, key by key.
//
// A text is a string with {name} for what is filled in, or for a number {n} an object
// of plural forms (one, few, many, other and so on, as CLDR names them).
package lang

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
)

// Languages are the 9 Extra Blocker is translated into, English first as the fallback.
var Languages = []string{"en", "sv", "de", "ja", "fr", "es", "pt", "zh", "zh-Hant"}

// Match finds the language for a tag such as sv-SE, zh-Hant-TW or en_US.UTF-8, and
// its region. Chinese is traditional (zh-Hant) when the tag says so, or without a
// script in Taiwan, Hong Kong and Macau, and otherwise simplified (zh). Anything else
// is English.
func Match(tag string) (code, region string) {
	tag = strings.ReplaceAll(strings.SplitN(tag, ".", 2)[0], "_", "-")
	parts := strings.Split(tag, "-")
	base := strings.ToLower(parts[0])
	for _, p := range parts[1:] {
		if len(p) == 2 {
			region = strings.ToUpper(p)
		}
	}
	if base == "zh" {
		traditional := region == "TW" || region == "HK" || region == "MO"
		for _, p := range parts[1:] {
			switch strings.ToLower(p) {
			case "hant":
				traditional = true
			case "hans":
				traditional = false
			}
		}
		if traditional {
			base = "zh-Hant"
		}
	}
	for _, c := range Languages {
		if c == base {
			return c, region
		}
	}
	return "en", region
}

// Tag is a language with a region, such as de-AT, that Match reads as the same
// language: simplified Chinese names its script, since zh-TW is traditional.
func Tag(code, region string) string {
	if region == "" {
		return code
	}
	if code == "zh" {
		code = "zh-Hans"
	}
	return code + "-" + region
}

// System is the computer's language: EXTRABLOCKER_LANG first (for tests, the preview
// and anyone who wants another), then the system's own setting. Run with sudo on a
// Mac, it is the language of the person who ran sudo, not root's.
func System() string {
	if l := os.Getenv("EXTRABLOCKER_LANG"); l != "" {
		return l
	}
	switch runtime.GOOS {
	case "darwin":
		// AppleLanguages is the order the person chose, AppleLocale has the region.
		if l := macLanguage(macDomain()); l != "" {
			return l
		}
	case "windows":
		if l := windowsLanguage(); l != "" {
			return l
		}
	}
	for _, v := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if l := os.Getenv(v); l != "" && l != "C" && l != "POSIX" {
			return l
		}
	}
	return "en"
}

// Person is the shared texts in the language of the person with the user id uid, as
// their own settings on a Mac say, for a message the service shows them. Elsewhere,
// or when the setting cannot be read, it is the program's language.
func Person(uid int) *Texts {
	if runtime.GOOS != "darwin" || uid <= 0 {
		return Current()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, "/usr/bin/id", "-un", strconv.Itoa(uid)).Output()
	name := strings.TrimSpace(string(out))
	if !safeName(name) {
		return Current()
	}
	l := macLanguage([]string{macGlobalPreferences(name)})
	if l == "" {
		return Current()
	}
	code, _ := Match(l)
	return In(code)
}

// safeName is an account name that can stand in a path.
func safeName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\x00")
}

// macGlobalPreferences is a person's own global defaults, readable by root.
func macGlobalPreferences(name string) string {
	return "/Users/" + name + "/Library/Preferences/.GlobalPreferences"
}

// macDomain is the defaults domain with the person's language. Under sudo the defaults
// are root's, so the person's own file is read.
func macDomain() []string {
	if who := os.Getenv("SUDO_USER"); os.Geteuid() == 0 && who != "root" && safeName(who) {
		return []string{macGlobalPreferences(who)}
	}
	return []string{"-g"}
}

// macLanguage reads the first of AppleLanguages and the region of AppleLocale in a
// defaults domain. Each read gets two seconds, so a stuck preferences daemon cannot
// hold up the recovery command.
func macLanguage(domain []string) string {
	first := macFirstLanguage(domain)
	if first == "" {
		return ""
	}
	region := ""
	if _, r := Match(strings.SplitN(strings.TrimSpace(readDefaults(domain, "AppleLocale")), "@", 2)[0]); r != "" {
		region = r
	}
	code, own := Match(first)
	if region == "" {
		region = own
	}
	return Tag(code, region)
}

// macFirstLanguage is the first of AppleLanguages as macOS writes it, such as nb-NO,
// also when Extra Blocker does not speak it.
func macFirstLanguage(domain []string) string {
	for _, line := range strings.Split(readDefaults(domain, "AppleLanguages"), "\n") {
		if l := strings.Trim(strings.TrimSpace(line), `",()`); l != "" {
			return l
		}
	}
	return ""
}

func readDefaults(domain []string, key string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, "/usr/bin/defaults", append(append([]string{"read"}, domain...), key)...).Output()
	return string(out)
}

// PluralForm is CLDR's plural category of a whole number n, the same as the
// interface's Intl.PluralRules gives.
func PluralForm(code string, n int) string {
	if n < 0 {
		n = -n
	}
	switch code {
	case "zh", "zh-Hant", "ja":
		return "other"
	case "fr", "pt":
		if n == 0 || n == 1 {
			return "one"
		}
	default:
		if n == 1 {
			return "one"
		}
	}
	return "other"
}

// PluralForms are the categories a language's plural texts must have.
func PluralForms(code string) []string {
	switch code {
	case "zh", "zh-Hant", "ja":
		return []string{"other"}
	}
	return []string{"one", "other"}
}

// Texts are one language's texts, merged over English.
type Texts struct {
	Code string
	m    map[string]any
}

//go:embed *.json
var shared embed.FS

// Load reads the texts for code: the shared ones, then the program's own with read,
// which may be nil. English comes first, so a text missing in the language is never
// empty.
func Load(code string, read func(code string) ([]byte, error)) *Texts {
	t := &Texts{Code: code, m: map[string]any{}}
	readers := []func(string) ([]byte, error){func(c string) ([]byte, error) { return shared.ReadFile(c + ".json") }}
	if read != nil {
		readers = append(readers, read)
	}
	for _, c := range []string{"en", code} {
		for _, r := range readers {
			data, err := r(c)
			if err != nil {
				continue
			}
			var texts map[string]any
			if json.Unmarshal(data, &texts) == nil {
				for k, v := range texts {
					t.m[k] = v
				}
			}
		}
	}
	t.forSystem(runtime.GOOS)
	return t
}

// forSystem puts the texts that are written for one system, such as acc.working.linux,
// in the place of the ordinary ones there.
func (t *Texts) forSystem(goos string) {
	for k := range t.m {
		if own, ok := t.m[k+"."+goos]; ok {
			t.m[k] = own
		}
	}
}

// Raw is every text, a string or plural forms, for the app's interface, with what
// macOS calls its settings filled in.
func (t *Texts) Raw() map[string]any {
	out := make(map[string]any, len(t.m))
	for k, v := range t.m {
		if s, ok := v.(string); ok {
			v = t.withMacNames(k, s)
		}
		out[k] = v
	}
	return out
}

// withMacNames fills in {mac.settings} and the other names of macOS's own settings and
// buttons. They are in the Mac's language and not the program's, since a person who
// reads Extra Blocker in Swedish on an English Mac has to find "System Settings". The
// language is read only when a text needs it, so it never holds the recovery up.
func (t *Texts) withMacNames(key, s string) string {
	if strings.HasPrefix(key, "mac.") {
		s = "{" + key + "}"
	}
	if !strings.Contains(s, "{mac.") {
		return s
	}
	return Fill(s, macNames(macNamesLanguage(t.Code)))
}

// macNamesLanguage is the Mac's language, or code, the program's, when Extra Blocker
// does not speak the Mac's or this is no Mac. EXTRABLOCKER_MAC_LANG stands in for it in
// tests and pictures.
func macNamesLanguage(code string) string {
	tag := os.Getenv("EXTRABLOCKER_MAC_LANG")
	if tag == "" && runtime.GOOS == "darwin" {
		tag = thisMacLanguage()
	}
	mac, _ := Match(tag)
	if mac == "en" && !strings.HasPrefix(strings.ToLower(tag), "en") {
		return code
	}
	return mac
}

var thisMacLanguage = sync.OnceValue(func() string { return macFirstLanguage(macDomain()) })

// macNames are the texts called mac. in a language.
func macNames(code string) map[string]string {
	if m, ok := macNamesByCode.Load(code); ok {
		return m.(map[string]string)
	}
	data, _ := shared.ReadFile(code + ".json")
	var texts map[string]any
	_ = json.Unmarshal(data, &texts)
	names := map[string]string{}
	for k, v := range texts {
		if s, ok := v.(string); ok && strings.HasPrefix(k, "mac.") {
			names[k] = s
		}
	}
	macNamesByCode.Store(code, names)
	return names
}

var macNamesByCode sync.Map // code → map[string]string

// T is the text for key with its {name} filled in from pairs of name and value. With
// an "n" the text can have plural forms. A missing text gives the key itself.
func (t *Texts) T(key string, args ...any) string {
	vars := map[string]string{}
	n, hasN := 0, false
	for i := 0; i+1 < len(args); i += 2 {
		name := fmt.Sprint(args[i])
		if name == "n" {
			if v, ok := args[i+1].(int); ok {
				n, hasN = v, true
			}
		}
		vars[name] = fmt.Sprint(args[i+1])
	}
	var s string
	switch v := t.m[key].(type) {
	case string:
		s = v
	case map[string]any:
		form, _ := v[PluralForm(t.Code, n)].(string)
		if form == "" || !hasN {
			form, _ = v["other"].(string)
		}
		s = form
	default:
		return key
	}
	return Fill(t.withMacNames(key, s), vars)
}

// Join puts names together: "a", "a and b", "a, b and c".
func (t *Texts) Join(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	}
	return t.T("join.and", "a", strings.Join(items[:len(items)-1], t.T("join.sep")), "b", items[len(items)-1])
}

// Duration is a number of minutes: 45 min, 2 h, 1.5 h.
func (t *Texts) Duration(minutes int) string {
	if minutes < 60 {
		return t.T("dur.min", "n", minutes)
	}
	if minutes%60 == 0 {
		return t.T("dur.h", "n", minutes/60)
	}
	h := strconv.FormatFloat(float64(minutes)/60, 'f', 1, 64)
	return t.T("dur.h", "n", strings.Replace(h, ".", t.T("num.decimal"), 1))
}

// Fill puts the values in place of {name}. A name without a value stays as it is.
func Fill(s string, vars map[string]string) string {
	var b strings.Builder
	for {
		i := strings.IndexByte(s, '{')
		j := -1
		if i >= 0 {
			j = strings.IndexByte(s[i+1:], '}')
		}
		if j < 0 {
			b.WriteString(s)
			return b.String()
		}
		name := s[i+1 : i+1+j]
		b.WriteString(s[:i])
		if v, ok := vars[name]; ok {
			b.WriteString(v)
		} else {
			b.WriteString(s[i : i+2+j])
		}
		s = s[i+2+j:]
	}
}

// The program's language

var (
	current atomic.Pointer[Texts]
	english = sync.OnceValue(func() *Texts { return Load("en", nil) })
	byCode  sync.Map // code → *Texts with the shared texts only
)

// Use makes t the language this program speaks in the texts its packages print: the
// installer's plan, DNS protection, the recovery report, the text file and the rest.
func Use(t *Texts) {
	if t != nil {
		current.Store(t)
	}
}

// Current is the language this program speaks, English until Use chooses another.
func Current() *Texts {
	if t := current.Load(); t != nil {
		return t
	}
	return english()
}

// T is the text for key in the program's language, with {name} filled in from pairs.
func T(key string, args ...any) string { return Current().T(key, args...) }

// In is a language's shared texts by its code, such as "de", for a text that must be
// written in a language other than the program's.
func In(code string) *Texts {
	if t, ok := byCode.Load(code); ok {
		return t.(*Texts)
	}
	t, _ := byCode.LoadOrStore(code, Load(code, nil))
	return t.(*Texts)
}

// Width is how many columns s takes in a terminal: wide East Asian characters take
// two, combining marks none.
func Width(s string) int {
	w := 0
	for _, r := range s {
		switch {
		case unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf):
		case r >= 0x1100 && r <= 0x115F, r >= 0x2E80 && r <= 0xA4CF, r >= 0xAC00 && r <= 0xD7A3,
			r >= 0xF900 && r <= 0xFAFF, r >= 0xFE30 && r <= 0xFE4F, r >= 0xFF00 && r <= 0xFF60,
			r >= 0xFFE0 && r <= 0xFFE6, r >= 0x20000 && r <= 0x3FFFD:
			w += 2
		default:
			w++
		}
	}
	return w
}

// Labels are the texts for keys in the program's language, each filled with spaces
// to the width of the widest, so that what follows them lines up.
func Labels(keys ...string) []string {
	out := make([]string, len(keys))
	widest := 0
	for i, k := range keys {
		out[i] = T(k)
		widest = max(widest, Width(out[i]))
	}
	for i := range out {
		out[i] += strings.Repeat(" ", widest-Width(out[i]))
	}
	return out
}
