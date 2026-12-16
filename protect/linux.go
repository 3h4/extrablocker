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

func linuxFirewall() Plan {
	nft := fmt.Sprintf(`# ExtraBlocker DNS lock. Only the local resolver (%s) may send DNS out.
# The first two lines take away rules that are loaded already.
table inet extrablocker {}
delete table inet extrablocker
table inet extrablocker {
  set doh4 { type ipv4_addr; elements = { %s } }
  set doh6 { type ipv6_addr; elements = { %s } }
  chain output {
    type filter hook output priority 0; policy accept;
    oifname "lo" accept
    # The service redirects DNS to this computer before these rules, and the packet still
    # names the network it was meant for.
    ip daddr 127.0.0.0/8 accept
    ip6 daddr ::1 accept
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
`, resolverUser, strings.Join(DoHIPv4, ", "), strings.Join(DoHIPv6, ", "), resolverUser, resolverUser)
	unit := `[Unit]
Description=Extra Blocker DNS lock
After=extrablocker.service
PartOf=extrablocker.service

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/usr/sbin/nft -f ` + linuxNftPath + `
ExecStop=-/usr/sbin/nft delete table inet extrablocker

[Install]
WantedBy=extrablocker.service
`
	return Plan{
		Key:     "firewall",
		OS:      "linux",
		Title:   lang.T("check.firewall"),
		Summary: lang.T("protect.linux.firewallSummary", "user", resolverUser),
		Ready:   true,
		Warnings: []string{
			lang.T("protect.linux.warnStopped"),
			lang.T("protect.linux.warnAlready"),
		},
		Steps: []Step{
			{Title: lang.T("protect.step.writeTable"), Path: linuxNftPath, Content: nft},
			{Title: lang.T("protect.step.checkTable"), Command: []string{"nft", "-c", "-f", linuxNftPath}},
			{Title: lang.T("step.writeUnit"), Path: linuxUnitPath, Content: unit},
			{Title: lang.T("protect.step.startNowAndBoot"), Command: []string{"systemctl", "enable", linuxUnit}},
			{Title: lang.T("protect.step.startNowAndBoot"), Command: []string{"systemctl", "restart", linuxUnit}},
		},
		Undo: []Step{
			{Title: lang.T("protect.step.stopUnit"), Command: []string{"systemctl", "disable", "--now", linuxUnit}},
			{Title: lang.T("protect.step.removeFiles"), Command: []string{"rm", "-f", linuxNftPath, linuxUnitPath}},
			{Title: lang.T("step.remove", "name", linuxFolder), Command: []string{"rmdir", linuxFolder}},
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
	browser := Check{Key: "browser", Title: t.T("check.browser"), State: "on", Detail: t.T("check.all-browsers")}
	if len(off) > 0 {
		browser.State, browser.Detail = "off", t.T("check.files-missing", "n", len(off), "total", len(off)+len(on))
	}
	firewall := Check{Key: "firewall", Title: t.T("check.firewall")}
	if out, ok := run("nft", "list", "table", "inet", "extrablocker"); ok && strings.Contains(out, "reject") {
		firewall.State, firewall.Detail = "on", t.T("check.table-loaded")
	} else if exists(linuxNftPath) {
		firewall.State, firewall.Detail = "unknown", t.T("check.installed-root")
	} else {
		firewall.State, firewall.Detail = "off", missing(true)
		firewall.Fix = "firewall" // an administrator installs it from the app
	}
	return []Check{browser, firewall}
}
