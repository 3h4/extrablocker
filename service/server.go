package service

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"extrablocker/core"
	"extrablocker/version"
)

// Enforcer makes a policy take effect on this computer.
type Enforcer interface {
	Start(p core.Policy)
	Apply(p core.Policy) error
	Tick(p core.Policy)
	CloseApps(p core.Policy)
	Status() Status
	Stop()
}

// Updater replaces Extra Blocker with the latest version (package update).
type Updater interface {
	Start()
	Status() UpdateStatus
}

type Server struct {
	Paths    Paths
	Enforcer Enforcer
	Trusted  func(string) bool // who may have written the unlock file
	Updater  Updater           // nil in dev mode, which has nothing installed
	mu       sync.Mutex
	policy   core.Policy
}

func NewServer(p Paths, e Enforcer) *Server {
	s := &Server{Paths: p, Enforcer: e, Trusted: Trusted}
	s.policy = s.loadStored()
	return s
}

func (s *Server) loadStored() core.Policy {
	data, err := os.ReadFile(s.Paths.Policy)
	if err != nil {
		return core.Policy{Version: 1, Lists: []core.List{}}
	}
	var p core.Policy
	if err := json.Unmarshal(data, &p); err != nil {
		log.Printf("stored policy is unreadable (%v); serving an empty policy until it is fixed", err)
		return core.Policy{Version: 1, Lists: []core.List{}}
	}
	p.Normalize()
	return p
}

func (s *Server) Handle(req Request) Response {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch req.Op {
	case "policy":
		p := s.policy
		return Response{OK: true, Policy: &p}
	case "status":
		st := s.Enforcer.Status()
		r := Response{OK: true, Status: &st}
		s.addUnlock(&r)
		return r
	case "unlockStatus":
		r := Response{OK: true}
		s.addUnlock(&r)
		return r
	case "lock":
		// Locking only makes things stricter, so anyone may do it.
		if err := ClearUnlock(s.Paths); err != nil {
			return Response{Error: err.Error()}
		}
		return Response{OK: true}
	case "update", "updateStatus":
		if s.Updater == nil {
			return Response{Error: "nothing is installed to update"}
		}
		// Any user may ask: what is installed, and from where, is not theirs to choose.
		if req.Op == "update" {
			s.Updater.Start()
		}
		st := s.Updater.Status()
		return Response{OK: true, Update: &st, Version: version.Version}
	case "apply":
		if req.Policy == nil {
			return Response{Error: "apply needs a policy"}
		}
		return s.apply(*req.Policy)
	}
	return Response{Error: "unknown request " + req.Op}
}

func (s *Server) addUnlock(r *Response) {
	if until, ok := ReadUnlock(s.Paths, s.Trusted); ok {
		r.Unlocked = true
		if !until.IsZero() {
			r.UnlockedUntil = &until
		}
	}
}

func (s *Server) apply(next core.Policy) Response {
	next.Normalize()
	if problems := core.Validate(next); len(problems) > 0 {
		return Response{Error: problems[0]}
	}
	total := 0
	for _, l := range next.Lists {
		total += len(l.Blocks) + len(l.Exceptions)
	}
	if len(next.Lists) > 200 || total > 50000 {
		return Response{Error: "the policy is too big"}
	}
	reasons := core.ReasonsRequiringUnlock(s.policy, next)
	if len(reasons) > 0 {
		if _, ok := ReadUnlock(s.Paths, s.Trusted); !ok {
			log.Printf("refused a change that needs the padlock: %s", strings.Join(reasons, "; "))
			return Response{Error: "locked", Reasons: reasons}
		}
	}
	old, _ := os.ReadFile(s.Paths.Policy)
	data, _ := json.MarshalIndent(next, "", "  ")
	if err := writeFile(s.Paths.Policy, data); err != nil {
		return Response{Error: "could not save the policy: " + err.Error()}
	}
	if err := s.Enforcer.Apply(next); err != nil {
		if old != nil {
			_ = writeFile(s.Paths.Policy, old)
		} else {
			_ = os.Remove(s.Paths.Policy)
		}
		log.Printf("enforcing failed, kept the previous policy: %v", err)
		return Response{Error: "Extra Blocker could not apply the change. Nothing was changed."}
	}
	s.policy = next
	if len(reasons) > 0 {
		log.Printf("applied while unlocked: %s", strings.Join(reasons, "; "))
	} else {
		log.Printf("applied a stricter change")
	}
	p := next
	return Response{OK: true, Policy: &p}
}

// writeFile replaces a file with data, all of it or nothing. It is on the disk before the
// old one goes, so that a power cut cannot leave an empty policy.
func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.tmp-%d", path, os.Getpid())
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Serve answers one JSON line per connection until the listener closes.
func (s *Server) Serve(ln net.Listener) error {
	for {
		conn, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			continue
		}
		go s.serveConn(conn)
	}
}

// maxRequest is far more than any policy needs. Every local user may connect, so
// nobody can make the service hold more than this.
const maxRequest = 8 << 20

func (s *Server) serveConn(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(240 * time.Second))
	line, err := bufio.NewReader(io.LimitReader(conn, maxRequest+1)).ReadBytes('\n')
	var resp Response
	var req Request
	switch {
	case err != nil && len(line) == 0:
		return
	case len(line) > maxRequest:
		resp = Response{Error: "request too large"}
	case json.Unmarshal(line, &req) != nil:
		resp = Response{Error: "malformed request"}
	default:
		resp = s.Handle(req)
	}
	data, _ := json.Marshal(resp)
	_, _ = conn.Write(append(data, '\n'))
}

// Listen opens the socket. Every local user may connect; the protocol decides.
func Listen(path string) (net.Listener, error) {
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := openSocket(path); err != nil {
		log.Printf("could not open the socket to every user: %v", err)
	}
	return ln, nil
}

// Policy is the policy in force.
func (s *Server) Policy() core.Policy {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.policy.Clone()
}

// Start starts the enforcer with the stored policy.
func (s *Server) Start() { s.Enforcer.Start(s.Policy()) }

// Tick runs once a minute: schedules switch, new network services appear.
func (s *Server) Tick() { s.Enforcer.Tick(s.Policy()) }

// AppInterval is how often the running apps are looked at while a list with apps is
// active. It is the longest a blocked app can stay open after it is started, when Santa
// does not stop it from starting.
const AppInterval = 15 * time.Second

// CloseApps runs every AppInterval: it closes the running apps of the active lists.
func (s *Server) CloseApps() { s.Enforcer.CloseApps(s.Policy()) }

// Stop stops the enforcer, which gives the system its DNS back.
func (s *Server) Stop() { s.Enforcer.Stop() }
