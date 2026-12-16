// Package locale is what the app and the command share about languages. The
// languages, which of them the computer asks for, plural forms and the shared texts
// are in locale/lang, which every package can use. This package adds the words for
// what the app and the command both show (say.go): why a site is blocked, the
// padlock's reasons, the protection's state and the like.
package locale

import "extrablocker/locale/lang"

// Languages are the 9 Extra Blocker is translated into, English first as the fallback.
var Languages = lang.Languages

// Match finds the language for a tag such as sv-SE, zh-Hant-TW or en_US.UTF-8, and
// its region. Anything else is English.
func Match(tag string) (code, region string) { return lang.Match(tag) }

// Tag is a language with a region, which Match reads as the same language.
func Tag(code, region string) string { return lang.Tag(code, region) }

// System is the computer's language, EXTRABLOCKER_LANG first.
func System() string { return lang.System() }

// PluralForms are the categories a language's plural texts must have.
func PluralForms(code string) []string { return lang.PluralForms(code) }

// Texts are one language's texts, merged over English, with the words of say.go.
type Texts struct{ *lang.Texts }

// Load reads the texts for code: the shared ones, then the program's own with read.
func Load(code string, read func(code string) ([]byte, error)) *Texts {
	return &Texts{lang.Load(code, read)}
}

// Use makes t the language the program speaks, also in the texts that core, protect,
// install and service print (the text file, the plans, the recovery report).
func Use(t *Texts) {
	if t != nil {
		lang.Use(t.Texts)
	}
}
