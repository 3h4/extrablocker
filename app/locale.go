package main

// The app's languages. Every text a person reads is in frontend/lang/<code>.json, one
// file per language, which Go and the interface share, over the texts the command
// shows too (locale/lang). The app follows the computer's language until the picker
// at the bottom left of Overview chooses another, and falls back to English, key by key.
// Weekdays, the clock (24 hours or AM and PM), the first day of the week and plurals
// follow the language and, where it has one, the region.

import (
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"sync"

	"extrablocker/locale"
)

// Language is what the interface needs: the texts, merged with English, and how to
// write times and weeks.
type Language struct {
	Code     string // one of locale.Languages
	Tag      string // such as en-GB, the language with the computer's region, for numbers
	Hour12   bool
	FirstDay int // 0 is Sunday
	Texts    map[string]any
	System   string   // the computer's language, one of locale.Languages
	Choices  []Choice // what the picker offers after the computer's language
	texts    *locale.Texts
}

// Choice is a language in the picker, by its own name.
type Choice struct{ Code, Name string }

// languageNames are the languages by their own names, as the website writes them.
var languageNames = map[string]string{
	"en": "English", "sv": "Svenska", "de": "Deutsch", "ja": "日本語", "fr": "Français",
	"es": "Español", "pt": "Português", "zh": "简体中文", "zh-Hant": "繁體中文",
}

// choices are the 9 languages in the order of locale.Languages, as on the website.
func choices() []Choice {
	out := make([]Choice, len(locale.Languages))
	for i, code := range locale.Languages {
		out[i] = Choice{Code: code, Name: languageNames[code]}
	}
	return out
}

// forPicker is a language with what the picker shows: the computer's language,
// system as locale.System gives it, and the choices.
func (l Language) forPicker(system string) Language {
	l.System, _ = locale.Match(system)
	l.Choices = choices()
	return l
}

var (
	langMu   sync.Mutex
	current  *Language
	langFile = func(code string) ([]byte, error) { return fs.ReadFile(assets, "frontend/lang/"+code+".json") }
)

// lang is the language in use, the computer's until SetLanguage chooses another.
func lang() *Language {
	langMu.Lock()
	defer langMu.Unlock()
	if current == nil {
		current = newLanguage(locale.System())
	}
	return current
}

// Language is the language the app speaks, for the interface.
func (a *App) Language() Language { return lang().forPicker(locale.System()) }

// SetLanguage chooses the language: one from the picker, such as "sv", or the
// computer's with "". A language without a region takes the computer's, so the clock
// and the first day of the week stay as the computer has them. The preview passes
// ?lang=, which may be a whole tag such as "de-AT". The window's menu follows.
func (a *App) SetLanguage(tag string) Language {
	system := locale.System()
	if tag == "" {
		tag = system
	} else if code, region := locale.Match(tag); region == "" {
		if _, own := locale.Match(system); own != "" {
			tag = locale.Tag(code, own)
		}
	}
	l := newLanguage(tag)
	langMu.Lock()
	current = l
	langMu.Unlock()
	a.relabelMenu()
	return l.forPicker(system)
}

func newLanguage(tag string) *Language {
	code, region := locale.Match(tag)
	l := &Language{Code: code, Tag: tag, texts: locale.Load(code, langFile)}
	locale.Use(l.texts) // the text file, the plans and the rest speak it too
	l.Texts = l.texts.Raw()
	if l.Tag == "" {
		l.Tag = code
	}
	l.Hour12, l.FirstDay = clockAndWeek(code, region)
	return l
}

// clockAndWeek says whether a language and region write 12 hour times, and on which
// day their week starts, as CLDR (in ICU) has it.
func clockAndWeek(code, region string) (hour12 bool, firstDay int) {
	hour12 = code == "en" || code == "zh-Hant"
	switch {
	case code == "en" && strings.Contains(" "+en24h+" ", " "+region+" "):
		hour12 = false
	case code == "zh" && strings.Contains(" HK SG MO ", " "+region+" "):
		hour12 = true
	case code == "es" && strings.Contains(" "+es12h+" ", " "+region+" "):
		hour12 = true
	case code == "fr" && strings.Contains(" DZ TN ", " "+region+" "):
		hour12 = true
	}
	// Without a region, the language's main country decides.
	firstDay = 1
	if code == "en" || code == "pt" || code == "ja" || code == "zh-Hant" {
		firstDay = 0
	}
	if region != "" {
		firstDay = 1
		switch {
		case strings.Contains(" "+sundayFirst+" ", " "+region+" "):
			firstDay = 0
		case strings.Contains(" "+saturdayFirst+" ", " "+region+" "):
			firstDay = 6
		case region == "MV":
			firstDay = 5
		}
	}
	return hour12, firstDay
}

// From ICU: the regions whose week starts on Sunday or Saturday, and where English
// writes 24 hours and Spanish 12.
const (
	sundayFirst   = "AG AS BD BR BS BT BW BZ CA CO DM DO ET GT GU HK HN ID IL IN IS JM JP KE KH KR LA MH MM MO MT MX MZ NI NP PA PE PH PK PR PT PY SA SG SV TH TT TW UM US VE VI WS YE ZA ZW"
	saturdayFirst = "AF BH DJ DZ EG IQ IR JO KW LY OM QA SD SY"
	en24h         = "AI AT BE BI BW BZ CC CH CK CM CX CZ DE DG DK EE ES FI FK FR GB GE GG GI GS HU ID IE IL IM IO IT JE JP KE LT LV MG MS MT MU MV NF NG NL NO NR NU PL PN PT RO RW SC SE SH SI SK SX TK TV TZ UA UG UK ZA ZW"
	es12h         = "AR BO CL CO CR CU DO EC GT HN MX NI PA PE PH PR PY SV US UY VE"
)

// Texts

// T is a text with its {name} filled in from pairs of name and value. With an "n" the
// text can have plural forms.
func T(key string, args ...any) string { return lang().texts.T(key, args...) }

// Times and days

// Clock is a minute of the day as the language writes it: 21:05 or 9:05 PM. 1440 is
// midnight at the end of the day.
func Clock(m int) string {
	l := lang()
	h, mm := (m/60)%24, m%60
	if m >= 1440 && !l.Hour12 {
		return "24:00"
	}
	if !l.Hour12 {
		return fmt.Sprintf("%02d:%02d", h, mm)
	}
	ap := l.texts.T("time.am")
	if h >= 12 {
		ap = l.texts.T("time.pm")
	}
	h12 := h % 12
	if h12 == 0 {
		h12 = 12
	}
	return l.texts.T("time.12h", "h", strconv.Itoa(h12), "mm", fmt.Sprintf("%02d", mm), "ap", ap)
}

// Day is a weekday's short name (0 is Sunday), as in a heading, and DayIn as inside a
// sentence.
func Day(d int) string   { return T("day." + strconv.Itoa(((d%7)+7)%7)) }
func DayIn(d int) string { return T("dayIn." + strconv.Itoa(((d%7)+7)%7)) }

// DayAndClock is a minute of the week as "tue 14:10".
func DayAndClock(m int) string {
	return T("time.dayClock", "day", DayIn(m/1440), "time", Clock(m%1440))
}

// WeekDays are the days in the order the language's week runs.
func WeekDays() []int {
	first := lang().FirstDay
	out := make([]int, 7)
	for i := range out {
		out[i] = (first + i) % 7
	}
	return out
}

// Join puts names together: "a", "a and b", "a, b and c".
func Join(items []string) string { return lang().texts.Join(items) }

// Duration is a number of minutes: 45 min, 2 h, 1.5 h.
func Duration(minutes int) string { return lang().texts.Duration(minutes) }
