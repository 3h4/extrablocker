package sysdns

// Windows: the DNS servers of each connected network adapter, through PowerShell. Like
// macOS, every original setting is saved before anything changes. Static IPv6 DNS
// servers are not saved: restoring "automatic" resets both address families.
//
// Not yet tried on a real Windows machine.

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
)

type Windows struct {
	Run        Runner
	Backup     string
	Unrestored string
}

type winAdapter struct {
	Name   string `json:"name"`
	Index  int    `json:"index"`
	Up     bool   `json:"up"`
	Static string `json:"static"`
	DHCP   string `json:"dhcp"`
}

const winAdaptersScript = `$ErrorActionPreference='Stop'
@(Get-NetAdapter | ForEach-Object {
  $p = "HKLM:\SYSTEM\CurrentControlSet\Services\Tcpip\Parameters\Interfaces\$($_.InterfaceGuid)"
  $i = Get-ItemProperty -Path $p -ErrorAction SilentlyContinue
  [pscustomobject]@{ name = $_.Name; index = [int]$_.ifIndex; up = ($_.Status -eq 'Up');
    static = [string]$i.NameServer; dhcp = [string]$i.DhcpNameServer }
}) | ConvertTo-Json -Compress`

func (w *Windows) ps(script string) (string, error) {
	return w.Run.Run(30*time.Second, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
}

func (w *Windows) adapters() ([]winAdapter, error) {
	out, err := w.ps(winAdaptersScript)
	if err != nil {
		return nil, err
	}
	return ParseWindowsAdapters(out)
}

// ParseWindowsAdapters reads the script's JSON (an object when there is one adapter).
func ParseWindowsAdapters(out string) ([]winAdapter, error) {
	out = strings.TrimSpace(out)
	if out == "" {
		return nil, nil
	}
	var list []winAdapter
	if strings.HasPrefix(out, "{") {
		var one winAdapter
		if err := json.Unmarshal([]byte(out), &one); err != nil {
			return nil, err
		}
		return []winAdapter{one}, nil
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		return nil, err
	}
	return list, nil
}

func splitServers(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == ';' })
}

func (w *Windows) services() ([]string, map[string]bool, error) {
	list, err := w.adapters()
	if err != nil {
		return nil, nil, err
	}
	var active []string
	all := map[string]bool{}
	for _, a := range list {
		all[a.Name] = true
		if a.Up {
			active = append(active, a.Name)
		}
	}
	return active, all, nil
}

func (w *Windows) get(name string) (Settings, error) {
	list, err := w.adapters()
	if err != nil {
		return Settings{}, err
	}
	for _, a := range list {
		if a.Name == name {
			if servers := splitServers(a.Static); len(servers) > 0 {
				return Settings{Mode: "manual", Servers: servers}, nil
			}
			return Settings{Mode: "automatic", Servers: []string{}}, nil
		}
	}
	return Settings{}, errors.New("the network adapter is not there: " + name)
}

func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

func (w *Windows) set(name string, s Settings) error {
	script := "Set-DnsClientServerAddress -InterfaceAlias " + psQuote(name)
	if s.Mode == "automatic" {
		script += " -ResetServerAddresses"
	} else {
		if len(s.Servers) == 0 {
			return errors.New("the saved DNS settings for " + name + " are invalid")
		}
		quoted := make([]string, len(s.Servers))
		for i, v := range s.Servers {
			quoted[i] = psQuote(v)
		}
		script += " -ServerAddresses " + strings.Join(quoted, ",")
	}
	_, err := w.ps(script)
	return err
}

func (w *Windows) Point(local []string) (int, error) { return pointServices(w, w.Backup, local) }

func (w *Windows) Restore(reset bool) (Report, error) {
	return restoreServices(w, w.Backup, w.Unrestored, reset)
}

func (w *Windows) Pointing() (int, int, error) { return countPointing(w) }

func (w *Windows) NetworkDNS() []string {
	list, err := w.adapters()
	if err != nil {
		return nil
	}
	for _, a := range list {
		if a.Up {
			if s := cleanServers(splitServers(a.DHCP)); len(s) > 0 {
				return s
			}
		}
	}
	return nil
}

func (w *Windows) FlushCaches() {
	_, _ = w.Run.Run(10*time.Second, "ipconfig.exe", "/flushdns")
}
