package sysdns

// Linux: instead of editing systemd-resolved, NetworkManager or resolv.conf (each
// distribution differs, and each can rewrite the others), every DNS packet a process
// other than root sends is redirected to the local resolver with nftables. That covers
// systemd-resolved's own upstream queries too. The resolver runs as root, so its
// queries go out untouched.
//
// Nothing is edited, so there is nothing to save: undoing is deleting the tables. The
// tables do not survive a restart. The service adds them again once its resolver has
// answered the health query.

import (
	"bufio"
	"os"
	"strings"
	"sync"
	"time"
)

const linuxTable = "extrablocker_dns"

type Linux struct {
	Run Runner

	mu    sync.Mutex
	local []string // where Point was last asked to point, for Pointing
}

func nft(args string) []string { return strings.Fields(args) }

// familyOf is the kind of nftables table that redirects to a server.
func familyOf(server string) string {
	if strings.Contains(server, ":") {
		return "ip6"
	}
	return "ip"
}

// Commands returns the nft commands Point runs, for review and tests.
func (l *Linux) Commands(local []string) [][]string {
	var cmds [][]string
	for _, server := range local {
		family, loop, to := familyOf(server), "ip daddr 127.0.0.0/8", server+":53"
		if family == "ip6" {
			loop, to = "ip6 daddr ::1", "["+server+"]:53"
		}
		cmds = append(cmds,
			nft("add table "+family+" "+linuxTable),
			append(nft("add chain "+family+" "+linuxTable+" output"), "{ type nat hook output priority -100 ; policy accept ; }"),
			nft("flush chain "+family+" "+linuxTable+" output"),
			nft("add rule "+family+" "+linuxTable+" output meta skuid 0 return"),
			nft("add rule "+family+" "+linuxTable+" output "+loop+" return"),
			nft("add rule "+family+" "+linuxTable+" output udp dport 53 dnat to "+to),
			nft("add rule "+family+" "+linuxTable+" output tcp dport 53 dnat to "+to),
		)
	}
	return cmds
}

// missing is the servers whose table is not there.
func (l *Linux) missing(local []string) []string {
	var out []string
	for _, server := range local {
		if _, err := l.Run.Run(5*time.Second, "nft", "list", "table", familyOf(server), linuxTable); err != nil {
			out = append(out, server)
		}
	}
	return out
}

// Point adds the tables that are missing. If one cannot be added, none of those are left,
// and one that was there stays.
func (l *Linux) Point(local []string) (int, error) {
	l.mu.Lock()
	l.local = local
	l.mu.Unlock()
	missing := l.missing(local)
	if len(missing) == 0 {
		return 0, nil
	}
	for _, c := range l.Commands(missing) {
		if _, err := l.Run.Run(10*time.Second, "nft", c...); err != nil {
			l.deleteTables(missing)
			return 0, err
		}
	}
	return 1, nil
}

func (l *Linux) deleteTables(local []string) int {
	n := 0
	for _, server := range local {
		if _, err := l.Run.Run(10*time.Second, "nft", "delete", "table", familyOf(server), linuxTable); err == nil {
			n++
		}
	}
	return n
}

func (l *Linux) Restore(bool) (Report, error) {
	if l.deleteTables([]string{"127.0.0.1", "::1"}) > 0 {
		return Report{Restored: 1}, nil
	}
	return Report{}, nil
}

// Pointing is 1 of 1 when every table that Point adds is there. Without IPv6 that is one.
func (l *Linux) Pointing() (int, int, error) {
	l.mu.Lock()
	local := l.local
	l.mu.Unlock()
	if len(local) == 0 {
		local = []string{"127.0.0.1"} // a program that has not pointed anything asks
	}
	if len(l.missing(local)) > 0 {
		return 0, 1, nil
	}
	return 1, 1, nil
}

// NetworkDNS is the servers systemd-resolved uses upstream, or resolv.conf's.
func (l *Linux) NetworkDNS() []string {
	for _, path := range []string{"/run/systemd/resolve/resolv.conf", "/etc/resolv.conf"} {
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		var raw []string
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			fields := strings.Fields(sc.Text())
			if len(fields) >= 2 && fields[0] == "nameserver" {
				raw = append(raw, fields[1])
			}
		}
		f.Close()
		if s := cleanServers(raw); len(s) > 0 {
			return s
		}
	}
	return nil
}

// FlushCaches empties the cache of systemd-resolved, if it runs. Otherwise there is none,
// and resolvectl can wait for it until the time is up. So would the service, at every
// change and whenever it stops or starts.
func (l *Linux) FlushCaches() {
	if _, err := l.Run.Run(5*time.Second, "systemctl", "is-active", "--quiet", "systemd-resolved"); err == nil {
		_, _ = l.Run.Run(5*time.Second, "resolvectl", "flush-caches")
	}
}
