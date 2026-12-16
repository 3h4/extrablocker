package main

import (
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"extrablocker/locale"
	"extrablocker/store"
)

const paper = "k7mf-pq2d-xw9r-ha4t"

func TestAccountWizard(t *testing.T) {
	mac := newPretendMac()
	r := createAdmin(mac, "Mac Administrator", paper)
	if !r.OK || r.Account.User != "macadministrator" {
		t.Fatalf("create: %+v", r)
	}
	if !mac.isAdmin("alex") {
		t.Fatal("creating an administrator must leave the person's account alone")
	}
	for _, c := range [][2]string{{"macadministrator", "wrong"}, {"alex", ""}, {"nobody", paper}} {
		if r := makeStandard(mac, c[0], c[1], true); r.OK || !mac.isAdmin("alex") {
			t.Fatalf("%v changed the account: %+v", c, r)
		}
	}
	if r := makeStandard(mac, "macadministrator", paper, true); !r.OK || mac.isAdmin("alex") || !mac.isAdmin("macadministrator") {
		t.Fatalf("make standard: %+v", r)
	}
}

// A Mac where one thing goes wrong.
type brokenMac struct {
	*pretendMac
	noCreate, noPassword, noToken bool
}

func (m brokenMac) create(u, n, p string) error {
	if m.noCreate {
		return nil // the exit status says nothing
	}
	return m.pretendMac.create(u, n, p)
}
func (m brokenMac) passwordWorks(u, p string) bool {
	return !m.noPassword && m.pretendMac.passwordWorks(u, p)
}
func (m brokenMac) setPassword(u, p string) error {
	if m.noCreate {
		return nil
	}
	return m.pretendMac.setPassword(u, p)
}
func (m brokenMac) hasToken(u string) bool { return u == "alex" || !m.noToken }

func TestAccountWizardNeverLocksOut(t *testing.T) {
	for name, m := range map[string]brokenMac{
		"not created": {pretendMac: newPretendMac(), noCreate: true},
		"password":    {pretendMac: newPretendMac(), noPassword: true},
		"token":       {pretendMac: newPretendMac(), noToken: true},
	} {
		if r := createAdmin(m, "Boss", paper); r.OK != (name == "token") || !r.OK && r.Message == "" {
			t.Errorf("%s: create: %+v", name, r)
		}
		if s := makeStandard(m, "boss", paper, true); s.OK || s.Message == "" || !m.isAdmin("alex") {
			t.Errorf("%s: the account was changed: %+v", name, s)
		}
	}
}

// An administrator that exists already gets the password on paper.
func TestAccountWizardChangesThePassword(t *testing.T) {
	mac := pretendAccounts("several")
	for _, c := range [][2]string{{"admin", "short"}, {"alex", paper}, {"guest", paper}, {"nobody", paper}} {
		if r := changePassword(mac, c[0], c[1]); r.OK || r.Message == "" || mac.passwordWorks(c[0], c[1]) {
			t.Errorf("%v: %+v", c, r)
		}
	}
	if r := changePassword(mac, "admin", paper); !r.OK || !mac.passwordWorks("admin", paper) || !mac.isAdmin("alex") {
		t.Fatalf("change: %+v", r)
	}
	if r := makeStandard(mac, "admin", paper, true); !r.OK || mac.isAdmin("alex") {
		t.Fatalf("make standard: %+v", r)
	}
	if r := changePassword(brokenMac{pretendMac: pretendAccounts("several"), noCreate: true}, "admin", paper); r.OK {
		t.Error("a password that macOS did not change")
	}
}

// Somebody else keeps the password. There must still be another administrator, with a
// token.
func TestAccountWizardWithoutThePassword(t *testing.T) {
	mac := pretendAccounts("several")
	for _, admin := range []string{"", "alex", "guest", "nobody"} {
		if r := makeStandard(mac, admin, "", false); r.OK || !mac.isAdmin("alex") {
			t.Errorf("%q: %+v", admin, r)
		}
	}
	if r := makeStandard(brokenMac{pretendMac: mac, noToken: true}, "admin", "", false); r.OK || !mac.isAdmin("alex") {
		t.Errorf("without a token: %+v", r)
	}
	if r := makeStandard(mac, "admin", "", false); !r.OK || mac.isAdmin("alex") || !mac.isAdmin("admin") {
		t.Errorf("make standard: %+v", r)
	}
	a := &App{st: &store.File{Path: filepath.Join(t.TempDir(), "policy.json")}}
	a.PretendAccounts("several")
	if r := a.MakeStandard("admin", ""); r.OK {
		t.Error("an empty password is not a password")
	}
	if runtime.GOOS == "darwin" {
		if r := a.LogOut(); !r.OK || r.Message == "" {
			t.Errorf("development mode only says that it would log out: %+v", r)
		}
	}
}

func TestAccountNamesAndPasswords(t *testing.T) {
	mac := newPretendMac()
	for in, want := range map[string]string{"Alex": "alex2", "مسؤول": "macadmin", "-admin x": "adminx", "Admin": "admin2", "Mac Administratör": "macadministrator", "9 lives": "macadmin"} {
		if got := freeUser(mac, cleanName(in)); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if got := cleanName("--\n"); got != T("acc.defaultName") {
		t.Errorf("an empty name: %q", got)
	}
	for _, p := range []string{"short", "with\nnewline12", "lösenord1234", " leadingspace1"} {
		if goodPassword(p) {
			t.Errorf("%q accepted", p)
		}
	}
	a := &App{}
	one, two := a.SuggestPassword(), a.SuggestPassword()
	if !regexp.MustCompile(`^([a-z2-9]{4}-){3}[a-z2-9]{4}$`).MatchString(one) || one == two || !goodPassword(one) {
		t.Errorf("suggested %q and %q", one, two)
	}
}

// Development mode and the browser preview may never reach the real accounts.
func TestAccountsArePretendInDevelopment(t *testing.T) {
	for name, a := range map[string]*App{
		"file":    {st: &store.File{Path: filepath.Join(t.TempDir(), "policy.json")}},
		"preview": {st: &store.Service{}, preview: true},
	} {
		if _, ok := a.accounts().(*pretendMac); !ok {
			t.Errorf("%s uses the real accounts", name)
		}
		if runtime.GOOS == "darwin" && !a.Accounts().Practice {
			t.Errorf("%s does not say that the accounts are pretend", name)
		}
	}
	if (&App{}).Accounts().Available {
		t.Error("the wizard must wait until Extra Blocker is installed")
	}
}

// Every mode is a copy: changing it leaves the next one as it was.
func TestPretendAccountModes(t *testing.T) {
	a := &App{st: &store.File{Path: filepath.Join(t.TempDir(), "policy.json")}}
	for mode, admin := range map[string]bool{"admin": true, "standard": false, "several": true} {
		for range 2 {
			a.PretendAccounts(mode)
			m := a.accounts().(*pretendMac)
			if m.mode != mode || m.isAdmin("alex") != admin || len(otherAdmins(m)) != len(m.order)/2 {
				t.Errorf("%s: %+v", mode, allAccounts(m))
			}
			createAdmin(m, "Boss", paper)
			makeStandard(m, "boss", paper, true)
		}
	}
	if runtime.GOOS != "darwin" {
		return
	}
	a.PretendAccounts("real")
	m, sys := a.accounts().(*pretendMac), realAccounts()
	if m.mode != "real" || m.current() != sys.current() || len(allAccounts(m)) != len(allAccounts(sys)) {
		t.Error("this Mac's accounts are not the ones shown")
	}
}

func TestNoCenterDots(t *testing.T) {
	for _, code := range locale.Languages {
		for k, v := range readLang(t, code) {
			if s, ok := v.(string); ok && strings.Contains(s, "·") {
				t.Errorf("%s %s has a center dot", code, k)
			}
		}
	}
}

func TestStartLanguage(t *testing.T) {
	for arg, want := range map[string]string{"--lang=sv": "sv", "--lang=xx": "", "--lang=": "", "sv": ""} {
		if got := startLanguage([]string{"-x", arg}); got != want {
			t.Errorf("%s: %q, want %q", arg, got, want)
		}
	}
}
