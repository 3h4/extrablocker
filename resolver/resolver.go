// Package resolver is ExtraBlocker's own DNS resolver, so no dnsmasq is needed and the
// same program blocks on macOS, Linux and Windows.
//
// It listens on the loopback address only. A name an active list blocks gets "no such
// name" (NXDOMAIN, never cached), everything else is relayed unchanged to the upstream
// resolvers. The health name answers 127.0.0.1, plain one-label names and reverse
// lookups of private addresses are not sent out, and a few internal zones go to the
// network's own DNS (the DHCP servers) when the policy does not block them.
//
// Only the standard library is used.
package resolver

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"extrablocker/core"
)

// HealthName is answered with 127.0.0.1 by the resolver itself, so that a check tells it
// from any other DNS server.
const HealthName = "extrablocker-health.invalid"

type Config struct {
	// Listen addresses. The first must work, the rest are tried (::1 may not exist).
	Listen []string `json:"listen"`
	// Upstreams are tried in order, the next one starting if the first is slow.
	Upstreams []string `json:"upstreams"`
	// NetworkZones go to the network's own DNS servers, if the policy allows them:
	// printers and other names that only the local network knows. None are built in.
	// config.json names them for one computer.
	NetworkZones []string `json:"networkZones"`
}

func DefaultConfig() Config {
	return Config{
		Listen:       []string{"127.0.0.1:53", "[::1]:53"},
		Upstreams:    []string{"1.1.1.1", "1.0.0.1", "2606:4700:4700::1111", "2606:4700:4700::1001"},
		NetworkZones: []string{},
	}
}

// Timing. An upstream that has not answered within stagger gets company from the
// next one. A query gives up after deadline and answers SERVFAIL.
var (
	stagger  = 400 * time.Millisecond
	attempt  = 2500 * time.Millisecond
	deadline = 4 * time.Second
)

type Stats struct {
	Queries     uint64    `json:"queries"`
	Blocked     uint64    `json:"blocked"`
	Forwarded   uint64    `json:"forwarded"`
	Failed      uint64    `json:"failed"`
	LastFailure string    `json:"lastFailure,omitempty"`
	FailureAt   time.Time `json:"failureAt,omitzero"`
	Since       time.Time `json:"since"`
}

type compiled struct {
	m      *Matcher
	minute int
	gen    uint64
}

type Resolver struct {
	cfg       Config
	upstreams []string
	Now       func() time.Time

	mu      sync.Mutex
	policy  core.Policy
	netDNS  atomic.Pointer[[]string]
	gen     atomic.Uint64
	current atomic.Pointer[compiled]

	queries, blocked, forwarded, failed atomic.Uint64
	failure                             atomic.Pointer[failureNote]
	since                               time.Time

	// fallback is the upstreams followed by the network's own DNS: when the public
	// resolvers cannot be reached (a network that only allows its own DNS, a hotel
	// portal), names still resolve. Blocking is decided before forwarding, so this
	// never opens anything the policy blocks.
	fallback atomic.Pointer[[]string]

	pcs    []net.PacketConn
	lns    []net.Listener
	bound  []string
	udpSem chan struct{}
	tcpSem chan struct{}
	wg     sync.WaitGroup
	open   context.Context // done when the resolver is closed
	end    context.CancelFunc
}

type failureNote struct {
	text string
	at   time.Time
}

func New(cfg Config) *Resolver {
	r := &Resolver{cfg: cfg, Now: time.Now, since: time.Now(),
		udpSem: make(chan struct{}, 512), tcpSem: make(chan struct{}, 64)}
	for _, u := range cfg.Upstreams {
		r.upstreams = append(r.upstreams, hostPort(u))
	}
	r.open, r.end = context.WithCancel(context.Background())
	empty := []string{}
	r.netDNS.Store(&empty)
	ups := append([]string{}, r.upstreams...)
	r.fallback.Store(&ups)
	return r
}

func hostPort(s string) string {
	s = strings.TrimSpace(s)
	if ip := net.ParseIP(strings.Trim(s, "[]")); ip != nil {
		return net.JoinHostPort(ip.String(), "53")
	}
	return s
}

// SetPolicy replaces the policy. It takes effect for the next query.
func (r *Resolver) SetPolicy(p core.Policy) {
	r.mu.Lock()
	r.policy = p.Clone()
	r.gen.Add(1)
	r.mu.Unlock()
}

// SetNetworkDNS sets the network's own DNS servers (from DHCP) for the internal zones.
func (r *Resolver) SetNetworkDNS(servers []string) {
	out := []string{}
	for _, s := range servers {
		out = append(out, hostPort(s))
	}
	r.netDNS.Store(&out)
	all := append([]string{}, r.upstreams...)
	for _, s := range out {
		if !slices.Contains(all, s) {
			all = append(all, s)
		}
	}
	r.fallback.Store(&all)
	r.gen.Add(1)
}

func (r *Resolver) NetworkDNS() []string { return append([]string{}, *r.netDNS.Load()...) }

// Matcher is the policy compiled for the current minute. Compiled at most once a minute.
func (r *Resolver) Matcher() *Matcher {
	minute := core.MinuteOfWeek(r.Now())
	if c := r.current.Load(); c != nil && c.minute == minute && c.gen == r.gen.Load() {
		return c.m
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	gen := r.gen.Load()
	if c := r.current.Load(); c != nil && c.minute == minute && c.gen == gen {
		return c.m
	}
	m := Compile(core.WithoutPaused(r.policy, r.Now()), minute, r.cfg.NetworkZones)
	r.current.Store(&compiled{m: m, minute: minute, gen: gen})
	return m
}

func (r *Resolver) Stats() Stats {
	s := Stats{Queries: r.queries.Load(), Blocked: r.blocked.Load(), Forwarded: r.forwarded.Load(),
		Failed: r.failed.Load(), Since: r.since}
	if f := r.failure.Load(); f != nil {
		s.LastFailure, s.FailureAt = f.text, f.at
	}
	return s
}

// Answer decides one query and returns the reply, or nil to stay silent.
func (r *Resolver) Answer(query []byte, tcp bool) []byte {
	if len(query) < headerLen || isResponse(query) {
		return nil
	}
	r.queries.Add(1)
	if opcode(query) != 0 {
		return HeaderOnlyReply(query, rcodeNotImp)
	}
	q, err := ParseQuestion(query)
	if err != nil {
		return HeaderOnlyReply(query, rcodeFormErr)
	}
	if q.Name == HealthName {
		if q.Type == typeA {
			return Reply(query, q, rcodeNoError, []byte{127, 0, 0, 1})
		}
		return Reply(query, q, rcodeNoError, nil)
	}
	m := r.Matcher()
	if m.Blocked(q.Name) {
		r.blocked.Add(1)
		return Reply(query, q, rcodeNXDomain, nil)
	}
	// Like dnsmasq's domain-needed and bogus-priv: these names mean nothing outside
	// this network, so they are not sent to the public resolver.
	if (q.Type == typeA || q.Type == typeAAAA) && q.Name != "" && !strings.Contains(q.Name, ".") {
		return Reply(query, q, rcodeNXDomain, nil)
	}
	if isPrivateReverse(q.Name) {
		return Reply(query, q, rcodeNXDomain, nil)
	}
	servers := *r.fallback.Load()
	if _, ok := m.Zone(q.Name); ok {
		if local := *r.netDNS.Load(); len(local) > 0 {
			servers = local
		}
	}
	resp, err := forward(query, q, servers, tcp)
	if err != nil {
		r.failed.Add(1)
		r.failure.Store(&failureNote{text: err.Error(), at: time.Now()})
		return Reply(query, q, rcodeServFail, nil)
	}
	r.forwarded.Add(1)
	return resp
}

type result struct {
	resp []byte
	err  error
}

// forward asks the servers in order, starting the next one when the previous is slow
// or fails, and returns the first proper reply.
func forward(query []byte, q Question, servers []string, tcp bool) ([]byte, error) {
	if len(servers) == 0 {
		return nil, errors.New("no upstream servers")
	}
	end := time.Now().Add(deadline)
	results := make(chan result, len(servers))
	started, pending := 0, 0
	launch := func() {
		s := servers[started]
		started++
		pending++
		go func() {
			resp, err := exchange(s, query, q, tcp, end)
			if err != nil {
				err = fmt.Errorf("%s: %w", s, err)
			}
			results <- result{resp, err}
		}()
	}
	launch()
	next := time.NewTimer(stagger)
	defer next.Stop()
	giveUp := time.NewTimer(time.Until(end))
	defer giveUp.Stop()
	var lastErr error
	for {
		select {
		case <-next.C:
			if started < len(servers) {
				launch()
				next.Reset(stagger)
			}
		case res := <-results:
			pending--
			if res.err == nil {
				return res.resp, nil
			}
			lastErr = res.err
			if started < len(servers) {
				launch()
				next.Reset(stagger)
			} else if pending == 0 {
				return nil, lastErr
			}
		case <-giveUp.C:
			if lastErr == nil {
				lastErr = errors.New("no upstream server answered in time")
			}
			return nil, lastErr
		}
	}
}

// exchange sends query to one server and waits for the matching reply. A REFUSED reply
// counts as a failure, so the next server gets a chance.
func exchange(server string, query []byte, q Question, tcp bool, end time.Time) ([]byte, error) {
	network := "udp"
	if tcp {
		network = "tcp"
	}
	limit := time.Now().Add(attempt)
	if end.Before(limit) {
		limit = end
	}
	d := net.Dialer{Deadline: limit}
	c, err := d.Dial(network, server)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	_ = c.SetDeadline(limit)
	var resp []byte
	if tcp {
		msg := binary.BigEndian.AppendUint16(make([]byte, 0, len(query)+2), uint16(len(query)))
		if _, err := c.Write(append(msg, query...)); err != nil {
			return nil, err
		}
		var l [2]byte
		if _, err := io.ReadFull(c, l[:]); err != nil {
			return nil, err
		}
		resp = make([]byte, binary.BigEndian.Uint16(l[:]))
		if _, err := io.ReadFull(c, resp); err != nil {
			return nil, err
		}
		if !Matches(query, q, resp) {
			return nil, errors.New("the answer did not belong to the question")
		}
	} else {
		if _, err := c.Write(query); err != nil {
			return nil, err
		}
		buf := make([]byte, 65535)
		for {
			n, err := c.Read(buf)
			if err != nil {
				return nil, err
			}
			if Matches(query, q, buf[:n]) {
				resp = append([]byte(nil), buf[:n]...)
				break
			}
			// Something else (a late reply to an earlier query): keep waiting.
		}
	}
	if rcode(resp) == rcodeRefused {
		return nil, errors.New("refused to answer")
	}
	return resp, nil
}

// Start binds the listen addresses and serves in the background. The first address
// must bind. Others (such as ::1 on a machine without IPv6) are skipped with a note.
func (r *Resolver) Start() error {
	for i, addr := range r.cfg.Listen {
		pc, err := net.ListenPacket("udp", addr)
		if err == nil {
			// Port 0 (tests) picks a free port for UDP. TCP takes the same one.
			actual := pc.LocalAddr().String()
			var ln net.Listener
			ln, err = net.Listen("tcp", actual)
			if err != nil {
				pc.Close()
			} else {
				r.pcs = append(r.pcs, pc)
				r.lns = append(r.lns, ln)
				r.bound = append(r.bound, actual)
				r.wg.Add(2)
				go r.serveUDP(pc)
				go r.serveTCP(ln)
				continue
			}
		}
		if i == 0 {
			return fmt.Errorf("could not listen on %s: %w", addr, err)
		}
		log.Printf("resolver: skipping %s: %v", addr, err)
	}
	if len(r.bound) == 0 {
		return errors.New("no addresses to listen on")
	}
	return nil
}

// Bound is the listen addresses that work.
func (r *Resolver) Bound() []string { return append([]string{}, r.bound...) }

// Close stops serving and waits for running queries.
func (r *Resolver) Close() {
	r.end()
	for _, pc := range r.pcs {
		pc.Close()
	}
	for _, ln := range r.lns {
		ln.Close()
	}
	r.wg.Wait()
}

func (r *Resolver) serveUDP(pc net.PacketConn) {
	defer r.wg.Done()
	buf := make([]byte, 65535)
	for {
		n, addr, err := pc.ReadFrom(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		msg := append([]byte(nil), buf[:n]...)
		select {
		case r.udpSem <- struct{}{}:
		default:
			continue // overloaded: the client will ask again
		}
		r.wg.Add(1)
		go func() {
			defer func() { <-r.udpSem; r.wg.Done() }()
			if resp := r.Answer(msg, false); resp != nil {
				_, _ = pc.WriteTo(resp, addr)
			}
		}()
	}
}

func (r *Resolver) serveTCP(ln net.Listener) {
	defer r.wg.Done()
	for {
		c, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(10 * time.Millisecond)
			continue
		}
		select {
		case r.tcpSem <- struct{}{}:
		default:
			c.Close()
			continue
		}
		r.wg.Add(1)
		go func() {
			defer func() { <-r.tcpSem; r.wg.Done() }()
			r.handleTCP(c)
		}()
	}
}

func (r *Resolver) handleTCP(c net.Conn) {
	defer c.Close()
	// A client that keeps its connection open must not hold up Close.
	defer context.AfterFunc(r.open, func() { c.Close() })()
	for {
		_ = c.SetDeadline(time.Now().Add(10 * time.Second))
		var l [2]byte
		if _, err := io.ReadFull(c, l[:]); err != nil {
			return
		}
		msg := make([]byte, binary.BigEndian.Uint16(l[:]))
		if _, err := io.ReadFull(c, msg); err != nil {
			return
		}
		resp := r.Answer(msg, true)
		if resp == nil {
			return
		}
		out := binary.BigEndian.AppendUint16(make([]byte, 0, len(resp)+2), uint16(len(resp)))
		if _, err := c.Write(append(out, resp...)); err != nil {
			return
		}
	}
}

// Health asks the resolver at addr for the health name over UDP, the way the system
// would. ExtraBlocker never points the system at a resolver that has not passed this.
func Health(addr string, timeout time.Duration) error {
	c, err := net.DialTimeout("udp", addr, timeout)
	if err != nil {
		return err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(timeout))
	var b [2]byte
	_, _ = rand.Read(b[:])
	query := BuildQuery(binary.BigEndian.Uint16(b[:]), HealthName, typeA)
	if _, err := c.Write(query); err != nil {
		return err
	}
	buf := make([]byte, 1500)
	n, err := c.Read(buf)
	if err != nil {
		return err
	}
	q, _ := ParseQuestion(query)
	if !Matches(query, q, buf[:n]) {
		return errors.New("wrong answer to the health query")
	}
	if a, ok := FirstA(buf[:n]); !ok || !net.IP(a).Equal(net.IPv4(127, 0, 0, 1)) {
		return errors.New("the health query did not give 127.0.0.1")
	}
	return nil
}

// LocalServers is the addresses of the bound listeners, for pointing the system at
// them. Only port 53 can be set as a system DNS server.
func LocalServers(bound []string) []string {
	var out []string
	for _, b := range bound {
		host, port, err := net.SplitHostPort(b)
		if err == nil && port == "53" {
			out = append(out, host)
		}
	}
	return out
}
