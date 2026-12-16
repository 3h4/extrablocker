package protect

// Linux: managed policy files for the browsers, and an nftables table for the firewall.

import (
	"fmt"
	"strings"

	"extrablocker/locale/lang"
)

const (
	linuxChromiumPolicy = `{
  "DnsOverHttpsMode": "off"
}
`
	linuxFirefoxPolicy = `{
  "policies": {
    "DNSOverHTTPS": { "Enabled": false, "Locked": true }
  }
}
`
	linuxNftPath  = "/etc/extrablocker/dnslock.nft"
	linuxUnitPath = "/etc/systemd/system/extrablocker-dnslock.service"

	// linuxFirewallReady stays false until the rules have run on a real computer.
	linuxFirewallReady = false
)

var linuxChromiumDirs = []string{
	"/etc/opt/chrome/policies/managed",
	"/etc/chromium/policies/managed",
	"/etc/opt/edge/policies/managed",
	"/etc/brave/policies/managed",
}

func linuxBrowser() Plan {
	p := Plan{
		Key:     "browser",
		OS:      "linux",
		Title:   lang.T("check.browser"),
		Summary: lang.T("protect.linux.browserSummary"),
		Ready:   true,
	}
	for _, d := range linuxChromiumDirs {
		path := d + "/extrablocker.json"
		p.Steps = append(p.Steps, Step{Title: lang.T("protect.step.policyIn", "folder", d), Path: path, Content: linuxChromiumPolicy})
		p.Undo = append(p.Undo, Step{Title: lang.T("step.remove", "name", path), Command: []string{"rm", "-f", path}})
	}
	p.Steps = append(p.Steps, Step{Title: lang.T("protect.step.firefoxPolicy"), Path: "/etc/firefox/policies/policies.json", Content: linuxFirefoxPolicy})
	p.Undo = append(p.Undo, Step{Title: lang.T("protect.step.removeFirefox"), Command: []string{"rm", "-f", "/etc/firefox/policies/policies.json"}})
	return p
}

func linuxFirewall(o Options) Plan {
	if o.ResolverUser == "" {
		o.ResolverUser = "root"
	}
	nft := fmt.Sprintf(`# ExtraBlocker DNS lock. Only the local resolver (%s) may send DNS out.
table inet extrablocker {
  set doh4 { type ipv4_addr; elements = { %s } }
  set doh6 { type ipv6_addr; elements = { %s } }
  chain output {
    type filter hook output priority 0; policy accept;
    oifname "lo" accept
    meta skuid "%s" udp dport { 53, 853 } accept
    meta skuid "%s" tcp dport { 53, 853 } accept
    udp dport { 53, 853 } reject
    tcp dport { 53, 853 } reject with tcp reset
    ip daddr @doh4 tcp dport { 443, 853 } reject with tcp reset
    ip daddr @doh4 udp dport { 443, 853 } reject
    ip6 daddr @doh6 tcp dport { 443, 853 } reject with tcp reset
    ip6 daddr @doh6 udp dport { 443, 853 } reject
  }
}
`, o.ResolverUser, strings.Join(DoHIPv4, ", "), strings.Join(DoHIPv6, ", "), o.ResolverUser, o.ResolverUser)
	unit := `[Unit]
Description=Extra Blocker DNS lock
After=network-pre.target
Wants=network-pre.target

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/usr/sbin/nft -f ` + linuxNftPath + `
ExecStop=/usr/sbin/nft delete table inet extrablocker

[Install]
WantedBy=multi-user.target
`
	return Plan{
		Key:     "firewall",
		OS:      "linux",
		Title:   lang.T("check.firewall"),
		Summary: lang.T("protect.linux.firewallSummary", "user", o.ResolverUser),
		Ready:   linuxFirewallReady,
		Warnings: []string{
			lang.T("protect.linux.warnStopped"),
			lang.T("protect.linux.warnAlready"),
		},
		Steps: []Step{
			{Title: lang.T("protect.step.writeTable"), Path: linuxNftPath, Content: nft},
			{Title: lang.T("protect.step.checkTable"), Command: []string{"nft", "-c", "-f", linuxNftPath}},
			{Title: lang.T("step.writeUnit"), Path: linuxUnitPath, Content: unit},
			{Title: lang.T("protect.step.startNowAndBoot"), Command: []string{"systemctl", "enable", "--now", "extrablocker-dnslock.service"}},
		},
		Undo: []Step{
			{Title: lang.T("protect.step.stopUnit"), Command: []string{"systemctl", "disable", "--now", "extrablocker-dnslock.service"}},
			{Title: lang.T("protect.step.removeFiles"), Command: []string{"rm", "-f", linuxNftPath, linuxUnitPath}},
		},
	}
}

func linuxStatus() []Check {
	var on, off []string
	for _, d := range linuxChromiumDirs {
		if fileContains(d+"/extrablocker.json", `"off"`) {
			on = append(on, d)
		} else {
			off = append(off, d)
		}
	}
	if fileContains("/etc/firefox/policies/policies.json", "DNSOverHTTPS") {
		on = append(on, "Firefox")
	} else {
		off = append(off, "Firefox")
	}
	t := lang.Current()
	browser := Check{Key: "browser", Title: t.T("check.browser"), State: "on", Detail: t.T("check.all-browsers"), Code: "all-browsers"}
	if len(off) > 0 {
		browser.State, browser.Detail, browser.Code = "off", t.T("check.files-missing", "n", len(off), "total", len(off)+len(on)), "files-missing"
		browser.Count, browser.Total = len(off), len(off)+len(on)
	}
	firewall := Check{Key: "firewall", Title: t.T("check.firewall")}
	if out, ok := run("nft", "list", "table", "inet", "extrablocker"); ok && strings.Contains(out, "reject") {
		firewall.State, firewall.Detail, firewall.Code = "on", t.T("check.table-loaded"), "table-loaded"
	} else if exists(linuxNftPath) {
		firewall.State, firewall.Detail, firewall.Code = "unknown", t.T("check.installed-root"), "installed-root"
	} else {
		firewall.State = "off"
		firewall.Detail, firewall.Code = missing(linuxFirewallReady)
	}
	return []Check{browser, firewall}
}
