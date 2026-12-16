package protect

// Windows: registry policies for the browsers and Windows' own DoH, and firewall rules.

import (
	"fmt"
	"strings"

	"extrablocker/locale/lang"
)

const (
	winDir            = `C:\ProgramData\ExtraBlocker\protect`
	winBrowserScript  = winDir + `\browser-policy.ps1`
	winBrowserUndo    = winDir + `\browser-policy-undo.ps1`
	winFirewallScript = winDir + `\firewall.ps1`
	winFirewallUndo   = winDir + `\firewall-undo.ps1`

	// winFirewallReady stays false until the rules have run on a real computer.
	winFirewallReady = false
)

func ps(path string) []string {
	return []string{"powershell.exe", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", path}
}

func windowsBrowser() Plan {
	script := `# ExtraBlocker: secure DNS off in the browsers and in Windows. Run as an administrator.
$ErrorActionPreference = 'Stop'
function Set-Policy($path, $name, $value, $type) {
  # New-Item empties a key that is there, with the policies somebody else has in it.
  if (-not (Test-Path $path)) { New-Item -Path $path -Force | Out-Null }
  New-ItemProperty -Path $path -Name $name -Value $value -PropertyType $type -Force | Out-Null
}
Set-Policy 'HKLM:\SOFTWARE\Policies\Google\Chrome' 'DnsOverHttpsMode' 'off' String
Set-Policy 'HKLM:\SOFTWARE\Policies\Microsoft\Edge' 'DnsOverHttpsMode' 'off' String
Set-Policy 'HKLM:\SOFTWARE\Policies\BraveSoftware\Brave' 'DnsOverHttpsMode' 'off' String
Set-Policy 'HKLM:\SOFTWARE\Policies\Mozilla\Firefox\DNSOverHTTPS' 'Enabled' 0 DWord
Set-Policy 'HKLM:\SOFTWARE\Policies\Mozilla\Firefox\DNSOverHTTPS' 'Locked' 1 DWord
# Windows' own DoH: 1 = prohibit.
Set-Policy 'HKLM:\SOFTWARE\Policies\Microsoft\Windows NT\DNSClient' 'DoHPolicy' 1 DWord
`
	undo := `# ExtraBlocker: remove the browser policy. Run as an administrator.
Remove-ItemProperty -Path 'HKLM:\SOFTWARE\Policies\Google\Chrome' -Name 'DnsOverHttpsMode' -ErrorAction SilentlyContinue
Remove-ItemProperty -Path 'HKLM:\SOFTWARE\Policies\Microsoft\Edge' -Name 'DnsOverHttpsMode' -ErrorAction SilentlyContinue
Remove-ItemProperty -Path 'HKLM:\SOFTWARE\Policies\BraveSoftware\Brave' -Name 'DnsOverHttpsMode' -ErrorAction SilentlyContinue
Remove-Item -Path 'HKLM:\SOFTWARE\Policies\Mozilla\Firefox\DNSOverHTTPS' -Recurse -ErrorAction SilentlyContinue
Remove-ItemProperty -Path 'HKLM:\SOFTWARE\Policies\Microsoft\Windows NT\DNSClient' -Name 'DoHPolicy' -ErrorAction SilentlyContinue
`
	return Plan{
		Key:     "browser",
		OS:      "windows",
		Title:   lang.T("protect.windows.browserTitle"),
		Summary: lang.T("protect.windows.browserSummary"),
		Ready:   true,
		Steps: []Step{
			{Title: lang.T("protect.step.writeScript"), Path: winBrowserScript, Content: script},
			{Title: lang.T("protect.step.runScript"), Command: ps(winBrowserScript)},
		},
		Undo: []Step{
			{Title: lang.T("protect.step.writeUndo"), Path: winBrowserUndo, Content: undo},
			{Title: lang.T("protect.step.runUndo"), Command: ps(winBrowserUndo)},
		},
	}
}

func windowsFirewall() Plan {
	ips := append(append([]string{}, DoHIPv4...), DoHIPv6...)
	script := fmt.Sprintf(`# ExtraBlocker: stop the big DoH services. Run as an administrator.
$ErrorActionPreference = 'Stop'
$doh = @(%s)
New-NetFirewallRule -DisplayName 'ExtraBlocker: DoH services (TCP)' -Group 'ExtraBlocker' -Direction Outbound -Action Block -Protocol TCP -RemotePort 443,853 -RemoteAddress $doh | Out-Null
New-NetFirewallRule -DisplayName 'ExtraBlocker: DoH services (UDP)' -Group 'ExtraBlocker' -Direction Outbound -Action Block -Protocol UDP -RemotePort 443,853 -RemoteAddress $doh | Out-Null
`, "'"+strings.Join(ips, "','")+"'")
	undo := `# ExtraBlocker: remove the firewall rules. Run as an administrator.
Remove-NetFirewallRule -Group 'ExtraBlocker' -ErrorAction SilentlyContinue
`
	return Plan{
		Key:     "firewall",
		OS:      "windows",
		Title:   lang.T("check.firewall.windows"),
		Summary: lang.T("protect.windows.firewallSummary"),
		Ready:   winFirewallReady,
		Warnings: []string{
			lang.T("protect.windows.warnBlockWins"),
			lang.T("protect.windows.warnUntested"),
		},
		Steps: []Step{
			{Title: lang.T("protect.step.writeScript"), Path: winFirewallScript, Content: script},
			{Title: lang.T("protect.step.runScript"), Command: ps(winFirewallScript)},
		},
		Undo: []Step{
			{Title: lang.T("protect.step.writeUndo"), Path: winFirewallUndo, Content: undo},
			{Title: lang.T("protect.step.runUndo"), Command: ps(winFirewallUndo)},
		},
	}
}

func windowsStatus() []Check {
	t := lang.Current()
	browser := Check{Key: "browser", Title: t.T("check.browser"), State: "off", Detail: t.T("check.not-installed")}
	if out, ok := run("reg", "query", `HKLM\SOFTWARE\Policies\Google\Chrome`, "/v", "DnsOverHttpsMode"); ok && strings.Contains(out, "off") {
		browser.State, browser.Detail = "on", t.T("check.registry")
	}
	firewall := Check{Key: "firewall", Title: t.T("check.firewall.windows"), State: "off", Detail: missing(winFirewallReady)}
	if out, ok := run("netsh", "advfirewall", "firewall", "show", "rule", "name=ExtraBlocker: DoH services (TCP)"); ok && strings.Contains(out, "Block") {
		firewall.State, firewall.Detail = "on", t.T("check.rules-present")
	}
	return []Check{browser, firewall}
}
