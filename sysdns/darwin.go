package sysdns

// macOS: networksetup per network service.

import (
	"errors"
	"net"
	"regexp"
	"strings"
	"time"
)

const (
	// Beside the service folder and not in it, so that uninstall --purge leaves the
	// record of a network service that could not get its DNS back.
	MacBackupPath     = "/Library/Application Support/ExtraBlocker/original-dns.json"
	MacUnrestoredPath = "/Library/Application Support/ExtraBlocker/unrestored-dns.json"
	networksetup      = "/usr/sbin/networksetup"
)

type Mac struct {
	Run        Runner
	Backup     string
	Unrestored string
}

func (m *Mac) Point(local []string) (int, error) {
	return pointServices(m, m.Backup, m.Unrestored, local)
}

func (m *Mac) Restore(reset bool) (Report, error) {
	return restoreServices(m, m.Backup, m.Unrestored, reset)
}

func (m *Mac) Pointing() (int, int, error) { return countPointing(m) }

func (m *Mac) services() ([]string, map[string]bool, error) {
	order, err := m.Run.Run(10*time.Second, networksetup, "-listnetworkserviceorder")
	if err != nil {
		return nil, nil, err
	}
	allOut, err := m.Run.Run(10*time.Second, networksetup, "-listallnetworkservices")
	if err != nil {
		return nil, nil, err
	}
	enabled, all := ParseAllNetworkServices(allOut)
	var active []string
	for _, s := range ParseNetworkServiceOrder(order) {
		if enabled[s] {
			active = append(active, s)
		}
	}
	return active, all, nil
}

func (m *Mac) get(service string) (Settings, error) {
	out, err := m.Run.Run(10*time.Second, networksetup, "-getdnsservers", service)
	if err != nil {
		return Settings{}, err
	}
	return ParseDNSSettings(out)
}

func (m *Mac) set(service string, s Settings) error {
	args := []string{"-setdnsservers", service}
	if s.Mode == "automatic" {
		args = append(args, "Empty")
	} else {
		if len(s.Servers) == 0 {
			return errors.New("the saved DNS settings for " + service + " are invalid")
		}
		args = append(args, s.Servers...)
	}
	_, err := m.Run.Run(20*time.Second, networksetup, args...)
	return err
}

// NetworkDNS reads the DHCP lease of the default interface, not the service's DNS
// setting, so it still knows the network's own servers while ExtraBlocker is pointed
// at. A VPN or a manually configured network gives nothing.
func (m *Mac) NetworkDNS() []string {
	route, err := m.Run.Run(3*time.Second, "/sbin/route", "-n", "get", "default")
	if err != nil {
		return nil
	}
	iface := ParseDefaultInterface(route)
	if iface == "" {
		return nil
	}
	packet, err := m.Run.Run(3*time.Second, "/usr/sbin/ipconfig", "getpacket", iface)
	if err != nil {
		return nil
	}
	return ParseDHCPServers(packet)
}

func (m *Mac) FlushCaches() {
	_, _ = m.Run.Run(10*time.Second, "/usr/bin/dscacheutil", "-flushcache")
	_, _ = m.Run.Run(10*time.Second, "/usr/bin/killall", "-HUP", "mDNSResponder")
}

var (
	reServiceLine  = regexp.MustCompile(`^\(\d+\)\s+(.+)$`)
	reHardwareLine = regexp.MustCompile(`^\(Hardware Port: .+, Device: ([^)]+)\)$`)
	reInterface    = regexp.MustCompile(`^\s*interface:\s*(\S+)\s*$`)
	rePlainName    = regexp.MustCompile(`^[A-Za-z0-9]+$`)
	reDHCPServers  = regexp.MustCompile(`^\s*domain_name_server\s*\([^)]*\):\s*\{(.*)\}\s*$`)
)

// ParseNetworkServiceOrder returns the services that have a real device, in order.
func ParseNetworkServiceOrder(output string) []string {
	var services []string
	pending := ""
	for _, raw := range strings.Split(output, "\n") {
		line := strings.TrimSpace(raw)
		if m := reServiceLine.FindStringSubmatch(line); m != nil {
			pending = strings.TrimSpace(m[1])
			continue
		}
		if m := reHardwareLine.FindStringSubmatch(line); pending != "" && m != nil {
			device := strings.TrimSpace(m[1])
			switch strings.ToLower(device) {
			case "", "none", "n/a", "null":
			default:
				services = append(services, pending)
			}
			pending = ""
		}
	}
	return services
}

// ParseAllNetworkServices returns the enabled services and all services.
func ParseAllNetworkServices(output string) (enabled, all map[string]bool) {
	enabled, all = map[string]bool{}, map[string]bool{}
	for _, raw := range strings.Split(output, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "An asterisk") {
			continue
		}
		disabled := strings.HasPrefix(line, "*")
		name := line
		if disabled {
			name = strings.TrimSpace(line[1:])
		}
		if name == "" {
			continue
		}
		all[name] = true
		if !disabled {
			enabled[name] = true
		}
	}
	return enabled, all
}

func ParseDNSSettings(output string) (Settings, error) {
	s := strings.TrimSpace(output)
	if s == "" || strings.Contains(s, "There aren't any DNS Servers set on") {
		return Settings{Mode: "automatic", Servers: []string{}}, nil
	}
	var servers []string
	for _, line := range strings.Split(s, "\n") {
		v := strings.TrimSpace(line)
		if v == "" {
			continue
		}
		if address, _, _ := strings.Cut(v, "%"); net.ParseIP(address) == nil { // fe80::1%en0 names its interface
			return Settings{}, errors.New("macOS reported an unexpected DNS server: " + v)
		}
		servers = append(servers, v)
	}
	return Settings{Mode: "manual", Servers: servers}, nil
}

func ParseDefaultInterface(output string) string {
	for _, line := range strings.Split(output, "\n") {
		if m := reInterface.FindStringSubmatch(line); m != nil && rePlainName.MatchString(m[1]) {
			return m[1]
		}
	}
	return ""
}

func ParseDHCPServers(output string) []string {
	for _, line := range strings.Split(output, "\n") {
		if m := reDHCPServers.FindStringSubmatch(line); m != nil {
			return cleanServers(strings.Split(m[1], ","))
		}
	}
	return nil
}
