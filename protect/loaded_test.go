package protect

import (
	"strings"
	"testing"
)

func TestFirewallState(t *testing.T) {
	const info, main, own = "Status: Enabled for 0 days", `anchor "com.apple/*" all` + "\n" + `anchor "se.extrablocker" all`, "block return out quick"
	for name, tc := range map[string]struct {
		info, main, own string
		installed       bool
		want            string
	}{
		"loaded":        {info, main, own, true, FirewallLoaded},
		"not installed": {info, main, own, false, ""},
		"turned off":    {"Status: Disabled", main, own, true, FirewallGone},
		"replaced":      {info, `anchor "com.apple/*" all`, own, true, FirewallGone},
		"emptied":       {info, main, "", true, FirewallGone},
		"not root":      {"", "", "", true, ""},
	} {
		got := firewallState("darwin", func(p string) bool { return tc.installed && p == macAnchorPath },
			func(_ string, args ...string) (string, bool) {
				switch strings.Join(args, " ") {
				case "-s info":
					return tc.info, tc.info != ""
				case "-s rules":
					return tc.main, true
				}
				return tc.own, true
			})
		if got != tc.want {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestWithService(t *testing.T) {
	unread := func() []Check {
		return []Check{{Key: "browser", State: "unknown"}, {Key: "firewall", State: "unknown"}}
	}
	if c := withService(unread(), ""); c[1].State != "unknown" {
		t.Error("an older service says nothing", c)
	}
	if c := withService(unread(), FirewallLoaded); c[1].State != "on" || c[0].State != "unknown" {
		t.Error(c)
	}
	if c := withService(unread(), FirewallGone); c[1].State != "off" || c[1].Fix != "firewall" {
		t.Error(c)
	}
	if c := withService([]Check{{Key: "firewall", State: "off"}}, FirewallLoaded); c[0].State != "off" {
		t.Error("only what could not be read is filled in", c)
	}
}
