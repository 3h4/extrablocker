package resolver

import (
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"extrablocker/core"
)

// A small upstream for tests: answers every question with one A record, or stays
// silent, or refuses.
type fakeUpstream struct {
	addr  string
	pc    net.PacketConn
	ln    net.Listener
	mode  string // "answer", "silent", "refuse", "truncate"
	ip    []byte
	count atomic.Int64
}

func startUpstream(t *testing.T, mode string, ip []byte) *fakeUpstream {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", pc.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	u := &fakeUpstream{addr: pc.LocalAddr().String(), pc: pc, ln: ln, mode: mode, ip: ip}
	go func() {
		buf := make([]byte, 65535)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			if resp := u.reply(buf[:n], false); resp != nil {
				_, _ = pc.WriteTo(resp, from)
			}
		}
	}()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				var l [2]byte
				if _, err := c.Read(l[:]); err != nil {
					return
				}
				msg := make([]byte, binary.BigEndian.Uint16(l[:]))
				if _, err := c.Read(msg); err != nil {
					return
				}
				if resp := u.reply(msg, true); resp != nil {
					out := binary.BigEndian.AppendUint16(nil, uint16(len(resp)))
					_, _ = c.Write(append(out, resp...))
				}
			}()
		}
	}()
	t.Cleanup(func() { pc.Close(); ln.Close() })
	return u
}

func (u *fakeUpstream) reply(msg []byte, tcp bool) []byte {
	u.count.Add(1)
	q, err := ParseQuestion(msg)
	if err != nil {
		return nil
	}
	switch u.mode {
	case "silent":
		return nil
	case "refuse":
		return Reply(msg, q, rcodeRefused, nil)
	case "truncate":
		if !tcp {
			r := Reply(msg, q, rcodeNoError, nil)
			r[2] |= 0x02
			return r
		}
	}
	return Reply(msg, q, rcodeNoError, u.ip)
}

func policyFor(lists ...core.List) core.Policy {
	p := core.Policy{Version: 1, Lists: lists}
	p.Normalize()
	return p
}

func list(id string, blocks, exceptions []string) core.List {
	l := core.NewList(id, id, "#000000")
	l.Blocks, l.Exceptions = blocks, exceptions
	return l
}

func ask(t *testing.T, r *Resolver, name string, qtype uint16) (int, []byte) {
	t.Helper()
	query := BuildQuery(0x1234, name, qtype)
	resp := r.Answer(query, false)
	if resp == nil {
		t.Fatalf("%s: no reply", name)
	}
	if id(resp) != 0x1234 || !isResponse(resp) {
		t.Fatalf("%s: reply has the wrong id or is not a response", name)
	}
	a, _ := FirstA(resp)
	return rcode(resp), a
}

func TestDecisionsAndLocalAnswers(t *testing.T) {
	up := startUpstream(t, "answer", []byte{192, 0, 2, 1})
	r := New(Config{Upstreams: []string{up.addr}})
	r.SetPolicy(policyFor(
		list("a", []string{"youtube.com", "*.se"}, []string{"music.youtube.com", "smhi.se", "trafikverket.se"}),
		list("b", []string{"trafikverket.se"}, nil),
	))
	cases := []struct {
		name  string
		qtype uint16
		code  int
	}{
		{"youtube.com", typeA, rcodeNXDomain},
		{"WWW.YouTube.com", typeAAAA, rcodeNXDomain},
		{"music.youtube.com", typeA, rcodeNoError},      // the exception is more specific
		{"x.music.youtube.com", typeA, rcodeNoError},    // and covers subdomains
		{"aftonbladet.se", typeA, rcodeNXDomain},        // *.se
		{"www.smhi.se", typeA, rcodeNoError},            // excepted under *.se
		{"trafikverket.se", typeA, rcodeNXDomain},       // excepted in a, blocked in b
		{"example.com", 65, rcodeNoError},               // HTTPS record, forwarded
		{"printer", typeA, rcodeNXDomain},               // one label, never sent out
		{"printer", 16, rcodeNoError},                   // TXT is not covered by domain-needed
		{"1.1.168.192.in-addr.arpa", 12, rcodeNXDomain}, // private reverse
		{"1.1.1.1.in-addr.arpa", 12, rcodeNoError},      // public reverse is forwarded
	}
	for _, c := range cases {
		if code, _ := ask(t, r, c.name, c.qtype); code != c.code {
			t.Errorf("%s type %d: rcode %d, want %d", c.name, c.qtype, code, c.code)
		}
	}
	if code, a := ask(t, r, HealthName, typeA); code != 0 || !net.IP(a).Equal(net.IPv4(127, 0, 0, 1)) {
		t.Errorf("health: rcode %d, a %v", code, a)
	}
	if code, a := ask(t, r, "example.com", typeA); code != 0 || !net.IP(a).Equal(net.IPv4(192, 0, 2, 1)) {
		t.Errorf("forwarded answer lost: %d %v", code, a)
	}
	if s := r.Stats(); s.Blocked != 4 {
		t.Errorf("stats: %+v", s)
	}
}

func TestTotalBlockStillAnswersHealthAndExceptions(t *testing.T) {
	up := startUpstream(t, "answer", []byte{192, 0, 2, 7})
	r := New(Config{Upstreams: []string{up.addr}})
	r.SetPolicy(policyFor(list("sleep", []string{"*"}, []string{"sr.se"})))
	if code, _ := ask(t, r, "google.com", typeA); code != rcodeNXDomain {
		t.Error("* must block everything")
	}
	if code, _ := ask(t, r, "", 2); code != rcodeNXDomain {
		t.Error("* must block the root too, like address=/#/")
	}
	if code, _ := ask(t, r, "p4.sr.se", typeA); code != 0 {
		t.Error("an exception must work under *")
	}
	if code, a := ask(t, r, HealthName, typeA); code != 0 || a == nil {
		t.Error("the health name must answer under a total block")
	}
}

func TestScheduleTakesEffectWithoutReload(t *testing.T) {
	up := startUpstream(t, "answer", []byte{192, 0, 2, 1})
	r := New(Config{Upstreams: []string{up.addr}})
	night := list("night", []string{"youtube.com"}, nil)
	night.Schedule = []core.Period{core.NewPeriod([]int{0, 1, 2, 3, 4, 5, 6}, 21*60+30, 6*60)}
	r.SetPolicy(policyFor(night))
	now := time.Date(2026, 12, 10, 21, 29, 0, 0, time.Local)
	r.Now = func() time.Time { return now }
	if code, _ := ask(t, r, "youtube.com", typeA); code != 0 {
		t.Fatal("open at 21:29")
	}
	now = now.Add(time.Minute)
	if code, _ := ask(t, r, "youtube.com", typeA); code != rcodeNXDomain {
		t.Fatal("blocked at 21:30")
	}
	if got := r.Matcher().Active; len(got) != 1 || got[0] != "night" {
		t.Errorf("active lists: %v", got)
	}
}

func TestNetworkZones(t *testing.T) {
	public := startUpstream(t, "answer", []byte{192, 0, 2, 1})
	local := startUpstream(t, "answer", []byte{10, 0, 0, 5})
	r := New(Config{Upstreams: []string{public.addr}, NetworkZones: []string{"office.example.se"}})
	r.SetNetworkDNS([]string{local.addr})
	r.SetPolicy(policyFor(list("a", []string{"youtube.com"}, nil)))
	if _, a := ask(t, r, "printer1.office.example.se", typeA); !net.IP(a).Equal(net.IPv4(10, 0, 0, 5)) {
		t.Errorf("an internal name must go to the network's DNS, got %v", a)
	}
	if _, a := ask(t, r, "example.se", typeA); !net.IP(a).Equal(net.IPv4(192, 0, 2, 1)) {
		t.Errorf("names outside the zone go to the public resolver, got %v", a)
	}
	// When the policy blocks the zone, it is not forwarded. An exception inside it then
	// goes to the public resolver.
	r.SetPolicy(policyFor(list("a", []string{"*.se"}, []string{"printer1.office.example.se"})))
	if code, _ := ask(t, r, "kdc.office.example.se", typeA); code != rcodeNXDomain {
		t.Error("a blocked zone stays blocked")
	}
	if _, a := ask(t, r, "printer1.office.example.se", typeA); !net.IP(a).Equal(net.IPv4(192, 0, 2, 1)) {
		t.Errorf("an exception in a blocked zone goes to the public resolver, got %v", a)
	}
}

// A zone is one computer's own setting, in config.json. None is built in.
func TestNoBuiltInZones(t *testing.T) {
	if z := DefaultConfig().NetworkZones; len(z) != 0 {
		t.Errorf("built-in network zones: %v", z)
	}
}

func TestFailover(t *testing.T) {
	defer func(s, a, d time.Duration) { stagger, attempt, deadline = s, a, d }(stagger, attempt, deadline)
	stagger, attempt, deadline = 50*time.Millisecond, 300*time.Millisecond, 600*time.Millisecond
	good := startUpstream(t, "answer", []byte{192, 0, 2, 9})
	silent := startUpstream(t, "silent", nil)
	refuse := startUpstream(t, "refuse", nil)
	pol := policyFor()

	r := New(Config{Upstreams: []string{silent.addr, good.addr}})
	r.SetPolicy(pol)
	start := time.Now()
	if _, a := ask(t, r, "example.com", typeA); a == nil {
		t.Error("a silent first upstream must not stop the answer")
	}
	if time.Since(start) > 250*time.Millisecond {
		t.Errorf("the second upstream should start after the stagger, took %v", time.Since(start))
	}

	r = New(Config{Upstreams: []string{refuse.addr, good.addr}})
	r.SetPolicy(pol)
	if _, a := ask(t, r, "example.com", typeA); a == nil {
		t.Error("a refusing upstream must be skipped")
	}

	// The public resolvers unreachable: the network's own DNS answers instead.
	r = New(Config{Upstreams: []string{silent.addr}})
	r.SetPolicy(pol)
	r.SetNetworkDNS([]string{good.addr})
	if _, a := ask(t, r, "example.com", typeA); !net.IP(a).Equal(net.IPv4(192, 0, 2, 9)) {
		t.Errorf("the network's DNS must be the last resort, got %v", a)
	}
	r.SetPolicy(policyFor(list("a", []string{"example.com"}, nil)))
	if code, _ := ask(t, r, "example.com", typeA); code != rcodeNXDomain {
		t.Error("the fallback must never open a blocked name")
	}

	r = New(Config{Upstreams: []string{silent.addr}})
	r.SetPolicy(pol)
	if code, _ := ask(t, r, "example.com", typeA); code != rcodeServFail {
		t.Errorf("no upstream: rcode %d, want SERVFAIL", code)
	}
}

func TestMalformedQueries(t *testing.T) {
	r := New(Config{})
	r.SetPolicy(policyFor())
	if r.Answer([]byte{1, 2, 3}, false) != nil {
		t.Error("a short packet gets no reply")
	}
	resp := BuildQuery(1, "example.com", typeA)
	resp[2] |= 0x80
	if r.Answer(resp, false) != nil {
		t.Error("a response is never answered")
	}
	two := BuildQuery(1, "example.com", typeA)
	two[5] = 2
	if out := r.Answer(two, false); out == nil || rcode(out) != rcodeFormErr {
		t.Error("two questions: FORMERR")
	}
	ptr := BuildQuery(1, "example.com", typeA)
	ptr[12] = 0xc0
	if out := r.Answer(ptr, false); out == nil || rcode(out) != rcodeFormErr {
		t.Error("a pointer in the question: FORMERR")
	}
	dot := []byte{0, 1, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0, 11, 'y', 'o', 'u', 't', 'u', 'b', 'e', '.', 'c', 'o', 'm', 0, 0, 1, 0, 1}
	if out := r.Answer(dot, false); out == nil || rcode(out) != rcodeFormErr {
		t.Error("a dot inside a label: FORMERR")
	}
	update := BuildQuery(1, "example.com", typeA)
	update[2] = 5 << 3
	if out := r.Answer(update, false); out == nil || rcode(out) != rcodeNotImp {
		t.Error("an update: NOTIMP")
	}
}

// askTCP asks for a name on an open TCP connection and returns the reply.
func askTCP(t *testing.T, c net.Conn, name string) []byte {
	t.Helper()
	_ = c.SetDeadline(time.Now().Add(2 * time.Second))
	msg := BuildQuery(78, name, typeA)
	_, _ = c.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(msg))), msg...))
	var l [2]byte
	if _, err := io.ReadFull(c, l[:]); err != nil {
		t.Fatalf("%s over TCP: %v", name, err)
	}
	resp := make([]byte, binary.BigEndian.Uint16(l[:]))
	if _, err := io.ReadFull(c, resp); err != nil {
		t.Fatalf("%s over TCP: %v", name, err)
	}
	return resp
}

// The listeners for real: UDP, TCP, the health check, truncation passed through.
func TestOverTheNetwork(t *testing.T) {
	up := startUpstream(t, "truncate", []byte{192, 0, 2, 3})
	r := New(Config{Listen: []string{"127.0.0.1:0", "[::1]:0"}, Upstreams: []string{up.addr}})
	r.SetPolicy(policyFor(list("a", []string{"youtube.com"}, nil)))
	if err := r.Start(); err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	addr := r.Bound()[0]
	if err := Health(addr, time.Second); err != nil {
		t.Fatalf("health: %v", err)
	}
	// UDP: the upstream truncates, the client sees TC and asks again over TCP.
	c, _ := net.Dial("udp", addr)
	q := BuildQuery(77, "example.com", typeA)
	_, _ = c.Write(q)
	buf := make([]byte, 1500)
	_ = c.SetDeadline(time.Now().Add(2 * time.Second))
	_, err := c.Read(buf)
	c.Close()
	if err != nil || buf[2]&0x02 == 0 {
		t.Fatalf("truncation must reach the client: %v", err)
	}
	tc, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer tc.Close()
	if a, _ := FirstA(askTCP(t, tc, "example.com")); !net.IP(a).Equal(net.IPv4(192, 0, 2, 3)) {
		t.Errorf("TCP answer: %v", a)
	}
	if rcode(askTCP(t, tc, "youtube.com")) != rcodeNXDomain {
		t.Error("blocked over TCP too")
	}
	if got := LocalServers([]string{"127.0.0.1:53", "[::1]:53", "127.0.0.1:5353"}); strings.Join(got, ",") != "127.0.0.1,::1" {
		t.Errorf("LocalServers: %v", got)
	}
}

// A port that was busy at first is taken when it is free, TCP included. Close gives it
// up at once, also while a client keeps a connection open.
func TestStartsWhenABusyPortIsFree(t *testing.T) {
	up := startUpstream(t, "answer", []byte{192, 0, 2, 3})
	busy, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := busy.LocalAddr().String()
	r := New(Config{Listen: []string{addr}, Upstreams: []string{up.addr}})
	if err := r.Start(); err == nil {
		t.Fatal("started on a port that someone else has")
	}
	busy.Close()
	if err := r.Start(); err != nil {
		t.Fatal(err)
	}
	if err := Health(addr, time.Second); err != nil {
		t.Errorf("health: %v", err)
	}
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if a, _ := FirstA(askTCP(t, c, "example.com")); !net.IP(a).Equal(net.IPv4(192, 0, 2, 3)) {
		t.Errorf("TCP answer: %v", a)
	}
	began := time.Now()
	r.Close()
	if took := time.Since(began); took > 2*time.Second {
		t.Errorf("closing waited %v for an idle connection", took)
	}
	again, err := net.ListenPacket("udp", addr)
	if err != nil {
		t.Fatalf("the port is still taken after Close: %v", err)
	}
	again.Close()
}

// brokenConn fails every time it is read.
type brokenConn struct {
	net.PacketConn
	asked int
	until time.Time
}

func (c *brokenConn) ReadFrom([]byte) (int, net.Addr, error) {
	c.asked++
	if time.Now().After(c.until) {
		return 0, nil, net.ErrClosed
	}
	return 0, nil, errors.New("network is down")
}

func TestAnErrorThatStaysDoesNotKeepAProcessorBusy(t *testing.T) {
	r := New(Config{})
	c := &brokenConn{until: time.Now().Add(200 * time.Millisecond)}
	r.wg.Add(1)
	r.serveUDP(c)
	if c.asked > 200 {
		t.Errorf("read %d times in 200 ms", c.asked)
	}
}

// The compiled matcher must decide exactly like core.Evaluate. Uses the real export when
// it is there.
func TestMatcherAgreesWithEvaluate(t *testing.T) {
	p := policyFor(
		list("a", []string{"youtube.com", "*.se", "*"}, []string{"music.youtube.com", "se", "a.b.se"}),
		list("b", []string{"b.se", "google.com"}, []string{"accounts.google.com", "*.com"}),
	)
	if data, err := os.ReadFile(filepath.Join("..", "..", "Block Lists - common.ctbbl")); err == nil {
		if real, _, err := core.ImportColdTurkey(data); err == nil {
			p = core.EnsureDNSList(real)
			p.Normalize()
		}
	}
	hosts := map[string]bool{"": true, "se": true, "com": true, "example.org": true, "a.b.c.d.e.f": true}
	for _, l := range p.Lists {
		for _, r := range append(append([]string{}, l.Blocks...), l.Exceptions...) {
			base := core.BaseOf(r)
			hosts[base] = true
			hosts["x."+base] = true
			hosts["deep.x."+base] = true
			if i := strings.IndexByte(base, '.'); i > 0 {
				hosts[base[i+1:]] = true
			}
		}
	}
	// Every minute where some list switches, the minute before it, and a few others.
	minutes := map[int]bool{0: true, 1439: true, 2*1440 + 14*60: true, 4*1440 + 23*60: true}
	for _, l := range p.Lists {
		for _, r := range core.WeekIntervals(l.Schedule) {
			for _, m := range []int{r[0], r[0] - 1, r[1], r[1] - 1} {
				minutes[(m+core.WeekMinutes)%core.WeekMinutes] = true
			}
		}
	}
	checked, mismatches := 0, 0
	for minute := range minutes {
		m := Compile(p, minute, nil)
		for h := range hosts {
			want := core.Evaluate(h, p, minute).Blocked()
			if got := m.Blocked(h); got != want {
				mismatches++
				if mismatches < 10 {
					t.Errorf("minute %d, %q: matcher %v, Evaluate %v", minute, h, got, want)
				}
			}
			checked++
		}
	}
	t.Logf("%d decisions compared over %d hosts, %d mismatches", checked, len(hosts), mismatches)
}

func BenchmarkBlockedQuery(b *testing.B) {
	data, err := os.ReadFile(filepath.Join("..", "..", "Block Lists - common.ctbbl"))
	if err != nil {
		b.Skip("no export")
	}
	p, _, _ := core.ImportColdTurkey(data)
	r := New(Config{})
	r.SetPolicy(p)
	query := BuildQuery(1, "www.some.deep.name.youtube.com", typeA)
	r.Answer(query, false)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r.Answer(query, false)
	}
}
