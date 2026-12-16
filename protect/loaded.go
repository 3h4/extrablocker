package protect

import (
	"runtime"
	"strings"

	"extrablocker/locale/lang"
)

// Whether an installed firewall is loaded. Only root may read the rules, so the service
// looks each time it is asked how it is doing, and the app shows its answer.
const (
	FirewallLoaded = "loaded"
	FirewallGone   = "not-loaded" // installed, but its rules are not in use
)

// FirewallState is one of the two, or empty when the firewall is not installed or
// cannot be read.
func FirewallState() string { return firewallState(runtime.GOOS, exists, run) }

// macRulesInUse says whether the filter is on, the system's rules lead to Extra Blocker's
// and those are there. Another program can turn off the first or replace the second.
// known is false when pfctl does not tell, which it does only for root.
func macRulesInUse(run func(string, ...string) (string, bool)) (inUse, known bool) {
	pfctl := macSystemTools.Pfctl
	info, known := run(pfctl, "-s", "info")
	if !known || !strings.Contains(info, "Status: Enabled") {
		return false, known
	}
	main, _ := run(pfctl, "-s", "rules")
	own, _ := run(pfctl, "-a", macAnchorName, "-s", "rules")
	return strings.Contains(main, `anchor "`+macAnchorName+`"`) && len(ruleLines(own)) > 0, true
}

func firewallState(goos string, exists func(string) bool, run func(string, ...string) (string, bool)) string {
	loaded, known := false, false
	switch {
	case goos == "darwin" && exists(macAnchorPath) && !exists(macTryPlist):
		loaded, known = macRulesInUse(run)
	case goos == "linux" && exists(linuxNftPath):
		if _, known = run("nft", "list", "tables"); known {
			table, _ := run("nft", "list", "table", "inet", "extrablocker")
			loaded = strings.Contains(table, "reject")
		}
	}
	switch {
	case !known:
		return ""
	case loaded:
		return FirewallLoaded
	}
	return FirewallGone
}

// withService fills in what the service says about the firewall, where this program
// could not read it.
func withService(checks []Check, firewall string) []Check {
	for i, c := range checks {
		if c.Key != "firewall" || c.State != "unknown" {
			continue
		}
		switch firewall {
		case FirewallLoaded:
			checks[i].State, checks[i].Detail = "on", lang.T("check.loaded")
		case FirewallGone:
			checks[i].State, checks[i].Detail, checks[i].Fix = "off", lang.T("check.not-loaded"), "firewall"
		}
	}
	return checks
}
