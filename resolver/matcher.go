package resolver

import (
	"sort"
	"strconv"
	"strings"

	"extrablocker/core"
)

// Matcher is the policy compiled for one minute of the week: the active lists as
// hash sets, so a query costs a few map lookups instead of a scan of every rule.
// It decides exactly like core.Evaluate (resolver_test.go compares the two).
type Matcher struct {
	lists []listSets
	// Active is the ids of the lists active this minute, sorted. When it changes, the
	// service flushes the system's DNS cache so a schedule takes effect at once.
	Active []string
	// zones are the internal zones to send to the network's own resolver this
	// minute: the configured ones the policy does not block.
	zones []string
}

type listSets struct {
	blocks     map[string]struct{}
	exceptions map[string]struct{}
}

// Compile builds the matcher for minuteOfWeek.
func Compile(p core.Policy, minuteOfWeek int, networkZones []string) *Matcher {
	m := &Matcher{}
	for _, l := range p.Lists {
		if !core.IsActive(l, minuteOfWeek) || len(l.Blocks) == 0 {
			continue
		}
		s := listSets{blocks: make(map[string]struct{}, len(l.Blocks)), exceptions: make(map[string]struct{}, len(l.Exceptions))}
		for _, r := range l.Blocks {
			s.blocks[core.BaseOf(r)] = struct{}{}
		}
		for _, r := range l.Exceptions {
			s.exceptions[core.BaseOf(r)] = struct{}{}
		}
		m.lists = append(m.lists, s)
		m.Active = append(m.Active, l.ID)
	}
	sort.Strings(m.Active)
	for _, z := range networkZones {
		z = strings.ToLower(strings.TrimSuffix(z, "."))
		if z != "" && !m.Blocked(z) {
			m.zones = append(m.zones, z)
		}
	}
	return m
}

// Blocked reports whether any active list blocks host. host is lower case without a
// trailing dot. Inside one list the more specific rule wins and an exact tie keeps
// the exception.
func (m *Matcher) Blocked(host string) bool {
	for _, s := range m.lists {
		b := longest(host, s.blocks)
		if b < 0 {
			continue
		}
		if e := longest(host, s.exceptions); e < 0 || b > e {
			return true
		}
	}
	return false
}

// longest is the specificity (label count) of the most specific base in set that
// matches host, or -1. The bases that match a host are exactly its suffixes that
// start at a label, plus "" for the whole internet.
func longest(host string, set map[string]struct{}) int {
	if len(set) == 0 {
		return -1
	}
	if host == "" {
		if _, ok := set[""]; ok {
			return 0
		}
		return -1
	}
	labels := strings.Count(host, ".") + 1
	suffix := host
	for {
		if _, ok := set[suffix]; ok {
			return labels
		}
		i := strings.IndexByte(suffix, '.')
		if i < 0 {
			break
		}
		suffix = suffix[i+1:]
		labels--
	}
	if _, ok := set[""]; ok {
		return 0
	}
	return -1
}

// Zone returns the internal zone host belongs to, if it should go to the network's
// own resolver this minute.
func (m *Matcher) Zone(host string) (string, bool) {
	for _, z := range m.zones {
		if core.Matches(host, z) {
			return z, true
		}
	}
	return "", false
}

// privateReverse are the reverse zones of RFC 6303 (private, loopback, link-local and
// documentation addresses). Like dnsmasq's bogus-priv, they are answered "no such
// name" here instead of leaking to the public resolver.
var privateReverse = func() []string {
	z := []string{"10.in-addr.arpa", "168.192.in-addr.arpa", "0.in-addr.arpa", "127.in-addr.arpa",
		"254.169.in-addr.arpa", "2.0.192.in-addr.arpa", "100.51.198.in-addr.arpa", "113.0.203.in-addr.arpa",
		"255.255.255.255.in-addr.arpa", "d.f.ip6.arpa", "c.f.ip6.arpa", "8.e.f.ip6.arpa", "9.e.f.ip6.arpa",
		"a.e.f.ip6.arpa", "b.e.f.ip6.arpa", "8.b.d.0.1.0.0.2.ip6.arpa",
		strings.Repeat("0.", 32) + "ip6.arpa", "1." + strings.Repeat("0.", 31) + "ip6.arpa"}
	for i := 16; i <= 31; i++ {
		z = append(z, strconv.Itoa(i)+".172.in-addr.arpa")
	}
	return z
}()

func isPrivateReverse(host string) bool {
	if !strings.HasSuffix(host, ".arpa") {
		return false
	}
	for _, z := range privateReverse {
		if core.Matches(host, z) {
			return true
		}
	}
	return false
}
