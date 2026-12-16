package main

// The terminal menu: arrow keys to move, enter to open, q to go back. Plain ANSI and
// stty, no libraries. Where raw mode is not available (Windows for now) it falls back
// to a numbered menu.

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"

	"extrablocker/core"
	"extrablocker/locale/lang"
	"extrablocker/protect"
	"extrablocker/store"
)

type ui struct {
	s       store.Store
	p       core.Policy
	restore func()
	flash   string
}

func runMenu(s store.Store, p core.Policy) error {
	u := &ui{s: s, p: p}
	restore, ok := makeRaw()
	if !ok {
		return u.lineMenu()
	}
	u.restore = restore
	fmt.Print("\x1b[?25l")
	defer func() {
		fmt.Print("\x1b[?25h\x1b[H\x1b[2J")
		u.restore()
	}()
	u.mainScreen()
	return nil
}

// Drawing and keys

func (u *ui) draw(lines []string) {
	var b strings.Builder
	b.WriteString("\x1b[H\x1b[2J")
	for _, l := range lines {
		b.WriteString(l)
		b.WriteString("\x1b[K\r\n")
	}
	fmt.Print(b.String())
}

func (u *ui) key() string {
	buf := make([]byte, 1)
	if n, err := os.Stdin.Read(buf); err != nil || n == 0 {
		return "quit"
	}
	switch buf[0] {
	case 3:
		return "quit"
	case 13, 10:
		return "enter"
	case 127, 8:
		return "back"
	case 27:
		if _, err := os.Stdin.Read(buf); err != nil || buf[0] != '[' {
			return "back"
		}
		os.Stdin.Read(buf)
		switch buf[0] {
		case 'A':
			return "up"
		case 'B':
			return "down"
		case 'C':
			return "enter"
		case 'D':
			return "back"
		case '5':
			os.Stdin.Read(buf)
			return "pgup"
		case '6':
			os.Stdin.Read(buf)
			return "pgdn"
		}
		return ""
	}
	switch c := string(buf[:1]); c {
	case "q", "Q":
		return "back"
	case "k":
		return "up"
	case "j":
		return "down"
	default:
		return c
	}
}

// prompt reads a line in normal terminal mode. An empty line or q cancels, as q goes
// back everywhere else in the menu, and gives "". So does a line with Esc in it.
func (u *ui) prompt(label string) string {
	u.restore()
	fmt.Print("\x1b[?25h\r\n" + dim(" "+T("cli.prompt.cancel")) + "\r\n" + label + " ")
	var line []byte
	buf := make([]byte, 1)
	for {
		if n, err := os.Stdin.Read(buf); err != nil || n == 0 || buf[0] == '\n' {
			break
		}
		line = append(line, buf[0])
	}
	u.restore, _ = makeRaw()
	fmt.Print("\x1b[?25l")
	text := strings.TrimSpace(string(line))
	if strings.EqualFold(text, "q") || strings.ContainsRune(text, '\x1b') {
		return ""
	}
	return text
}

func (u *ui) header() []string {
	st := u.s.Status()
	lock := dim(T("cli.lockedWord"))
	if ok, _ := u.s.Unlocked(); ok {
		lock = amber(T("cli.unlockedWord"))
	}
	mode := ""
	if st.Mode == store.ModePractice {
		mode = dim("  " + T("cli.practiceMode"))
	}
	m := now()
	lists := ordinary(u.p)
	active := 0
	for _, l := range lists {
		if blocks(l, m) {
			active++
		}
	}
	dot := green("●")
	if !st.Protecting {
		dot = amber("●")
	}
	return []string{
		" " + bold("Extra Blocker") + mode + "   " + lock,
		" " + dot + " " + T("cli.activeLists", "active", active, "n", len(lists), "time", timeLabel(m)),
		"",
	}
}

// menu shows items and returns the chosen index and the key that ended it.
func (u *ui) menu(info []string, items []string, sel int, hint string, keys string) (int, string) {
	for {
		_, rows := termSize()
		head := append(u.header(), info...)
		if len(info) > 0 {
			head = append(head, "")
		}
		room := max(3, rows-len(head)-4)
		top := 0
		if sel >= room {
			top = sel - room + 1
		}
		lines := head
		for i := top; i < len(items) && i < top+room; i++ {
			if i == sel {
				lines = append(lines, paint("7", " › "+items[i]+" "))
			} else {
				lines = append(lines, "   "+items[i])
			}
		}
		if len(items) == 0 {
			lines = append(lines, dim("   "+T("cli.empty")))
		}
		lines = append(lines, "")
		if u.flash != "" {
			lines = append(lines, " "+u.flash)
			u.flash = ""
		} else {
			lines = append(lines, "")
		}
		lines = append(lines, dim(" "+hint))
		u.draw(lines)
		k := u.key()
		switch k {
		case "up":
			if sel > 0 {
				sel--
			}
		case "down":
			if sel < len(items)-1 {
				sel++
			}
		case "pgup":
			sel = max(0, sel-room)
		case "pgdn":
			sel = min(max(0, len(items)-1), sel+room)
		case "enter", "back", "quit":
			return sel, k
		default:
			if k != "" && strings.Contains(keys, k) {
				return sel, k
			}
		}
	}
}

func (u *ui) commit(next core.Policy, ok string) {
	saved, err := save(u.s, u.p, next)
	var locked *lockedError
	switch {
	case errors.As(err, &locked):
		hint := T("cli.tui.unlockHint")
		if _, isService := u.s.(*store.Service); isService {
			hint = T("cli.tui.unlockHintService")
		}
		reason := ""
		if len(locked.reasons) > 0 {
			reason = locked.reasons[0] + ". "
		}
		u.flash = red(T("cli.locked")) + " " + reason + hint
	case err != nil:
		u.flash = red(T("cli.error")) + " " + err.Error()
	default:
		u.p = saved
		u.flash = green(ok)
	}
}

// Screens

func (u *ui) mainScreen() {
	sel := 0
	for {
		lockItem := T("lock.unlock")
		if ok, _ := u.s.Unlocked(); ok {
			lockItem = T("cli.menu.lock")
		}
		items := []string{T("cli.menu.lists"), T("cli.menu.why"), T("cli.dns.title"), T("cli.menu.edit"), lockItem, T("cli.menu.quit")}
		i, k := u.menu(nil, items, sel, T("cli.hint.main"), "")
		sel = i
		if k == "back" || k == "quit" {
			return
		}
		switch i {
		case 0:
			u.listsScreen()
		case 1:
			u.whyScreen()
		case 2:
			u.dnsScreen()
		case 3:
			u.editScreen()
		case 4:
			u.toggleLock()
		case 5:
			return
		}
	}
}

func (u *ui) listsScreen() {
	sel := 0
	for {
		lists := ordinary(u.p)
		nameW := 0
		for _, l := range lists {
			nameW = max(nameW, lang.Width(listName(l.Name)))
		}
		var items []string
		m := now()
		for _, l := range lists {
			state := green(T("cli.open"))
			if blocks(l, m) {
				state = red(T("cli.blocking"))
			}
			items = append(items, pad(listName(l.Name), nameW)+"   "+state)
		}
		items = append(items, dim("+ "+T("list.new")))
		i, k := u.menu([]string{bold(" " + T("cli.menu.lists"))}, items, sel, T("cli.hint.back"), "")
		sel = i
		if k != "enter" {
			return
		}
		if i == len(lists) {
			if name := u.prompt(T("cli.prompt.newList")); name != "" {
				next := u.p.Clone()
				next.Lists = append(next.Lists, core.NewList(next.NewListID(), name, core.PaletteColor(len(next.Lists))))
				u.commit(next, T("msg.listCreated", "name", name))
			}
			continue
		}
		u.listScreen(lists[i].ID)
	}
}

func (u *ui) listScreen(id string) {
	sel := 0
	for {
		l := u.p.Find(id)
		if l == nil {
			return
		}
		m := now()
		info := []string{" " + bold(listName(l.Name)) + "  " + statusLine(*l, m), ""}
		for _, line := range strings.Split(weekBar(*l, m), "\n") {
			info = append(info, " "+line)
		}
		items := []string{
			T("cli.menu.schedule"),
			T("cli.menu.blocks", "n", len(l.Blocks)),
			T("cli.menu.exceptions", "n", len(l.Exceptions)),
			T("cli.menu.apps", "n", len(l.Apps)),
			T("cli.menu.addBlock"),
			T("cli.menu.addException"),
			T("list.rename"),
			T("list.delete"),
		}
		i, k := u.menu(info, items, sel, T("cli.hint.back"), "")
		sel = i
		if k != "enter" {
			return
		}
		switch i {
		case 0:
			u.scheduleScreen(id)
		case 1:
			u.rulesScreen(id, false)
		case 2:
			u.rulesScreen(id, true)
		case 3:
			u.appsScreen(id)
		case 4:
			u.addRule(id, false)
		case 5:
			u.addRule(id, true)
		case 6:
			if name := u.prompt(T("cli.prompt.rename")); name != "" {
				next := u.p.Clone()
				next.Find(id).Name = name
				u.commit(next, T("msg.listRenamed", "name", name))
			}
		case 7:
			if answer := strings.ToLower(u.prompt(T("cli.prompt.delete", "name", listName(l.Name), "word", T("cli.deleteWord")))); answer == strings.ToLower(T("cli.deleteWord")) || answer == "yes" {
				next := u.p.Clone()
				kept := next.Lists[:0]
				for _, x := range next.Lists {
					if x.ID != id {
						kept = append(kept, x)
					}
				}
				next.Lists = kept
				u.commit(next, T("msg.listDeleted"))
				if u.p.Find(id) == nil {
					return
				}
			}
		}
	}
}

// scheduleScreen shows a list's times with the week above them. Times are written as
// in the text file. Every change to a schedule needs the padlock, longer ones too,
// since a list that blocks everything must not grow into the working day.
func (u *ui) scheduleScreen(id string) {
	sel := 0
	for {
		l := u.p.Find(id)
		if l == nil {
			return
		}
		m := now()
		info := []string{" " + bold(listName(l.Name)) + "  " + T("cli.schedule"), ""}
		for _, line := range strings.Split(weekBar(*l, m), "\n") {
			info = append(info, " "+line)
		}
		info = append(info, "", dim(" "+T("cli.sched.help", "example", exampleTime(), "night", exampleNight())),
			dim(" "+T("cli.sched.overnight")))
		var items []string
		for _, s := range l.Schedule {
			item := periodLine(s)
			if s.Overnight() {
				item += dim("  " + T("cli.sched.nextDay"))
			}
			items = append(items, item)
		}
		items = append(items, dim("+ "+T("sched.addTime")+"…"))
		sel = min(sel, len(items)-1)
		i, k := u.menu(info, items, sel, T("cli.hint.schedule"), "ad")
		sel = i
		switch {
		case k == "back" || k == "quit":
			return
		case k == "a" || (k == "enter" && i == len(l.Schedule)):
			u.editPeriod(id, -1)
		case k == "enter":
			u.editPeriod(id, i)
		case k == "d" && i < len(l.Schedule):
			text := periodLine(l.Schedule[i])
			next := u.p.Clone()
			nl := next.Find(id)
			nl.Schedule = append(nl.Schedule[:i], nl.Schedule[i+1:]...)
			u.commit(next, T("cli.sched.removed", "time", text))
		}
	}
}

// editPeriod asks for a time and puts it in place of period i, or adds it when i is -1.
// An empty answer changes nothing.
func (u *ui) editPeriod(id string, i int) {
	label := T("cli.prompt.newTime", "example", exampleTime())
	if i >= 0 {
		label = T("cli.prompt.changeTime", "time", periodLine(u.p.Find(id).Schedule[i]))
	}
	input := u.prompt(label)
	if input == "" {
		return
	}
	p, problem := core.ParsePeriod(input)
	if problem != "" {
		u.flash = red(T("cli.error")) + " " + T("cli.sched.badLine", "example", exampleTime())
		return
	}
	next := u.p.Clone()
	nl := next.Find(id)
	if i >= 0 {
		p.ID = nl.Schedule[i].ID
		nl.Schedule[i] = p
	} else {
		nl.Schedule = append(nl.Schedule, p)
	}
	u.commit(next, T("cli.sched.saved", "time", periodLine(p)))
}

// exampleTime and exampleNight are times to show, written the way they are typed.
func exampleTime() string { return periodLine(core.NewPeriod([]int{1, 2, 3, 4, 5}, 9*60, 17*60)) }
func exampleNight() string {
	return periodLine(core.NewPeriod([]int{0, 1, 2, 3, 4, 5, 6}, 21*60+30, 5*60+30))
}

func (u *ui) addRule(id string, exception bool) {
	label := T("cli.prompt.block")
	if exception {
		label = T("cli.prompt.except")
	}
	input := u.prompt(label)
	if input == "" {
		return
	}
	r, rerr := core.ParseUserInput(input)
	if rerr != nil {
		u.flash = red(texts().RuleError(rerr))
		return
	}
	next := u.p.Clone()
	l := next.Find(id)
	target := &l.Blocks
	if exception {
		target = &l.Exceptions
	}
	for _, x := range *target {
		if x == r.Text {
			u.flash = T("msg.exists", "name", core.Display(r.Text))
			return
		}
	}
	*target = append([]string{r.Text}, *target...)
	if exception {
		u.commit(next, T("msg.exceptionAdded", "rule", core.Display(r.Text)))
	} else {
		u.commit(next, T("msg.ruleAdded", "rule", core.Display(r.Text)))
	}
}

func (u *ui) rulesScreen(id string, exception bool) {
	sel, filter := 0, ""
	for {
		l := u.p.Find(id)
		if l == nil {
			return
		}
		rules := l.Blocks
		title := T("cli.blocks")
		if exception {
			rules, title = l.Exceptions, T("cli.exceptions")
		}
		var shown []string
		for _, r := range rules {
			if filter == "" || strings.Contains(core.Display(r), filter) {
				shown = append(shown, r)
			}
		}
		items := make([]string, len(shown))
		for i, r := range shown {
			items[i] = core.Display(r)
			if r == "*" {
				items[i] += dim("  " + T("cli.rule.everything"))
			} else if core.IsBroad(r) {
				items[i] += dim("  " + T("cli.rule.wholeTld"))
			}
		}
		head := fmt.Sprintf(" %s  %s (%d)", bold(listName(l.Name)), title, len(rules))
		if filter != "" {
			head += dim("  " + T("cli.search", "text", filter))
		}
		sel = min(sel, max(0, len(items)-1))
		i, k := u.menu([]string{head}, items, sel, T("cli.hint.rules"), "ad/")
		sel = i
		switch k {
		case "back", "quit":
			return
		case "/":
			filter = strings.ToLower(u.prompt(T("cli.prompt.search")))
			sel = 0
		case "a":
			u.addRule(id, exception)
		case "d":
			if len(shown) == 0 {
				continue
			}
			r := shown[i]
			next := u.p.Clone()
			nl := next.Find(id)
			target := &nl.Blocks
			if exception {
				target = &nl.Exceptions
			}
			for j, x := range *target {
				if x == r {
					*target = append((*target)[:j], (*target)[j+1:]...)
					break
				}
			}
			u.commit(next, T("msg.ruleRemoved", "rule", core.Display(r)))
		}
	}
}

func (u *ui) appsScreen(id string) {
	sel := 0
	for {
		l := u.p.Find(id)
		if l == nil {
			return
		}
		var items []string
		for _, a := range l.Apps {
			detail := T("cli.apps.team", "team", a.TeamID)
			if !a.Robust() {
				detail = string(a.Kind)
			}
			items = append(items, a.Name+dim("  "+detail))
		}
		i, k := u.menu([]string{fmt.Sprintf(" %s  %s (%d)", bold(listName(l.Name)), T("cli.apps"), len(l.Apps)),
			dim(" " + T("cli.apps.help"))}, items, sel, T("cli.hint.apps"), "d")
		sel = i
		if k == "back" || k == "quit" {
			return
		}
		if k == "d" && len(l.Apps) > 0 {
			next := u.p.Clone()
			nl := next.Find(id)
			name := nl.Apps[i].Name
			nl.Apps = append(nl.Apps[:i], nl.Apps[i+1:]...)
			u.commit(next, T("cli.apps.unblocked", "name", name))
		}
	}
}

func (u *ui) whyScreen() {
	input := u.prompt(T("cli.prompt.address"))
	if input == "" {
		return
	}
	host, ok := core.NormalizeHost(input)
	lines := u.header()
	if !ok {
		lines = append(lines, " "+T("why.notDomain"))
	} else {
		for _, line := range decision(host, u.p) {
			lines = append(lines, " "+line)
		}
	}
	lines = append(lines, "", dim(" "+T("cli.hint.anyKey")))
	u.draw(lines)
	u.key()
}

func (u *ui) dnsScreen() {
	sel := 0
	for {
		info := []string{bold(" " + T("cli.dns.title")), dim(" " + T("cli.dns.sub")), ""}
		dns := core.FindDNSList(&u.p)
		if dns != nil && len(dns.Blocks) > 0 {
			info = append(info, " "+green("✓")+" "+T("dns.known")+"  "+dim(T("dns.services", "n", len(dns.Blocks))))
		} else {
			info = append(info, " "+amber("!")+" "+T("dns.known")+"  "+dim(T("dns.noList")))
		}
		for _, c := range texts().Checks() {
			mark := amber("○")
			if c.State == "on" {
				mark = green("✓")
			}
			info = append(info, " "+mark+" "+c.Title+"  "+dim(c.Detail))
		}
		items := []string{T("cli.dns.services"), T("cli.dns.plan")}
		if dns == nil {
			items[0] = T("cli.dns.addList")
		}
		i, k := u.menu(info, items, sel, T("cli.hint.back"), "")
		sel = i
		if k != "enter" {
			return
		}
		switch {
		case i == 0 && dns == nil:
			u.commit(core.EnsureDNSList(u.p), T("cli.dns.added"))
		case i == 0:
			u.rulesScreen(dns.ID, false)
		case i == 1:
			plans, _ := protect.Plans(runtime.GOOS, protect.DefaultOptions())
			var text []string
			for _, p := range plans {
				text = append(text, strings.Split(p.Text(), "\n")...)
				text = append(text, "")
			}
			u.pager(T("cli.dns.planTitle"), text)
		}
	}
}

func (u *ui) pager(title string, text []string) {
	top := 0
	for {
		_, rows := termSize()
		room := max(3, rows-4)
		lines := []string{" " + bold(title), ""}
		for i := top; i < len(text) && i < top+room; i++ {
			lines = append(lines, " "+text[i])
		}
		lines = append(lines, dim(" "+T("cli.hint.pager")))
		u.draw(lines)
		switch u.key() {
		case "up":
			top = max(0, top-1)
		case "down":
			top = min(max(0, len(text)-room), top+1)
		case "pgup":
			top = max(0, top-room)
		case "pgdn":
			top = min(max(0, len(text)-room), top+room)
		case "back", "quit", "enter":
			return
		}
	}
}

func (u *ui) editScreen() {
	u.restore()
	fmt.Print("\x1b[?25h\x1b[H\x1b[2J")
	if err := editText(u.s, u.p); err != nil {
		fmt.Println(red(T("cli.error")) + " " + err.Error())
	}
	if p, err := u.s.Load(); err == nil {
		u.p = p
	}
	fmt.Print("\n" + T("cli.tui.backToMenu"))
	buf := make([]byte, 1)
	for {
		if n, err := os.Stdin.Read(buf); err != nil || n == 0 || buf[0] == '\n' {
			break
		}
	}
	u.restore, _ = makeRaw()
	fmt.Print("\x1b[?25l")
}

func (u *ui) toggleLock() {
	if ok, _ := u.s.Unlocked(); ok {
		_ = u.s.Lock()
		u.flash = green(T("cli.lockedNow"))
		return
	}
	if err := u.s.Unlock(); err != nil {
		u.flash = amber(err.Error())
		return
	}
	u.flash = amber(T("cli.unlocked")) + " " + dim(T("cli.unlocked.tui"))
}

// lineMenu is the fallback without raw mode: a numbered menu.
func (u *ui) lineMenu() error {
	for {
		fmt.Println()
		for _, l := range u.header() {
			fmt.Println(l)
		}
		for i, item := range []string{T("cli.menu.lists"), T("cli.menu.why"), T("cli.dns.title"), T("cli.menu.edit"), T("cli.menu.quit")} {
			fmt.Printf("  %d. %s\n", i+1, item)
		}
		switch ask(T("cli.ask.choose") + " ") {
		case "1":
			_ = cmdLists(u.p)
		case "2":
			if host, ok := core.NormalizeHost(ask(T("cli.prompt.address") + " ")); ok {
				fmt.Println(strings.Join(decision(host, u.p), "\n"))
			}
		case "3":
			printProtection(u.p)
		case "4":
			if err := editText(u.s, u.p); err != nil {
				fmt.Println(red(T("cli.error")) + " " + err.Error())
			}
			if p, err := u.s.Load(); err == nil {
				u.p = p
			}
		default:
			return nil
		}
	}
}
