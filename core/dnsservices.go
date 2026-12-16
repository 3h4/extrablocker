package core

// The DNS services list: public encrypted-DNS services that browsers and apps could
// use to ask someone other than ExtraBlocker. Blocking their names stops a browser's
// "secure DNS" before it starts, because it must look the service up through the
// system's DNS first. It is an ordinary list ("type: dns" in the text file).

const DNSPurpose = "dns"
const dnsColor = "#4A4F55"

// DNSListName is the name the list of DNS services is given. The app and the command
// show it in the person's language.
const DNSListName = "DNS services"

// DNSServiceDomains are concrete names only. Each covers its subdomains.
var DNSServiceDomains = []string{
	"use-application-dns.net", // Firefox's canary: NXDOMAIN turns off its automatic DoH
	"dns.google",
	"cloudflare-dns.com",
	"one.one.one.one",
	"quad9.net",
	"doh.opendns.com",
	"doh.familyshield.opendns.com",
	"dns.nextdns.io",
	"adguard-dns.com",
	"dns.adguard.com",
	"doh.cleanbrowsing.org",
	"dns.mullvad.net",
	"doh.mullvad.net",
	"dns.controld.com",
	"freedns.controld.com",
	"doh.dns.sb",
	"dns0.eu",
	"dns.alidns.com",
	"doh.pub",
	"doh.libredns.gr",
	"dns.digitale-gesellschaft.ch",
	"doh.ffmuc.net",
	"ordns.he.net",
	"doh.applied-privacy.net",
	"dns.njal.la",
	"dns.switch.ch",
}

func DNSServicesList(id string) List {
	l := NewList(id, DNSListName, dnsColor)
	l.Blocks = append([]string{}, DNSServiceDomains...)
	l.Purpose = DNSPurpose
	return l
}

func FindDNSList(p *Policy) *List {
	for i := range p.Lists {
		if p.Lists[i].Purpose == DNSPurpose {
			return &p.Lists[i]
		}
	}
	return nil
}

// EnsureDNSList adds the list when a policy has none, e.g. after a Cold Turkey import.
func EnsureDNSList(p Policy) Policy {
	if FindDNSList(&p) != nil {
		return p
	}
	out := p.Clone()
	out.Lists = append(out.Lists, DNSServicesList(out.NewListID()))
	return out
}
