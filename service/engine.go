package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"extrablocker/apps"
	"extrablocker/core"
	"extrablocker/protect"
	"extrablocker/resolver"
	"extrablocker/sysdns"
)

// Config is config.json in the service folder.
type Config struct {
	Resolver resolver.Config `json:"resolver"`
}

func DefaultConfig() Config { return Config{Resolver: resolver.DefaultConfig()} }

// LoadConfig reads config.json. A missing file gives the defaults, a broken one an
// error (the service must not guess how it was meant to run).
func LoadConfig(path string) (Config, error) {
	c := DefaultConfig()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	d := resolver.DefaultConfig()
	if len(c.Resolver.Listen) == 0 {
		c.Resolver.Listen = d.Listen
	}
	if len(c.Resolver.Upstreams) == 0 {
		c.Resolver.Upstreams = d.Upstreams
	}
	if c.Resolver.NetworkZones == nil {
		c.Resolver.NetworkZones = d.NetworkZones
	}
	return c, nil
}

// Engine runs the resolver and points the system's DNS at it.
//
// The order matters: the resolver must answer its health query before the system is
// pointed at it, and the original settings are saved first (sysdns).
// When the service stops it gives the system its DNS back.
type Engine struct {
	Resolver *resolver.Resolver
	DNS      sysdns.Switcher
	// Manage is false in dev mode: the resolver runs, the system is left alone.
	Manage bool
	// Apps closes the running apps of the active lists (macOS).
	Apps *apps.Closer
	// Santa stops them from starting, when Santa is installed (macOS).
	Santa *Santa
	// Local picks the addresses to point the system at. Tests replace it, since only
	// port 53 counts for real.
	Local func(bound []string) []string

	lastActive string // of Start and Tick, which run one at a time

	mu        sync.Mutex
	started   bool
	stopped   bool // the DNS is given back, nothing points here again
	startErr  string
	healthErr string
	pointErr  string
}

func newEngine(c resolver.Config, sw sysdns.Switcher, manage bool) *Engine {
	return &Engine{Resolver: resolver.New(c), DNS: sw, Manage: manage}
}

// Start serves the policy. If the resolver cannot listen (port 53 taken, for example
// by dnsmasq), the service keeps running so the app can show why, and Tick tries again
// every minute. Nothing is pointed anywhere until then. After a power cut the system still
// points here from before, and gets its DNS back.
func (e *Engine) Start(p core.Policy) {
	e.Resolver.SetPolicy(p)
	e.Resolver.SetNetworkDNS(e.DNS.NetworkDNS())
	e.lastActive = e.active()
	e.tryStart()
	if !e.reconcile() && e.Manage && e.giveBack("since the resolver does not answer") {
		e.DNS.FlushCaches()
	}
}

// active is the lists that block now.
func (e *Engine) active() string { return strings.Join(e.Resolver.Matcher().Active, ",") }

// giveBack gives the system its DNS back and says whether anything pointed here.
func (e *Engine) giveBack(why string) bool {
	r, err := e.DNS.Restore(false)
	if err != nil {
		log.Printf("restoring DNS %s: %v (run: sudo extrablocker stop)", why, err)
	} else if r.Restored > 0 || len(r.Skipped) > 0 {
		log.Printf("restored DNS %s: %s", why, strings.TrimSpace(r.Text()))
	}
	return r.Restored > 0
}

func (e *Engine) tryStart() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.started || e.stopped {
		return
	}
	if err := e.Resolver.Start(); err != nil {
		if e.startErr != err.Error() {
			log.Printf("resolver: %v", err)
		}
		e.startErr = err.Error()
		return
	}
	e.started, e.startErr = true, ""
	log.Printf("resolver: listening on %s", strings.Join(e.Resolver.Bound(), ", "))
}

// reconcile points new network services at the resolver, if it answers where the system
// would ask. It says whether it does.
func (e *Engine) reconcile() bool {
	e.mu.Lock()
	started := e.started
	e.mu.Unlock()
	if !started {
		return false
	}
	bound := e.Resolver.Bound()
	err := resolver.Health(bound[0], 2*time.Second)
	e.mu.Lock()
	defer e.mu.Unlock()
	if err != nil {
		if e.healthErr == "" {
			log.Printf("resolver: no answer to the health query, the system is not pointed at it: %v", err)
		}
		e.healthErr = err.Error()
		return false
	}
	e.healthErr = ""
	if e.stopped || !e.Manage {
		return true
	}
	pick := e.Local
	if pick == nil {
		pick = resolver.LocalServers
	}
	local := pick(bound)
	if len(local) == 0 {
		e.pointErr = "the resolver does not listen on port 53, so the system cannot be pointed at it"
		return false
	}
	changed, err := e.DNS.Point(local)
	pointErr := ""
	if err != nil {
		pointErr = err.Error()
		if e.pointErr != pointErr {
			log.Printf("pointing the system's DNS failed: %v", err)
		}
	}
	e.pointErr = pointErr
	if changed > 0 {
		log.Printf("pointed %d network service(s) at Extra Blocker", changed)
		e.DNS.FlushCaches()
	}
	return true
}

// Apply makes a new policy take effect at once: the resolver uses it for the next
// query, and the system's DNS cache is emptied so no old answer outlives it.
func (e *Engine) Apply(p core.Policy) error {
	e.Resolver.SetPolicy(p)
	e.DNS.FlushCaches()
	e.Santa.Follow(p)
	return nil
}

// Tick runs once a minute.
func (e *Engine) Tick(p core.Policy) {
	e.tryStart()
	e.Resolver.SetNetworkDNS(e.DNS.NetworkDNS())
	// A schedule switching on or off empties the cache, so it takes effect now.
	if active := e.active(); active != e.lastActive {
		e.lastActive = active
		e.DNS.FlushCaches()
	}
	e.reconcile()
}

// CloseApps closes the running apps of the active lists and logs what it closed.
func (e *Engine) CloseApps(p core.Policy) {
	e.Santa.Follow(p)
	if e.Apps == nil {
		return
	}
	rep := e.Apps.Tick(p, time.Now())
	for _, closed := range rep.Closed {
		log.Printf("closed %s", closed)
	}
	if len(rep.Warned) > 0 {
		log.Printf("warned about %s", strings.Join(rep.Warned, ", "))
	}
}

func (e *Engine) Status() Status {
	e.mu.Lock()
	started, startErr, pointErr, manage := e.started, e.startErr, e.pointErr, e.Manage
	e.mu.Unlock()
	st := e.Resolver.Stats()
	s := Status{Engine: "go", Stats: &st, SantaLeft: e.Santa.Left()}
	if !manage {
		s.Engine = "go-dev"
	} else {
		s.Firewall = protect.FirewallState()
	}
	if started {
		s.Listening = e.Resolver.Bound()
		if err := resolver.Health(s.Listening[0], time.Second); err == nil {
			s.ResolverAnswering = true
		} else {
			s.Problems = append(s.Problems, "The resolver does not answer the health query: "+err.Error())
		}
	} else if startErr != "" {
		s.Problems = append(s.Problems, "The resolver could not start: "+startErr)
	}
	if manage {
		if n, total, err := e.DNS.Pointing(); err != nil {
			s.Problems = append(s.Problems, err.Error())
		} else {
			s.ServicesLine = fmt.Sprintf("%d of %d", n, total)
		}
		if pointErr != "" {
			s.Problems = append(s.Problems, "The system's DNS does not point here: "+pointErr)
		}
	} else {
		s.ServicesLine = "trial mode, the system's DNS is not changed"
	}
	return s
}

// Stop gives the system its DNS back, then stops the resolver. The minute's tick may be
// running. What it is pointing here now is waited for, and it starts nothing new.
func (e *Engine) Stop() {
	e.mu.Lock()
	e.stopped = true
	e.mu.Unlock()
	if e.Manage {
		e.giveBack("on stop")
		e.DNS.FlushCaches()
	}
	e.Resolver.Close()
	e.Santa.Stop()
}

// NewEngine builds the engine for this system. Without manage it is dev mode: the
// resolver runs, and the system's DNS and the running apps are left alone.
func NewEngine(c Config, p Paths, goos string, manage bool) *Engine {
	sw := sysdns.Switcher(sysdns.None{})
	if manage {
		sw = sysdns.For(goos)
	}
	e := newEngine(c.Resolver, sw, manage)
	if goos == "darwin" && manage {
		e.Apps, e.Santa = apps.New(), NewSanta(p)
	}
	return e
}
