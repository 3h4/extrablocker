package main

// The wizard that makes the padlock stronger on a Mac: a separate administrator with a
// password of its own, and the person's own account made standard. accounts.js draws it.
//
// The rule that matters is that nobody is locked out. Nothing is changed before the
// person has typed the new password again. The person's account is then changed with the
// other administrator's name and password, so it cannot happen unless that account
// works. Only when the person says that somebody else keeps that password does macOS ask
// for their own instead. The passwords are handed on through pipes or in memory, never
// in a file, a log or a command line, and are not kept. Copy is the exception: it puts
// the password on the clipboard, which is emptied when the wizard closes.

import (
	"crypto/rand"
	"math/big"
	"os"
	"strings"
	"sync"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"extrablocker/locale"
	"extrablocker/service"
	"extrablocker/store"
)

// AdminAccount is an administrator on this computer.
type AdminAccount struct{ User, Name string }

// AccountState is what the wizard starts from.
type AccountState struct {
	Available bool   // only on a Mac or Linux with Extra Blocker
	Practice  bool   // development mode, where the accounts are pretend
	Mode      string // which pretend accounts, see pretendAccounts
	Name      string
	Admin     bool           // the person's own account is an administrator
	Others    []AdminAccount // the other administrators
	All       []Account      // everyone with an account, the person first
	Session   string         // this login, another one after logging out and in
	Groups    []string       // on Linux: groups the person leaves too, see accounts.RootGroups
}

// Account is one row in the wizard's list.
type Account struct {
	Name       string
	Admin, You bool
}

// AccountResult is the answer to creating an administrator.
type AccountResult struct {
	OK      bool
	Message string // why not
	Account AdminAccount
}

// accountSystem is the Mac's accounts. pretendMac stands in for it in development mode
// and in tests, so that neither can change a real account.
type accountSystem interface {
	current() AdminAccount
	isAdmin(user string) bool
	admins() []AdminAccount
	people() []AdminAccount // every account a person can sign in to
	exists(user string) bool
	hasToken(user string) bool // the secure token that FileVault and updates need
	passwordWorks(user, password string) bool
	create(user, name, password string) error // macOS asks for an administrator
	setPassword(user, password string) error  // macOS asks for an administrator
	// makeStandard runs as admin. Without a password the system asks for the person's own.
	// It answers with what still gives the account rights, for the person to read.
	makeStandard(user, admin, password string) (left string, err error)
	groups(user string) []string // on Linux, besides the one for administrators
	session() string
	logOut() error // apps with unsaved work may ask, and the person may cancel
}

type accountSetup struct {
	mu      sync.Mutex // one change at a time
	pretend *pretendMac
	copied  string // what Copy put on the clipboard, until the wizard closes
}

// accounts is the Mac's own accounts only with the real service and in the real window.
func (a *App) accounts() accountSystem {
	if a.preview || a.devAdmin() {
		if a.setup.pretend == nil {
			mode := "real"
			if a.preview {
				mode = "admin" // a browser is not shown who uses this Mac
			}
			a.setup.pretend = pretendAccounts(mode)
		}
		return a.setup.pretend
	}
	return realAccounts()
}

func (a *App) Accounts() AccountState {
	a.setup.mu.Lock()
	defer a.setup.mu.Unlock()
	if !hasAccounts || a.source() == nil {
		return AccountState{}
	}
	sys := a.accounts()
	pretend, practice := sys.(*pretendMac)
	mode := ""
	if practice {
		mode = pretend.mode
	}
	me := sys.current()
	return AccountState{Available: me.User != "", Practice: practice, Mode: mode, Name: me.Name,
		Admin: sys.isAdmin(me.User), Others: otherAdmins(sys), All: allAccounts(sys), Session: sys.session(), Groups: sys.groups(me.User)}
}

func allAccounts(sys accountSystem) []Account {
	me := sys.current()
	all := []Account{{Name: me.Name, Admin: sys.isAdmin(me.User), You: true}}
	for _, p := range sys.people() {
		if p.User != me.User {
			all = append(all, Account{Name: p.Name, Admin: sys.isAdmin(p.User)})
		}
	}
	return all
}

// OpenAccounts opens the system's settings for accounts.
func (a *App) OpenAccounts() Result {
	if err := openAccounts(); err != nil {
		return Result{Message: err.Error()}
	}
	return Result{OK: true}
}

// StartLanguage is the language the installer was run in (--lang=sv), which the app
// starts in until the person chooses one. Empty when there is none.
func (a *App) StartLanguage() string { return startLanguage(os.Args[1:]) }

// Installation tells one installation from the next, so that the wizard comes once after
// each. Empty in development mode and for an installation without the note.
func (a *App) Installation() string {
	if a.pretend() {
		return ""
	}
	data, _ := os.ReadFile(service.DefaultPaths().Installation)
	return strings.TrimSpace(string(data))
}

func startLanguage(args []string) string {
	for _, arg := range args {
		if code, ok := strings.CutPrefix(arg, "--lang="); ok {
			for _, known := range locale.Languages {
				if code == known {
					return code
				}
			}
		}
	}
	return ""
}

func otherAdmins(sys accountSystem) []AdminAccount {
	others := []AdminAccount{}
	for _, x := range sys.admins() {
		if x.User != sys.current().User {
			others = append(others, x)
		}
	}
	return others
}

// SuggestPassword is four groups of four, without the characters that look alike on
// paper: about 79 bits.
func (a *App) SuggestPassword() string {
	const letters = "abcdefghjkmnpqrstuvwxyz23456789"
	var b strings.Builder
	for i := 0; i < 16; i++ {
		if i > 0 && i%4 == 0 {
			b.WriteByte('-')
		}
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(letters))))
		if err != nil {
			return "" // the person writes one instead
		}
		b.WriteByte(letters[n.Int64()])
	}
	return b.String()
}

// goodPassword allows only what every keyboard and the login window can write.
func goodPassword(p string) bool {
	for _, r := range p {
		if r < ' ' || r > '~' {
			return false
		}
	}
	return len(p) >= 12 && strings.TrimSpace(p) == p
}

// GoodPassword says whether macOS can have the password, before the person writes it down.
func (a *App) GoodPassword(password string) Result {
	if !goodPassword(password) {
		return Result{Message: T("acc.err.password")}
	}
	return Result{OK: true}
}

// CopyPassword puts the password on the clipboard. The preview has no window to do it
// in and answers false.
func (a *App) CopyPassword(password string) bool {
	a.setup.mu.Lock()
	defer a.setup.mu.Unlock()
	if a.ctx == nil || wruntime.ClipboardSetText(a.ctx, password) != nil {
		return false
	}
	a.setup.copied = password
	return true
}

// ForgetPassword empties the clipboard if the password is still there.
func (a *App) ForgetPassword() {
	a.setup.mu.Lock()
	defer a.setup.mu.Unlock()
	if a.ctx == nil || a.setup.copied == "" {
		return
	}
	if now, err := wruntime.ClipboardGetText(a.ctx); err == nil && strings.TrimSpace(now) == a.setup.copied {
		_ = wruntime.ClipboardSetText(a.ctx, "")
	}
	a.setup.copied = ""
}

// ChangePassword gives another administrator a new password and checks that it works.
func (a *App) ChangePassword(admin, password string) Result {
	a.setup.mu.Lock()
	defer a.setup.mu.Unlock()
	if !hasAccounts || a.source() == nil {
		return Result{Message: T("acc.err.notReplaced")}
	}
	return changePassword(a.accounts(), admin, password)
}

func changePassword(sys accountSystem, admin, password string) Result {
	if !goodPassword(password) {
		return Result{Message: T("acc.err.password")}
	}
	if findAdmin(sys, admin) == nil {
		return Result{Message: T("acc.err.notReplaced")}
	}
	// As in createAdmin, the account says more than the answer.
	_ = sys.setPassword(admin, password)
	if !sys.passwordWorks(admin, password) {
		return Result{Message: T("acc.err.notReplaced")}
	}
	return Result{OK: true}
}

// findAdmin is another administrator than the person, or nil.
func findAdmin(sys accountSystem, user string) *AdminAccount {
	for _, x := range otherAdmins(sys) {
		if x.User == user {
			return &x
		}
	}
	return nil
}

// CreateAdmin creates an administrator and checks that its password works. It leaves
// the person's own account alone.
func (a *App) CreateAdmin(name, password string) AccountResult {
	a.setup.mu.Lock()
	defer a.setup.mu.Unlock()
	if !hasAccounts || a.source() == nil {
		return AccountResult{Message: T("acc.err.notCreated")}
	}
	return createAdmin(a.accounts(), name, password)
}

func createAdmin(sys accountSystem, name, password string) AccountResult {
	if !goodPassword(password) {
		return AccountResult{Message: T("acc.err.password")}
	}
	name = cleanName(name)
	user := freeUser(sys, name)
	// What macOS answers is not enough either way, so the account itself is looked at.
	_ = sys.create(user, name, password)
	if !sys.exists(user) {
		return AccountResult{Message: T("acc.err.notCreated")}
	}
	if !sys.isAdmin(user) || !sys.passwordWorks(user, password) {
		return AccountResult{Message: T("acc.err.check")}
	}
	return AccountResult{OK: true, Account: AdminAccount{User: user, Name: name}}
}

// tokenMissing reports that admin lacks the secure token the person's account has.
// Making that account standard would leave no administrator who can manage FileVault.
func tokenMissing(sys accountSystem, admin string) bool {
	return sys.hasToken(sys.current().User) && !sys.hasToken(admin)
}

// MakeStandard makes the person's own account standard, as the administrator admin.
func (a *App) MakeStandard(admin, password string) Result {
	a.setup.mu.Lock()
	defer a.setup.mu.Unlock()
	if !hasAccounts || a.source() == nil {
		return Result{Message: T("acc.err.failed", "why", "")}
	}
	if password == "" {
		return Result{Message: T("acc.err.wrong", "name", admin)}
	}
	return makeStandard(a.accounts(), admin, password, true)
}

// MakeStandardMyself does the same when the person says that somebody else keeps the
// password of admin. macOS asks for the person's own.
func (a *App) MakeStandardMyself(admin string) Result {
	a.setup.mu.Lock()
	defer a.setup.mu.Unlock()
	if !hasAccounts || a.source() == nil {
		return Result{Message: T("acc.err.failed", "why", "")}
	}
	return makeStandard(a.accounts(), admin, "", false)
}

// LogOut logs the person out, which makes every app follow the change.
func (a *App) LogOut() Result {
	a.setup.mu.Lock()
	defer a.setup.mu.Unlock()
	if !hasAccounts || a.source() == nil {
		return Result{Message: T("acc.logout.failed")}
	}
	sys := a.accounts()
	if err := sys.logOut(); err != nil {
		return Result{Message: T("acc.logout.failed")}
	}
	if _, practice := sys.(*pretendMac); practice {
		return Result{OK: true, Message: T("acc.logout.dev")}
	}
	return Result{OK: true}
}

func makeStandard(sys accountSystem, admin, password string, check bool) Result {
	me := sys.current().User
	if !sys.isAdmin(me) {
		return Result{OK: true}
	}
	other := findAdmin(sys, admin)
	if other == nil || check && !sys.passwordWorks(admin, password) {
		name := admin
		if other != nil {
			name = other.Name
		}
		return Result{Message: T("acc.err.wrong", "name", name)}
	}
	if tokenMissing(sys, admin) {
		return Result{Message: T("acc.err.token", "name", other.Name)}
	}
	left, err := sys.makeStandard(me, admin, password)
	if err != nil {
		return Result{Message: T("acc.err.failed", "why", err.Error())}
	}
	if sys.isAdmin(me) {
		return Result{Message: T("acc.err.still")}
	}
	return Result{OK: true, Message: left}
}

// cleanName is the name as macOS may have it: one line, and never read as an option.
func cleanName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(strings.TrimLeft(name, "- "))
	if name == "" || len([]rune(name)) > 60 {
		return T("acc.defaultName")
	}
	return name
}

// plainLetters keeps a name readable without its accents, since it is typed to recover.
var plainLetters = strings.NewReplacer("å", "a", "ä", "a", "á", "a", "à", "a", "â", "a", "ã", "a",
	"é", "e", "è", "e", "ê", "e", "ë", "e", "í", "i", "î", "i", "ï", "i", "ı", "i",
	"ö", "o", "ó", "o", "ô", "o", "õ", "o", "ø", "o", "ü", "u", "ú", "u", "û", "u",
	"ç", "c", "ğ", "g", "ñ", "n", "ş", "s", "ß", "ss", "æ", "ae")

// freeUser is an account name nobody has, made from the name.
func freeUser(sys accountSystem, name string) string {
	base := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, plainLetters.Replace(strings.ToLower(name)))
	if base == "" || base[0] <= '9' {
		base = "macadmin"
	}
	if len(base) > 20 {
		base = base[:20]
	}
	user := base
	for n := 2; sys.exists(user) || user == "admin" || user == "root"; n++ {
		user = base + big.NewInt(int64(n)).String()
	}
	return user
}

// pretendMac holds accounts in memory only, so whatever the wizard does stays here.
type pretendMac struct {
	mode, me string
	accounts map[string]*pretendAccount
	order    []string
}

type pretendAccount struct {
	name, password string
	admin, token   bool
}

// newPretendMac has one person, Alex, who is an administrator.
func newPretendMac() *pretendMac {
	m := &pretendMac{mode: "admin", me: "alex", accounts: map[string]*pretendAccount{}}
	m.add("alex", "Alex", true)
	return m
}

func (m *pretendMac) add(user, name string, admin bool) {
	m.accounts[user] = &pretendAccount{name: name, admin: admin, token: true}
	m.order = append(m.order, user)
}

// pretendAccounts is a Mac to try the wizard on. "real" starts from a copy of this
// Mac's accounts, which are only read. Administrators already there have an empty
// password.
func pretendAccounts(mode string) *pretendMac {
	m := newPretendMac()
	switch mode {
	case "real":
		if !hasAccounts {
			return m
		}
		sys := realAccounts()
		me := sys.current()
		if me.User == "" {
			return m
		}
		m = &pretendMac{me: me.User, accounts: map[string]*pretendAccount{}}
		m.add(me.User, me.Name, sys.isAdmin(me.User))
		for _, p := range sys.people() {
			if !m.exists(p.User) {
				m.add(p.User, p.Name, sys.isAdmin(p.User))
			}
		}
	case "standard":
		m.accounts["alex"].admin = false
		m.add("admin", "Admin", true)
	case "several":
		m.add("admin", "Admin", true)
		m.add("guest", "Guest", false)
	default:
		return m
	}
	m.mode = mode
	return m
}

// PretendAccounts starts the wizard over in development mode, with the accounts of mode
// and the padlock open until the first lock, as after a new installation. The lists stay.
func (a *App) PretendAccounts(mode string) {
	a.StopSimulating()
	a.setup.mu.Lock()
	defer a.setup.mu.Unlock()
	if _, ok := a.accounts().(*pretendMac); ok {
		a.setup.pretend = pretendAccounts(mode)
		_ = store.PretendInstalled(a.source())
	}
}

func (m *pretendMac) current() AdminAccount { return AdminAccount{m.me, m.accounts[m.me].name} }
func (m *pretendMac) exists(u string) bool  { return m.accounts[u] != nil }
func (m *pretendMac) isAdmin(u string) bool { return m.exists(u) && m.accounts[u].admin }
func (m *pretendMac) hasToken(u string) bool {
	return m.exists(u) && m.accounts[u].token
}
func (m *pretendMac) passwordWorks(u, p string) bool {
	return m.exists(u) && m.accounts[u].password == p
}
func (m *pretendMac) admins() []AdminAccount {
	var all []AdminAccount
	for _, u := range m.order {
		if m.accounts[u].admin {
			all = append(all, AdminAccount{u, m.accounts[u].name})
		}
	}
	return all
}
func (m *pretendMac) people() []AdminAccount {
	var all []AdminAccount
	for _, u := range m.order {
		all = append(all, AdminAccount{u, m.accounts[u].name})
	}
	return all
}
func (m *pretendMac) create(u, name, p string) error {
	m.accounts[u] = &pretendAccount{name: name, password: p, admin: true, token: true}
	m.order = append(m.order, u)
	return nil
}
func (m *pretendMac) makeStandard(u, _, _ string) (string, error) {
	m.accounts[u].admin = false
	return "", nil
}
func (m *pretendMac) groups(string) []string { return nil }
func (m *pretendMac) setPassword(u, p string) error {
	m.accounts[u].password = p
	return nil
}
func (m *pretendMac) session() string { return "pretend" }
func (m *pretendMac) logOut() error   { return nil }
