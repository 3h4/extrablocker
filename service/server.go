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
	"strings"
	"sync"
	"time"

	"extrablocker/core"
	"extrablocker/files"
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
	// unreadable says why the stored policy could not be read, until the next one is saved.
	unreadable string
}

func NewServer(p Paths, e Enforcer) *Server {
	s := &Server{Paths: p, Enforcer: e, Trusted: Trusted}
	s.policy = s.loadStored()
	return s
}

// loadStored reads the stored policy. One that is damaged or gone must not open
// everything, so then the copy is used. Without either it is a new installation.
func (s *Server) loadStored() core.Policy {
	p, err := readPolicy(s.Paths.Policy)
	if err == nil {
		s.copyPolicy(p)
		return p
	}
	p, copyErr := readPolicy(s.Paths.PolicyCopy)
	switch {
	case copyErr == nil:
		s.unreadable = "The stored lists cannot be read, so the copy of them is used until the next change: " + err.Error()
	case errors.Is(err, os.ErrNotExist) && errors.Is(copyErr, os.ErrNotExist):
		return p
	default:
		s.unreadable = "The stored lists cannot be read, so nothing is blocked: " + err.Error()
	}
	log.Print(s.unreadable)
	return p
}

// readPolicy reads a policy from a file. It is empty when it cannot.
func readPolicy(path string) (core.Policy, error) {
	empty := core.Policy{Version: 1, Lists: []core.List{}}
	data, err := os.ReadFile(path)
	if err != nil {
		return empty, err
	}
	var p core.Policy
	if err := json.Unmarshal(data, &p); err != nil {
		return empty, fmt.Errorf("%s: %w", path, err)
	}
	p.Normalize()
	return p, nil
}

func (s *Server) copyPolicy(p core.Policy) {
	data, _ := json.MarshalIndent(p, "", "  ")
	if err := files.Write(s.Paths.PolicyCopy, data, 0o644); err != nil {
		log.Printf("could not copy the lists: %v", err)
	}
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
		if s.unreadable != "" {
			st.Problems = append(st.Problems, s.unreadable)
			st.NothingBlocked = len(s.policy.Lists) == 0
		}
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
	if s.unreadable != "" && old != nil {
		_ = files.Write(s.Paths.Policy+".unreadable", old, 0o644) // for a person to look at
	}
	data, _ := json.MarshalIndent(next, "", "  ")
	if err := files.Write(s.Paths.Policy, data, 0o644); err != nil {
		return Response{Error: "could not save the policy: " + err.Error()}
	}
	if err := s.Enforcer.Apply(next); err != nil {
		if old != nil {
			_ = files.Write(s.Paths.Policy, old, 0o644)
		} else {
			_ = os.Remove(s.Paths.Policy)
		}
		log.Printf("enforcing failed, kept the previous policy: %v", err)
		return Response{Error: "Extra Blocker could not apply the change. Nothing was changed."}
	}
	s.policy, s.unreadable = next, ""
	s.copyPolicy(next)
	if len(reasons) > 0 {
		log.Printf("applied while unlocked: %s", strings.Join(reasons, "; "))
	} else {
		log.Printf("applied a stricter change")
	}
	p := next
	return Response{OK: true, Policy: &p}
}

// Serve answers one JSON line per connection until the listener closes.
func (s *Server) Serve(ln net.Listener) error {
	for {
		conn, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			time.Sleep(10 * time.Millisecond) // one that stays must not keep a processor busy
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
