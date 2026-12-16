package protect

// macOS: a configuration profile for the browsers, and a pf anchor for the firewall.

import (
	"fmt"
	"strings"

	"extrablocker/locale/lang"
)

const (
	macProfileID   = "se.extrablocker.dnspolicy"
	macProfilePath = "/Library/Application Support/ExtraBlocker/protect/extrablocker-dns.mobileconfig"
	macAnchorName  = "se.extrablocker"
	macAnchorPath  = "/etc/pf.anchors/se.extrablocker"
	macPFConf      = "/Library/Application Support/ExtraBlocker/protect/pf.conf"
	macPFPlist     = "/Library/LaunchDaemons/se.extrablocker.pf.plist"

	// macFirewallReady: the rules ran on a real Mac in a trial on 2026-12-14. Ordinary
	// DNS and web pages worked, and DNS straight out and the DoH addresses were stopped.
	macFirewallReady = true
)

// MacProfileName is the profile's name in System Settings. It is the same in every
// language, so the file is too, and the app's guide names it as it is.
const MacProfileName = "Extra Blocker: secure DNS off"

func macBrowser() Plan {
	return Plan{
		Key:     "browser",
		OS:      "darwin",
		Title:   lang.T("check.browser"),
		Summary: lang.T("protect.mac.browserSummary"),
		Ready:   true,
		Steps: []Step{
			{Title: lang.T("protect.step.writeProfile"), Path: macProfilePath, Content: macProfile()},
			{Title: lang.T("protect.step.openProfile"), Command: []string{"/usr/bin/open", macProfilePath},
				Manual: lang.T("protect.mac.approve")},
		},
		Undo: []Step{
			{Title: lang.T("protect.step.removeProfile"), Command: []string{"/usr/bin/profiles", "remove", "-identifier", macProfileID}},
		},
	}
}

func macProfile() string {
	payload := func(domain, uuid, body string) string {
		return fmt.Sprintf(`		<dict>
			<key>PayloadType</key><string>%s</string>
			<key>PayloadIdentifier</key><string>%s.%s</string>
			<key>PayloadUUID</key><string>%s</string>
			<key>PayloadVersion</key><integer>1</integer>
%s
		</dict>
`, domain, macProfileID, domain, uuid, body)
	}
	chromium := "\t\t\t<key>DnsOverHttpsMode</key><string>off</string>"
	firefox := `			<key>EnterprisePoliciesEnabled</key><true/>
			<key>DNSOverHTTPS</key>
			<dict><key>Enabled</key><false/><key>Locked</key><true/></dict>`
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>PayloadDisplayName</key><string>` + MacProfileName + `</string>
	<key>PayloadDescription</key><string>Turns off secure DNS (DoH) in the browsers, so that they use Extra Blocker.</string>
	<key>PayloadIdentifier</key><string>` + macProfileID + `</string>
	<key>PayloadUUID</key><string>6F1C2D8E-5B0A-4C3E-9D47-1E2B3C4D5E60</string>
	<key>PayloadType</key><string>Configuration</string>
	<key>PayloadScope</key><string>System</string>
	<key>PayloadVersion</key><integer>1</integer>
	<key>PayloadRemovalDisallowed</key><false/>
	<key>PayloadContent</key>
	<array>
` + payload("com.google.Chrome", "6F1C2D8E-5B0A-4C3E-9D47-1E2B3C4D5E61", chromium) +
		payload("com.microsoft.Edge", "6F1C2D8E-5B0A-4C3E-9D47-1E2B3C4D5E62", chromium) +
		payload("com.brave.Browser", "6F1C2D8E-5B0A-4C3E-9D47-1E2B3C4D5E63", chromium) +
		payload("org.mozilla.firefox", "6F1C2D8E-5B0A-4C3E-9D47-1E2B3C4D5E64", firefox) +
		`	</array>
</dict>
</plist>
`
}

func macFirewall(o Options) Plan {
	if o.ResolverUser == "" {
		o.ResolverUser = "root"
	}
	anchor := fmt.Sprintf(`# ExtraBlocker DNS lock (pf anchor %s).
# Only the local resolver may talk DNS to the outside. Everything else gets an
# immediate refusal instead of a timeout. Loopback is untouched, so the system still
# reaches the resolver on 127.0.0.1.
table <extrablocker_doh> const { %s }
table <extrablocker_doh6> const { %s }
pass out quick on ! lo0 proto { udp tcp } to any port { 53 853 } user { %s }
block return out quick on ! lo0 proto { udp tcp } to any port { 53 853 }
block return out quick proto { udp tcp } to <extrablocker_doh> port { 443 853 }
block return out quick inet6 proto { udp tcp } to <extrablocker_doh6> port { 443 853 }
`, macAnchorName, strings.Join(DoHIPv4, " "), strings.Join(DoHIPv6, " "), o.ResolverUser)
	conf := fmt.Sprintf(`# ExtraBlocker: the system's own pf rules plus the DNS lock.
include "/etc/pf.conf"
anchor "%s"
load anchor "%s" from "%s"
`, macAnchorName, macAnchorName, macAnchorPath)
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>se.extrablocker.pf</string>
	<key>ProgramArguments</key>
	<array><string>/sbin/pfctl</string><string>-E</string><string>-f</string><string>` + macPFConf + `</string></array>
	<key>RunAtLoad</key><true/>
</dict>
</plist>
`
	return Plan{
		Key:     "firewall",
		OS:      "darwin",
		Title:   lang.T("check.firewall"),
		Summary: lang.T("protect.mac.firewallSummary", "user", o.ResolverUser),
		Ready:   macFirewallReady,
		Warnings: []string{
			lang.T("protect.mac.warnStopped"),
			lang.T("protect.mac.warnTest"),
		},
		Steps: []Step{
			{Title: lang.T("protect.step.writeAnchor"), Path: macAnchorPath, Content: anchor},
			{Title: lang.T("protect.step.writePFConf"), Path: macPFConf, Content: conf},
			{Title: lang.T("protect.step.checkRules"), Command: []string{"/sbin/pfctl", "-n", "-f", macPFConf}},
			{Title: lang.T("step.writeLaunchd"), Path: macPFPlist, Content: plist},
			{Title: lang.T("protect.step.loadNow"), Command: []string{"/bin/launchctl", "bootstrap", "system", macPFPlist}},
		},
		Undo: []Step{
			{Title: lang.T("protect.step.emptyAnchor"), Command: []string{"/sbin/pfctl", "-a", macAnchorName, "-F", "all"}},
			{Title: lang.T("protect.step.stopJob"), Command: []string{"/bin/launchctl", "bootout", "system", macPFPlist}},
			{Title: lang.T("protect.step.reloadSystem"), Command: []string{"/sbin/pfctl", "-f", "/etc/pf.conf"}},
			{Title: lang.T("protect.step.removeFiles"), Command: []string{"/bin/rm", "-f", macAnchorPath, macPFConf, macPFPlist}},
		},
	}
}

func macStatus() []Check {
	browsers := []struct{ name, domain string }{
		{"Chrome", "com.google.Chrome"}, {"Edge", "com.microsoft.Edge"}, {"Brave", "com.brave.Browser"},
	}
	var on, off []string
	for _, b := range browsers {
		v, ok := run("/usr/bin/defaults", "read", "/Library/Managed Preferences/"+b.domain, "DnsOverHttpsMode")
		if ok && v == "off" {
			on = append(on, b.name)
		} else {
			off = append(off, b.name)
		}
	}
	if fileContains("/Library/Managed Preferences/org.mozilla.firefox.plist", "DNSOverHTTPS") {
		on = append(on, "Firefox")
	} else {
		off = append(off, "Firefox")
	}
	t := lang.Current()
	browser := Check{Key: "browser", Title: t.T("check.browser"), State: "off", Fix: "profile"}
	switch {
	case len(off) == 0:
		browser.State, browser.Detail, browser.Fix, browser.Code, browser.Items = "on", t.Join(on), "", "on", on
	case len(on) > 0:
		browser.Detail, browser.Code, browser.Items = t.T("check.missing-for", "items", t.Join(off)), "missing-for", off
	case exists(macProfilePath):
		browser.Detail, browser.Code = t.T("check.waiting"), "waiting" // the installer has handed it to macOS
	default:
		browser.Detail, browser.Code = t.T("check.not-installed"), "not-installed"
	}
	firewall := Check{Key: "firewall", Title: t.T("check.firewall")}
	if exists(macTryPlist) {
		firewall.State, firewall.Detail, firewall.Code = "on", t.T("check.trying"), "trying"
	} else if !exists(macAnchorPath) {
		firewall.State = "off"
		firewall.Detail, firewall.Code = missing(macFirewallReady)
		if macFirewallReady {
			firewall.Fix = "firewall" // an administrator installs it from the app
		}
	} else if out, ok := run("/sbin/pfctl", "-a", macAnchorName, "-sr"); ok && strings.Contains(out, "block") {
		firewall.State, firewall.Detail, firewall.Code = "on", t.T("check.anchor-loaded"), "anchor-loaded"
	} else {
		firewall.State, firewall.Detail, firewall.Code = "unknown", t.T("check.installed-admin"), "installed-admin"
	}
	return []Check{browser, firewall}
}
