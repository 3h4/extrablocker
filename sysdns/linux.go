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
//
// Not yet tried on a real Linux machine.

import (
	"bufio"
	"os"
	"strings"
	"time"
)

const linuxTable = "extrablocker_dns"

type Linux struct {
	Run Runner
}

func nft(args string) []string { return strings.Fields(args) }

// Commands returns the nft commands Point runs, for review and tests.
func (l *Linux) Commands(local []string) [][]string {
	var cmds [][]string
	for _, server := range local {
		family, loop, to := "ip", "ip daddr 127.0.0.0/8", server+":53"
		if strings.Contains(server, ":") {
			family, loop, to = "ip6", "ip6 daddr ::1", "["+server+"]:53"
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

func (l *Linux) Point(local []string) (int, error) {
	n, total, _ := l.Pointing()
	if n == total && total > 0 {
		return 0, nil
	}
	for _, c := range l.Commands(local) {
		if _, err := l.Run.Run(10*time.Second, "nft", c...); err != nil {
			l.deleteTables()
			return 0, err
		}
	}
	return 1, nil
}

func (l *Linux) deleteTables() int {
	n := 0
	for _, family := range []string{"ip", "ip6"} {
		if _, err := l.Run.Run(10*time.Second, "nft", "delete", "table", family, linuxTable); err == nil {
			n++
		}
	}
	return n
}

func (l *Linux) Restore(bool) (Report, error) {
	if l.deleteTables() > 0 {
		return Report{Restored: 1}, nil
	}
	return Report{}, nil
}

func (l *Linux) Pointing() (int, int, error) {
	if _, err := l.Run.Run(5*time.Second, "nft", "list", "table", "ip", linuxTable); err == nil {
		return 1, 1, nil
	}
	return 0, 1, nil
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

func (l *Linux) FlushCaches() {
	_, _ = l.Run.Run(5*time.Second, "resolvectl", "flush-caches")
}
