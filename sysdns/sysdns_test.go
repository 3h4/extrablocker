package sysdns

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeMac plays networksetup: a few services, each with its DNS setting.
type fakeMac struct {
	order   []string // services with a device, in order
	all     []string // every service; "*" marks a disabled one
	dns     map[string][]string
	calls   []string
	failSet string

	record     string // where the settings are saved
	savedFirst bool   // they were, when the first change was made
}

func (f *fakeMac) Run(_ time.Duration, name string, args ...string) (string, error) {
	f.calls = append(f.calls, filepath.Base(name)+" "+strings.Join(args, " "))
	switch {
	case len(args) == 1 && args[0] == "-listnetworkserviceorder":
		var b strings.Builder
		b.WriteString("An asterisk (*) denotes that a network service is disabled.\n")
		for i, s := range f.order {
			b.WriteString("(" + string(rune('1'+i)) + ") " + s + "\n(Hardware Port: " + s + ", Device: en" + string(rune('0'+i)) + ")\n\n")
		}
		b.WriteString("(9) Bluetooth PAN\n(Hardware Port: Bluetooth PAN, Device: )\n")
		return b.String(), nil
	case len(args) == 1 && args[0] == "-listallnetworkservices":
		return "An asterisk (*) denotes that a network service is disabled.\n" + strings.Join(f.all, "\n") + "\n", nil
	case len(args) == 2 && args[0] == "-getdnsservers":
		servers := f.dns[args[1]]
		if len(servers) == 0 {
			return "There aren't any DNS Servers set on " + args[1] + ".\n", nil
		}
		return strings.Join(servers, "\n") + "\n", nil
	case len(args) >= 3 && args[0] == "-setdnsservers":
		if !slices.ContainsFunc(f.calls[:len(f.calls)-1], func(c string) bool { return strings.Contains(c, "-setdnsservers") }) {
			_, err := os.Stat(f.record)
			f.savedFirst = err == nil
		}
		if args[1] == f.failSet {
			return "", errors.New("networksetup failed")
		}
		if args[2] == "Empty" {
			f.dns[args[1]] = nil
		} else {
			f.dns[args[1]] = append([]string{}, args[2:]...)
		}
		return "", nil
	}
	return "", errors.New("unexpected command: " + name + " " + strings.Join(args, " "))
}

func newFake() *fakeMac {
	return &fakeMac{
		order: []string{"Wi-Fi", "USB LAN", "Thunderbolt Bridge"},
		all:   []string{"Wi-Fi", "USB LAN", "*Thunderbolt Bridge", "VPN"},
		dns:   map[string][]string{"USB LAN": {"9.9.9.9", "149.112.112.112"}, "VPN": {"10.2.0.1"}},
	}
}

func newMac(t *testing.T, f *fakeMac) *Mac {
	dir := t.TempDir()
	f.record = filepath.Join(dir, "original-dns.json")
	return &Mac{Run: f, Backup: f.record, Unrestored: filepath.Join(dir, "unrestored-dns.json")}
}

func TestPointSavesEverythingFirstThenRestores(t *testing.T) {
	f := newFake()
	m := newMac(t, f)
	changed, err := m.Point([]string{"127.0.0.1", "::1"})
	if err != nil || changed != 2 {
		t.Fatalf("Point: %d %v", changed, err)
	}
	if !reflect.DeepEqual(f.dns["Wi-Fi"], []string{"127.0.0.1", "::1"}) || !reflect.DeepEqual(f.dns["USB LAN"], []string{"127.0.0.1", "::1"}) {
		t.Fatalf("not pointed: %v", f.dns)
	}
	if f.dns["VPN"][0] != "10.2.0.1" {
		t.Error("a service without a device must be left alone")
	}
	if !f.savedFirst {
		t.Error("the record must be written before the first change")
	}
	b, exists, err := readBackup(m.Backup)
	if !exists || err != nil || len(b.Services) != 2 {
		t.Fatalf("backup: %v %v %+v", exists, err, b)
	}
	if b.Services["Wi-Fi"].Mode != "automatic" || b.Services["USB LAN"].Servers[1] != "149.112.112.112" {
		t.Errorf("backup content: %+v", b.Services)
	}
	if info, _ := os.Stat(m.Backup); info.Mode().Perm() != 0o600 {
		t.Errorf("backup mode %v", info.Mode().Perm())
	}
	if n, total, _ := m.Pointing(); n != 2 || total != 2 {
		t.Errorf("pointing %d of %d", n, total)
	}
	// Pointing again changes nothing.
	if changed, err := m.Point([]string{"127.0.0.1", "::1"}); err != nil || changed != 0 {
		t.Errorf("second Point: %d %v", changed, err)
	}
	r, err := m.Restore(false)
	if err != nil || r.Restored != 2 {
		t.Fatalf("Restore: %+v %v", r, err)
	}
	if len(f.dns["Wi-Fi"]) != 0 || f.dns["USB LAN"][0] != "9.9.9.9" {
		t.Errorf("not restored: %v", f.dns)
	}
	if _, err := os.Stat(m.Backup); !os.IsNotExist(err) {
		t.Error("the record must be removed after a full restore")
	}
}

func TestPointRefusesUnknownLocalSettings(t *testing.T) {
	f := newFake()
	f.dns["Wi-Fi"] = []string{"127.0.0.1"}
	m := newMac(t, f)
	if _, err := m.Point([]string{"127.0.0.1"}); err == nil {
		t.Fatal("a service already on local DNS without a record must be refused")
	}
	for _, c := range f.calls {
		if strings.Contains(c, "-setdnsservers") {
			t.Fatal("nothing may change after a refusal")
		}
	}
}

func TestRestoreKeepsMissingServicesAndRecovers(t *testing.T) {
	f := newFake()
	m := newMac(t, f)
	if _, err := m.Point([]string{"127.0.0.1"}); err != nil {
		t.Fatal(err)
	}
	// The USB adapter is unplugged before the restore.
	f.order = []string{"Wi-Fi"}
	f.all = []string{"Wi-Fi"}
	r, err := m.Restore(false)
	if err != nil || r.Restored != 1 || len(r.Skipped) != 1 || r.Skipped[0] != "USB LAN" {
		t.Fatalf("Restore: %+v %v", r, err)
	}
	kept, exists, _ := readBackup(m.Unrestored)
	if !exists || kept.Services["USB LAN"].Servers[0] != "9.9.9.9" {
		t.Errorf("the missing service's record must be kept: %+v", kept)
	}

	// Recovery with no record at all: whatever still points at 127.0.0.1 gets automatic DNS.
	f2 := newFake()
	f2.dns["Wi-Fi"] = []string{"127.0.0.1", "::1"}
	m2 := newMac(t, f2)
	r2, err := m2.Restore(true)
	if err != nil || len(r2.Reset) != 1 || len(f2.dns["Wi-Fi"]) != 0 {
		t.Fatalf("reset: %+v %v %v", r2, err, f2.dns)
	}
	// An unreadable record does not stop recovery, and is kept for a person.
	f3 := newFake()
	f3.dns["Wi-Fi"] = []string{"127.0.0.1"}
	m3 := newMac(t, f3)
	_ = os.WriteFile(m3.Backup, []byte("{broken"), 0o600)
	if _, err := m3.Restore(false); err == nil {
		t.Error("a normal restore must refuse an unreadable record")
	}
	r3, err := m3.Restore(true)
	if err != nil || len(r3.Reset) != 1 || len(r3.Errors) != 1 {
		t.Fatalf("recovery with a broken record: %+v %v", r3, err)
	}
	if _, err := os.Stat(m3.Backup + ".unreadable"); err != nil {
		t.Error("the unreadable record must be kept aside")
	}
}

// The service often gives the DNS back before the command gets to it. "0 network
// services" would then look like a failure.
func TestReportWhenThereWasNothingToGiveBack(t *testing.T) {
	const none = "The DNS no longer goes through Extra Blocker.\n"
	if got := (Report{}).Text(); got != none {
		t.Error(got)
	}
	for _, r := range []Report{{Restored: 1}, {Reset: []string{"Wi-Fi"}}, {Skipped: []string{"Dock"}}, {Errors: []string{"x"}}} {
		if got := r.Text(); r.Empty() || strings.Contains(got, none) || strings.Contains(got, "0") || strings.Count(got, "\n") != 1 {
			t.Errorf("%+v: %q", r, got)
		}
	}
}

func TestFailedRestoreKeepsTheRecord(t *testing.T) {
	f := newFake()
	m := newMac(t, f)
	if _, err := m.Point([]string{"127.0.0.1"}); err != nil {
		t.Fatal(err)
	}
	f.failSet = "USB LAN"
	if _, err := m.Restore(false); err == nil {
		t.Fatal("expected an error")
	}
	if _, err := os.Stat(m.Backup); err != nil {
		t.Fatal("the record must stay when a service could not be restored")
	}
}

// A command that hangs, or leaves a child that holds the output, must not hold up the
// way back to a working DNS.
func TestCommandsEndWhenTheirTimeIsUp(t *testing.T) {
	if os.PathSeparator != '/' {
		t.Skip("uses sh")
	}
	for _, c := range []struct {
		name, script, out, err string
	}{
		{"works", "echo yes", "yes\n", ""},
		{"fails", "echo no; exit 3", "no\n", "/bin/sh -c echo no; exit 3: exit status 3: no"},
		{"hangs", "sleep 20", "", "/bin/sh timed out"},
		{"leaves a child", "echo no; sleep 20 & exit 3", "no\n", "exit status 3"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			began := time.Now()
			out, err := ExecRunner{}.Run(2*time.Second, "/bin/sh", "-c", c.script)
			if took := time.Since(began); took > 8*time.Second {
				t.Errorf("took %v", took)
			}
			if out != c.out || (err == nil) != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) {
				t.Errorf("%q, %v", out, err)
			}
		})
	}
}

func TestParsersOnRealOutput(t *testing.T) {
	order := `An asterisk (*) denotes that a network service is disabled.
(1) "BBC micro:bit CMSIS-DAP"
(Hardware Port: "BBC micro:bit CMSIS-DAP", Device: usbmodem12402)

(2) USB 10/100/1000 LAN
(Hardware Port: USB 10/100/1000 LAN, Device: en7)

(3) VPN
(Hardware Port: com.wireguard.macos, Device: )

(4) Wi-Fi
(Hardware Port: Wi-Fi, Device: en0)
`
	if got := ParseNetworkServiceOrder(order); !reflect.DeepEqual(got, []string{`"BBC micro:bit CMSIS-DAP"`, "USB 10/100/1000 LAN", "Wi-Fi"}) {
		t.Errorf("order: %q", got)
	}
	enabled, all := ParseAllNetworkServices("An asterisk (*) denotes that a network service is disabled.\nWi-Fi\n*Thunderbolt Bridge\n")
	if !enabled["Wi-Fi"] || enabled["Thunderbolt Bridge"] || !all["Thunderbolt Bridge"] {
		t.Errorf("all services: %v %v", enabled, all)
	}
	if s, _ := ParseDNSSettings("There aren't any DNS Servers set on Wi-Fi.\n"); s.Mode != "automatic" {
		t.Error("automatic")
	}
	if _, err := ParseDNSSettings("not an address\n"); err == nil {
		t.Error("junk must be refused")
	}
	route := "   route to: default\ndestination: default\n    gateway: 192.168.68.1\n  interface: en0\n"
	if ParseDefaultInterface(route) != "en0" {
		t.Error("interface")
	}
	packet := "lease_time (uint32): 0x1c20\nrouter (ip_mult): {192.168.68.1}\ndomain_name_server (ip_mult): {192.168.1.1, 192.168.68.1, 127.0.0.1, junk}\n"
	if got := ParseDHCPServers(packet); !reflect.DeepEqual(got, []string{"192.168.1.1", "192.168.68.1"}) {
		t.Errorf("dhcp: %v", got)
	}
}

func TestLinuxCommandsAndWindowsParsing(t *testing.T) {
	l := &Linux{}
	var lines []string
	for _, c := range l.Commands([]string{"127.0.0.1", "::1"}) {
		lines = append(lines, strings.Join(c, " "))
	}
	text := strings.Join(lines, "\n")
	for _, want := range []string{
		"add rule ip extrablocker_dns output meta skuid 0 return",
		"add rule ip extrablocker_dns output udp dport 53 dnat to 127.0.0.1:53",
		"add rule ip6 extrablocker_dns output ip6 daddr ::1 return",
		"add rule ip6 extrablocker_dns output tcp dport 53 dnat to [::1]:53",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	one, err := ParseWindowsAdapters(`{"name":"Wi-Fi","index":12,"up":true,"static":"","dhcp":"192.168.1.1 192.168.1.2"}`)
	if err != nil || len(one) != 1 || !one[0].Up {
		t.Fatalf("one adapter: %v %v", one, err)
	}
	many, err := ParseWindowsAdapters(`[{"name":"Ethernet","index":3,"up":false,"static":"8.8.8.8,8.8.4.4","dhcp":""},{"name":"Wi-Fi","index":12,"up":true,"static":"","dhcp":"192.168.1.1"}]`)
	if err != nil || len(many) != 2 || splitServers(many[0].Static)[1] != "8.8.4.4" {
		t.Fatalf("adapters: %v %v", many, err)
	}
}
