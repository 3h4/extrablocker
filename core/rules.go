package core

// Domain rules: parsing, matching and the block decision.

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"extrablocker/locale/lang"
)

type RuleKind int

const (
	RuleAll RuleKind = iota
	RuleTLD
	RuleDomain
)

type ParsedRule struct {
	Text string // canonical text stored in the policy
	Base string // matching base: "" (everything), "se", "youtube.com"
	Kind RuleKind
	// NoteCode says what was made of the text on the way in: "covered" (x.y covers *.x.y
	// already, NoteFrom is what was typed) or "stars" (the stars were dropped).
	NoteCode, NoteFrom string
}

// Note says the same in the program's language (lang.Use), and nothing when the rule is as
// it was typed.
func (r ParsedRule) Note() string {
	switch r.NoteCode {
	case "covered":
		return lang.T("hint.covered", "typed", r.NoteFrom, "rule", Display(r.Text))
	case "stars":
		return lang.T("hint.stars")
	}
	return ""
}

type RuleError struct {
	Code    string // empty, whitespace, path, unknown-tld, internal-wildcard, not-a-domain, protected
	Detail  string
	Domains []string
}

// Error says why the text is not a rule, in the program's language (lang.Use).
func (e *RuleError) Error() string {
	t := lang.Current()
	switch e.Code {
	case "empty", "whitespace", "path", "internal-wildcard":
		return t.T("rule." + e.Code)
	case "unknown-tld":
		return t.T("rule.unknown-tld", "tld", e.Detail)
	case "protected":
		return t.T("rule.protected", "domains", t.Join(e.Domains))
	}
	return t.T("rule.not-a-domain")
}

var knownCCTLDs = toSet(strings.Fields(`
ac ad ae af ag ai al am ao aq ar as at au aw ax az
ba bb bd be bf bg bh bi bj bm bn bo br bs bt bw by bz
ca cc cd cf cg ch ci ck cl cm cn co cr cu cv cw cx cy cz
de dj dk dm do dz
ec ee eg er es et eu
fi fj fk fm fo fr
ga gd ge gf gg gh gi gl gm gn gp gq gr gs gt gu gw gy
hk hm hn hr ht hu
id ie il im in io iq ir is it
je jm jo jp
ke kg kh ki km kn kp kr kw ky kz
la lb lc li lk lr ls lt lu lv ly
ma mc md me mg mh mk ml mm mn mo mp mq mr ms mt mu mv mw mx my mz
na nc ne nf ng ni nl no np nr nu nz
om
pa pe pf pg ph pk pl pm pn pr ps pt pw py
qa
re ro rs ru rw
sa sb sc sd se sg sh si sk sl sm sn so sr ss st su sv sx sy sz
tc td tf tg th tj tk tl tm tn to tr tt tv tw tz
ua ug uk us uy uz
va vc ve vg vi vn vu
wf ws
ye yt
za zm zw`))

var knownGenericTLDs = toSet([]string{"app", "biz", "com", "dev", "edu", "gov", "info", "int", "mil", "name",
	"net", "news", "online", "org", "pro", "site", "store", "tech", "xyz", "xxx"})

// dnsUnsafe are domains a DNS block would take out from under macOS itself. Push
// notifications, software updates, the Apple ID and the login pages of public networks
// need apple.com.
var dnsUnsafe = []string{"apple.com"}

var (
	reTLD       = regexp.MustCompile(`^\*\.([^.*/]+)$`)
	reSubdomain = regexp.MustCompile(`^\*\.([^*/]+)\*?$`)
	reLabel     = regexp.MustCompile(`^[a-z0-9-]+$`)
)

func toSet(items []string) map[string]bool {
	m := map[string]bool{}
	for _, s := range items {
		m[s] = true
	}
	return m
}

// Parse parses one rule: a domain, a whole top-level domain (*.se) or everything (*).
func Parse(rawValue string) (ParsedRule, *RuleError) {
	raw := strings.TrimSpace(rawValue)
	lowered := strings.ToLower(raw)
	if raw == "" {
		return ParsedRule{}, &RuleError{Code: "empty"}
	}
	if raw == "*" || raw == "*.*" {
		return ParsedRule{Text: "*", Base: "", Kind: RuleAll}, nil
	}
	for _, r := range raw {
		if unicode.IsSpace(r) || r == 0 {
			return ParsedRule{}, &RuleError{Code: "whitespace"}
		}
	}
	if strings.Contains(lowered, "://") || strings.HasPrefix(lowered, "file:") ||
		strings.ContainsAny(raw, "/?#") {
		return ParsedRule{}, &RuleError{Code: "path"}
	}
	if m := reTLD.FindStringSubmatch(lowered); m != nil {
		suffix := m[1]
		ascii, ok := idnaLabel(suffix)
		if ok && reLabel.MatchString(ascii) && (knownCCTLDs[ascii] || knownGenericTLDs[ascii]) {
			return ParsedRule{Text: "*." + ascii, Base: ascii, Kind: RuleTLD}, nil
		}
		return ParsedRule{}, &RuleError{Code: "unknown-tld", Detail: suffix}
	}
	if m := reSubdomain.FindStringSubmatch(lowered); m != nil && strings.Contains(m[1], ".") {
		if domain, ok := idnaDomain(strings.TrimRight(m[1], "*")); ok {
			return ParsedRule{Text: domain, Base: domain, Kind: RuleDomain, NoteCode: "covered", NoteFrom: "*." + m[1]}, nil
		}
	}
	core := lowered
	leading := strings.HasPrefix(core, "*")
	trailing := strings.HasSuffix(core, "*")
	if leading {
		core = core[1:]
	}
	if trailing && core != "" {
		core = core[:len(core)-1]
	}
	if strings.Contains(core, "*") {
		return ParsedRule{}, &RuleError{Code: "internal-wildcard"}
	}
	if domain, ok := idnaDomain(core); ok {
		r := ParsedRule{Text: domain, Base: domain, Kind: RuleDomain}
		if leading || trailing {
			r.NoteCode = "stars"
		}
		return r, nil
	}
	return ParsedRule{}, &RuleError{Code: "not-a-domain"}
}

// ParseUserInput parses what a person typed. A scheme and a lone trailing slash are
// decoration and are dropped. A real path stays an error: blocking the whole domain
// instead would widen the rule.
func ParseUserInput(input string) (ParsedRule, *RuleError) {
	s := strings.TrimSpace(input)
	for _, scheme := range []string{"https://", "http://"} {
		if strings.HasPrefix(strings.ToLower(s), scheme) {
			s = s[len(scheme):]
		}
	}
	if strings.HasSuffix(s, "/") && !strings.Contains(s[:len(s)-1], "/") {
		s = s[:len(s)-1]
	}
	r, err := Parse(s)
	if err == nil {
		if hits := protectedHits(r.Base); len(hits) > 0 {
			return ParsedRule{}, &RuleError{Code: "protected", Domains: hits}
		}
	}
	return r, err
}

// BaseOf is the matching base of a canonical rule text. Policies only hold canonical
// texts (Validate enforces it), so no parsing is needed.
func BaseOf(text string) string {
	if text == "*" {
		return ""
	}
	if strings.HasPrefix(text, "*.") {
		return text[2:]
	}
	return text
}

func IsBroad(text string) bool { return text == "*" || strings.HasPrefix(text, "*.") }

// specificity is how many names a base has: 0 for everything, 1 for se, 2 for smhi.se.
func specificity(base string) int {
	if base == "" {
		return 0
	}
	return strings.Count(base, ".") + 1
}

func Matches(host, base string) bool {
	return base == "" || host == base || strings.HasSuffix(host, "."+base)
}

// protectedHits are the domains in dnsUnsafe that a rule for one domain would block.
func protectedHits(base string) []string {
	if specificity(base) < 2 {
		return nil
	}
	var hits []string
	for _, d := range dnsUnsafe {
		if Matches(d, base) {
			hits = append(hits, d)
		}
	}
	return hits
}

// longestMatch is the most specific rule for a host and how specific it is, "" and -1
// without one.
func longestMatch(host string, rules []string) (string, int) {
	best, score := "", -1
	for _, text := range rules {
		base := BaseOf(text)
		if s := specificity(base); s > score && Matches(host, base) {
			best, score = text, s
		}
	}
	return best, score
}

// NormalizeHost turns what was typed into "why" into a host name.
func NormalizeHost(input string) (string, bool) {
	s := strings.ToLower(strings.TrimSpace(input))
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	if i := strings.LastIndex(s, ":"); i >= 0 {
		if _, err := strconv.Atoi(s[i+1:]); err == nil {
			s = s[:i]
		}
	}
	return idnaDomain(s)
}

// idnaDomain writes a name the way DNS has it, with punycode for other letters.
func idnaDomain(value string) (string, bool) {
	v := strings.TrimSpace(value)
	v = strings.TrimRight(v, ".")
	v = strings.ToLower(v)
	if v == "" || len([]rune(v)) > 253 || strings.HasPrefix(v, ".") || strings.Contains(v, "..") {
		return "", false
	}
	if isIPv4(v) {
		return "", false
	}
	labels := strings.Split(v, ".")
	if len(labels) < 2 {
		return "", false
	}
	out := make([]string, 0, len(labels))
	for _, label := range labels {
		if label == "" || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return "", false
		}
		enc, ok := idnaLabel(label)
		if !ok || len(enc) > 63 || !reLabel.MatchString(enc) {
			return "", false
		}
		out = append(out, enc)
	}
	return strings.Join(out, "."), true
}

func idnaLabel(label string) (string, bool) {
	l := strings.ToLower(label)
	ascii := true
	for _, r := range l {
		if r >= 128 {
			ascii = false
			break
		}
	}
	if ascii {
		return l, true
	}
	p, ok := punyEncode(l)
	if !ok {
		return "", false
	}
	return "xn--" + p, true
}

// Display shows punycode labels as letters: "xn--krkonventet-…" → "körkonventet".
func Display(text string) string {
	labels := strings.Split(text, ".")
	for i, l := range labels {
		if strings.HasPrefix(l, "xn--") {
			if d, ok := punyDecode(l[4:]); ok {
				labels[i] = d
			}
		}
	}
	return strings.Join(labels, ".")
}

func isIPv4(v string) bool {
	parts := strings.Split(v, ".")
	if len(parts) != 4 {
		return false
	}
	for _, p := range parts {
		if p == "" {
			return false
		}
		n, err := strconv.Atoi(p)
		if err != nil || n > 255 || strings.ContainsAny(p, "+-") {
			return false
		}
	}
	return true
}

// ListVerdict is one list's part of a decision.
type ListVerdict struct {
	List      List
	Active    bool
	Block     string // the rule that matches, "" without one
	Exception string
	Matches   bool // the block wins over any exception, whatever the schedule says
	Blocks    bool
}

type Decision struct{ Verdicts []ListVerdict }

// BlockedBy are the names of the lists that block the host, as people read them.
func (d Decision) BlockedBy() []string {
	var names []string
	for _, v := range d.Verdicts {
		if v.Blocks {
			names = append(names, ListName(v.List.Name))
		}
	}
	return names
}

func (d Decision) Blocked() bool {
	return slices.ContainsFunc(d.Verdicts, func(v ListVerdict) bool { return v.Blocks })
}

// Evaluate says whether a host is blocked: it is if any active list blocks it. Inside one
// list the more specific rule wins, and an exact tie keeps the exception.
func Evaluate(host string, p Policy, minuteOfWeek int) Decision {
	var d Decision
	for _, l := range p.Lists {
		active := IsActive(l, minuteOfWeek)
		block, bs := longestMatch(host, l.Blocks)
		exception, es := longestMatch(host, l.Exceptions)
		matches := bs > es
		d.Verdicts = append(d.Verdicts, ListVerdict{List: l, Active: active, Block: block, Exception: exception, Matches: matches, Blocks: active && matches})
	}
	return d
}
