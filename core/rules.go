package core

// Domain rules: parsing, matching and the block decision.

import (
	"regexp"
	"sort"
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
	Note string // set when the input was normalized, in the program's language
	// NoteCode says the same for the app: "covered" (Note's *.x.y already covers the
	// domain, NoteFrom is what was typed) or "stars" (the stars were dropped).
	NoteCode, NoteFrom string
}

type RuleError struct {
	Code    string // empty, whitespace, path, unknown-tld, internal-wildcard, not-a-domain, protected
	Detail  string
	Domains []string
}

func (e *RuleError) Error() string { return e.Message() }

// Message says why the text is not a rule, in the program's language (lang.Use).
func (e *RuleError) Message() string {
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

// DNSUnsafe are domains a DNS block would take out from under macOS itself.
var DNSUnsafe = map[string]string{
	"apple.com": "push notifications, software updates, Apple ID sign-in and macOS captive-portal detection",
}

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
		if domain, ok := IDNADomain(strings.TrimRight(m[1], "*")); ok {
			return ParsedRule{Text: domain, Base: domain, Kind: RuleDomain,
				Note:     lang.T("hint.covered", "typed", "*."+m[1], "rule", domain),
				NoteCode: "covered", NoteFrom: "*." + m[1]}, nil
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
	if domain, ok := IDNADomain(core); ok {
		r := ParsedRule{Text: domain, Base: domain, Kind: RuleDomain}
		if leading || trailing {
			r.Note, r.NoteCode = lang.T("hint.stars"), "stars"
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
		if hits := ProtectedHits(r.Base); len(hits) > 0 {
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

func Specificity(base string) int {
	if base == "" {
		return 0
	}
	return strings.Count(base, ".") + 1
}

func Matches(host, base string) bool {
	return base == "" || host == base || strings.HasSuffix(host, "."+base)
}

func ProtectedHits(base string) []string {
	if Specificity(base) < 2 {
		return nil
	}
	var hits []string
	for d := range DNSUnsafe {
		if Matches(d, base) {
			hits = append(hits, d)
		}
	}
	sort.Strings(hits)
	return hits
}

// LongestMatch returns the most specific matching rule and its specificity.
func LongestMatch(host string, rules []string) (string, int, bool) {
	best, score, found := "", -1, false
	for _, text := range rules {
		base := BaseOf(text)
		if !Matches(host, base) {
			continue
		}
		if s := Specificity(base); !found || s > score {
			best, score, found = text, s, true
		}
	}
	return best, score, found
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
	return IDNADomain(s)
}

// IDNADomain writes a name the way DNS has it, with punycode for other letters.
func IDNADomain(value string) (string, bool) {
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
	Block     string
	Exception string
	Matches   bool `json:"-"` // The block wins over any exception, regardless of schedule.
	Blocks    bool
}

type Decision struct {
	Host     string
	Verdicts []ListVerdict
}

func (d Decision) BlockedBy() []string {
	var names []string
	for _, v := range d.Verdicts {
		if v.Blocks {
			names = append(names, v.List.Name)
		}
	}
	return names
}

func (d Decision) Blocked() bool { return len(d.BlockedBy()) > 0 }

// Evaluate is decision_for_domain: blocked if any active list blocks. Inside one list
// the more specific rule wins, and an exact tie keeps the exception.
func Evaluate(host string, p Policy, minuteOfWeek int) Decision {
	d := Decision{Host: host}
	for _, l := range p.Lists {
		active := IsActive(l, minuteOfWeek)
		b, bs, bok := LongestMatch(host, l.Blocks)
		e, es, eok := LongestMatch(host, l.Exceptions)
		matches := bok && (!eok || bs > es)
		v := ListVerdict{List: l, Active: active, Matches: matches, Blocks: active && matches}
		if bok {
			v.Block = b
		}
		if eok {
			v.Exception = e
		}
		d.Verdicts = append(d.Verdicts, v)
	}
	return d
}
