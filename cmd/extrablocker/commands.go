package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"extrablocker/admin"
	"extrablocker/core"
	"extrablocker/locale/lang"
	"extrablocker/protect"
	"extrablocker/store"
)

func cmdStatus(s store.Store, p core.Policy) error {
	m := now()
	st := s.Status()
	fmt.Printf("%s  %s\n\n", bold("Extra Blocker"), dim(s.Where()))
	switch {
	case st.Mode == store.ModeTrial:
		fmt.Println("  " + amber("●") + " " + T("cli.status.trial") + "  " + dim(texts().StatusDetail(st)))
	case st.Protecting:
		fmt.Println("  " + green("●") + " " + T("cli.status.protecting") + "  " + dim(texts().StatusDetail(st)))
	default:
		fmt.Println("  " + amber("●") + " " + T("cli.status.notFully") + "  " + dim(texts().StatusDetail(st)))
	}
	for _, problem := range st.Problems {
		fmt.Println("  " + red("!") + " " + problem)
	}
	if st.Engine != "" {
		fmt.Println("  " + T("cli.status.queries", "queries", groupDigits(st.Queries), "blocked", groupDigits(st.Blocked)))
	}
	lists := ordinary(p)
	active := 0
	for _, l := range lists {
		if blocks(l, m) {
			active++
		}
	}
	fmt.Println("  " + T("cli.activeLists", "active", active, "n", len(lists), "time", timeLabel(m)))
	if ok, until := s.Unlocked(); ok {
		switch {
		case until.IsZero() && admin.Is():
			fmt.Println("  " + amber(T("cli.unlockedWord")) + " " + T("cli.status.asAdmin"))
		case until.IsZero():
			fmt.Println("  " + amber(T("cli.unlockedWord")) + " " + T("cli.status.setup"))
		default:
			fmt.Println("  " + amber(T("cli.unlockedWord")) + " " + T("cli.status.until", "time", until.Format("15:04")))
		}
	} else {
		fmt.Println("  " + T("msg.locked.again"))
	}
	fmt.Println()
	printProtection(p)
	return nil
}

func printProtection(p core.Policy) {
	fmt.Println(bold(T("cli.dns.title")))
	if l := core.FindDNSList(&p); l != nil && core.IsActive(*l, now()) && len(l.Blocks) > 0 {
		fmt.Printf("  %s %s  %s\n", green("✓"), T("dns.known"), dim(T("dns.services", "n", len(l.Blocks))))
	} else {
		fmt.Printf("  %s %s  %s\n", amber("!"), T("dns.known"), dim(T("cli.dns.notActive")))
	}
	for _, c := range texts().Checks() {
		mark := amber("○")
		if c.State == "on" {
			mark = green("✓")
		}
		fmt.Printf("  %s %s  %s\n", mark, c.Title, dim(c.Detail))
	}
}

func cmdLists(p core.Policy) error {
	m := now()
	nameW, stateW := 0, max(lang.Width(T("cli.open")), lang.Width(T("cli.blocking")))
	for _, l := range ordinary(p) {
		nameW = max(nameW, lang.Width(listName(l.Name)))
	}
	for _, l := range ordinary(p) {
		state := green(pad(T("cli.open"), stateW))
		if blocks(l, m) {
			state = red(pad(T("cli.blocking"), stateW))
		}
		counts := join([]string{T("cli.count.domains", "n", len(l.Blocks)), T("cli.count.exceptions", "n", len(l.Exceptions)), T("cli.count.apps", "n", len(l.Apps))})
		fmt.Printf("  %s  %s  %s\n", pad(listName(l.Name), nameW), state, dim(counts))
	}
	if l := core.FindDNSList(&p); l != nil {
		fmt.Printf("\n  %s\n", dim(T("cli.lists.dns", "list", T("list.dns"), "n", len(l.Blocks))))
	}
	return nil
}

func cmdShow(p core.Policy, a args) error {
	name := strings.Join(a.pos[1:], " ")
	if name == "" {
		name = a.flags["list"]
	}
	l, err := findList(&p, name)
	if err != nil {
		return err
	}
	m := now()
	fmt.Printf("%s  %s\n\n", bold(listName(l.Name)), statusLine(*l, m))
	fmt.Println(bold(T("cli.schedule")))
	if len(l.Schedule) == 0 {
		fmt.Println("  " + T("sched.empty"))
	}
	for _, s := range l.Schedule {
		fmt.Println("  " + describe(s))
	}
	fmt.Println(weekBar(*l, m))
	section := func(title string, items []string) {
		fmt.Printf("\n%s (%d)\n", bold(title), len(items))
		shown := items
		if !a.bools["all"] && len(items) > 15 {
			shown = items[:15]
		}
		for _, r := range shown {
			fmt.Println("  " + core.Display(r))
		}
		if len(shown) < len(items) {
			fmt.Println(dim("  " + T("cli.show.more", "n", len(items)-len(shown))))
		}
	}
	section(T("cli.blocks"), l.Blocks)
	section(T("cli.exceptions"), l.Exceptions)
	var apps []string
	for _, ap := range l.Apps {
		apps = append(apps, ap.Name)
	}
	section(T("cli.apps"), apps)
	if len(l.ColdTurkeyOnly) > 0 {
		fmt.Println(dim("\n" + T("cli.show.ctOnly", "n", len(l.ColdTurkeyOnly))))
	}
	return nil
}

// weekBar draws the week as half hours: one row per day, Monday first. A blocked half
// hour is ▇, a little lower than a full block, so every day is its own stripe with
// air above it, also in terminals without line spacing.
func weekBar(l core.List, m int) string {
	c := core.CoverageOf(l.Schedule)
	labelW := 0
	for d := 0; d < 7; d++ {
		labelW = max(labelW, lang.Width(dayName(d)))
	}
	var b strings.Builder
	b.WriteString(dim(strings.Repeat(" ", labelW+5)+"00          06          12          18          24") + "\n")
	for _, d := range core.WeekOrder {
		b.WriteString("  " + pad(dayName(d), labelW) + "   ")
		for h := 0; h < 48; h++ {
			minute := d*1440 + h*30
			cell := dim(".")
			if c[minute] {
				cell = red("▇")
			}
			if d == m/1440 && h == (m%1440)/30 {
				cell = bold("▲")
			}
			b.WriteString(cell)
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func cmdWhy(p core.Policy, a args) error {
	host, ok := core.NormalizeHost(a.arg(1))
	if !ok {
		return errors.New(T("cli.err.whyAddress"))
	}
	fmt.Println(strings.Join(decision(host, p), "\n"))
	return nil
}

// chooseList is the list named by --list, the only list, or the one the person picks
// after question.
func chooseList(p *core.Policy, a args, question string) (*core.List, error) {
	if name := a.flags["list"]; name != "" {
		return findList(p, name)
	}
	lists := ordinary(*p)
	if len(lists) == 1 {
		return p.Find(lists[0].ID), nil
	}
	if !isTerminal() {
		return nil, errors.New(T("cli.err.whichList"))
	}
	fmt.Println(question)
	for i, l := range lists {
		fmt.Printf("  %d. %s\n", i+1, listName(l.Name))
	}
	answer := ask(T("cli.ask.number") + " ")
	var n int
	if _, err := fmt.Sscanf(answer, "%d", &n); err != nil || n < 1 || n > len(lists) {
		return nil, errors.New(T("cli.cancelled"))
	}
	return p.Find(lists[n-1].ID), nil
}

func cmdAddRule(s store.Store, p core.Policy, a args, exception bool) error {
	r, rerr := core.ParseUserInput(a.arg(1))
	if rerr != nil {
		return errors.New(texts().RuleError(rerr))
	}
	next := p.Clone()
	question := T("cli.ask.block", "rule", core.Display(r.Text))
	if exception {
		question = T("cli.ask.except", "rule", core.Display(r.Text))
	}
	l, err := chooseList(&next, a, question)
	if err != nil {
		return err
	}
	target := &l.Blocks
	if exception {
		target = &l.Exceptions
	}
	for _, x := range *target {
		if x == r.Text {
			fmt.Println(T("cli.add.exists", "rule", core.Display(r.Text), "list", listName(l.Name)))
			return nil
		}
	}
	*target = append([]string{r.Text}, *target...)
	if _, err := save(s, p, next); err != nil {
		return err
	}
	if exception {
		fmt.Println(green(T("cli.add.exception", "rule", core.Display(r.Text), "list", listName(l.Name))))
	} else {
		fmt.Println(green(T("cli.add.blocked", "rule", core.Display(r.Text), "list", listName(l.Name))))
	}
	if note := ruleNote(r); note != "" {
		fmt.Println(dim("  " + note))
	}
	return nil
}

func cmdRemove(s store.Store, p core.Policy, a args) error {
	r, rerr := core.Parse(a.arg(1))
	if rerr != nil {
		return errors.New(texts().RuleError(rerr))
	}
	next := p.Clone()
	l, err := chooseList(&next, a, T("cli.ask.change", "rule", core.Display(r.Text)))
	if err != nil {
		return err
	}
	removeFrom := func(list *[]string) bool {
		for i, x := range *list {
			if x == r.Text {
				*list = append((*list)[:i], (*list)[i+1:]...)
				return true
			}
		}
		return false
	}
	done := "cli.remove.block"
	switch {
	case a.bools["exception"]:
		if !removeFrom(&l.Exceptions) {
			return errors.New(T("cli.remove.notException", "rule", core.Display(r.Text), "list", listName(l.Name)))
		}
		done = "cli.remove.exception"
	case removeFrom(&l.Blocks):
	case removeFrom(&l.Exceptions):
		done = "cli.remove.exception"
	default:
		return errors.New(T("cli.remove.notFound", "rule", core.Display(r.Text), "list", listName(l.Name)))
	}
	if _, err := save(s, p, next); err != nil {
		return err
	}
	fmt.Println(green(T(done, "rule", core.Display(r.Text), "list", listName(l.Name))))
	return nil
}

func cmdNew(s store.Store, p core.Policy, a args) error {
	name := strings.TrimSpace(strings.Join(a.pos[1:], " "))
	if name == "" {
		return errors.New(T("cli.err.newName"))
	}
	next := p.Clone()
	next.Lists = append(next.Lists, core.NewList(next.NewListID(), name, core.PaletteColor(len(next.Lists))))
	if _, err := save(s, p, next); err != nil {
		return err
	}
	fmt.Println(green(T("msg.listCreated", "name", name)) + " " + dim(T("cli.new.help", "name", name)))
	return nil
}

func cmdRename(s store.Store, p core.Policy, a args) error {
	if len(a.pos) < 3 {
		return errors.New(T("cli.err.rename"))
	}
	next := p.Clone()
	l, err := findList(&next, a.pos[1])
	if err != nil {
		return err
	}
	old := listName(l.Name)
	l.Name = strings.Join(a.pos[2:], " ")
	if _, err := save(s, p, next); err != nil {
		return err
	}
	fmt.Println(green(T("cli.rename.done", "old", old, "name", l.Name)))
	return nil
}

func cmdDelete(s store.Store, p core.Policy, a args) error {
	next := p.Clone()
	l, err := findList(&next, strings.Join(a.pos[1:], " "))
	if err != nil {
		return err
	}
	name := listName(l.Name)
	if !a.bools["yes"] && isTerminal() && !confirm(T("cli.delete.confirm", "name", name)) {
		return errors.New(T("cli.cancelled"))
	}
	id := l.ID
	kept := next.Lists[:0]
	for _, x := range next.Lists {
		if x.ID != id {
			kept = append(kept, x)
		}
	}
	next.Lists = kept
	if _, err := save(s, p, next); err != nil {
		return err
	}
	fmt.Println(green(T("cli.delete.done", "name", name)))
	return nil
}

func cmdImport(s store.Store, p core.Policy, a args) error {
	path := a.arg(1)
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	imported, report, err := core.ImportColdTurkey(data)
	if err != nil {
		return err
	}
	// Cold Turkey has no DNS services list. Keep the current one.
	if dns := core.FindDNSList(&p); dns != nil {
		kept := *dns
		kept.ID = imported.NewListID()
		imported.Lists = append(imported.Lists, kept)
	}
	for _, l := range report.Lists {
		fmt.Println("  " + T("cli.import.list", "name", l.Name, "blocks", l.Blocks, "exceptions", l.Exceptions, "ctOnly", l.ColdTurkeyOnly))
	}
	for _, sk := range report.Skipped {
		fmt.Println(dim("  " + T("cli.import.skipped", "what", sk)))
	}
	if !a.bools["yes"] && isTerminal() && !confirm(T("cli.import.confirm")) {
		return errors.New(T("cli.cancelled"))
	}
	if _, err := save(s, p, imported); err != nil {
		return err
	}
	fmt.Println(green(T("cli.import.done")))
	return nil
}

func cmdDemo(a args) error {
	path := store.DemoPath()
	if _, err := os.Stat(path); err == nil && !a.bools["yes"] {
		if !isTerminal() || !confirm(T("cli.demo.exists", "path", path)) {
			fmt.Println(T("cli.demo.kept"))
			return nil
		}
	}
	source := a.flags["from"]
	if source == "" {
		source = findDemoSource()
	}
	var p core.Policy
	if source != "" {
		data, err := os.ReadFile(source)
		if err != nil {
			return err
		}
		imported, _, err := core.ImportColdTurkey(data)
		if err != nil {
			return err
		}
		p = imported
		fmt.Println(T("cli.demo.from", "path", source))
	} else {
		// The list a new installation starts with.
		p = core.Policy{Version: 1, Lists: []core.List{core.DefaultList("list-1")}}
		fmt.Println(T("cli.demo.example"))
	}
	p = core.EnsureDNSList(p)
	f := &store.File{Path: path}
	if err := f.Save(p); err != nil {
		return err
	}
	_ = f.Lock()
	fmt.Println(green(T("cli.done")) + " " + dim(path))
	fmt.Println(T("cli.demo.try"))
	return nil
}

func cmdProtect(a args) error {
	switch a.arg(1) {
	case "", "status":
		var p core.Policy
		if s, err := openStore(a); err == nil {
			p, _ = s.Load()
		}
		printProtection(p)
		fmt.Println(dim("\n" + T("cli.protect.seePlan")))
		return nil
	case "plan":
		goos := a.flags["os"]
		if goos == "" {
			goos = runtime.GOOS
		}
		plans, err := protect.Plans(goos, protect.DefaultOptions())
		if err != nil {
			return err
		}
		if dir := a.flags["write"]; dir != "" {
			for _, p := range plans {
				files, err := protect.WriteFiles(p, dir)
				if err != nil {
					return err
				}
				for _, f := range files {
					fmt.Println("  " + f)
				}
			}
			fmt.Println(green(T("cli.protect.written")) + " " + dim(T("cli.nothingChanged")))
			return nil
		}
		for i, p := range plans {
			if i > 0 {
				fmt.Println(strings.Repeat("─", 60))
			}
			fmt.Print(p.Text())
		}
		return nil
	case "apply":
		plans, err := protect.Plans(runtime.GOOS, protect.DefaultOptions())
		if err != nil {
			return err
		}
		for _, p := range plans {
			if p.Key == "firewall" && !a.bools["firewall"] {
				continue
			}
			fmt.Println(bold(p.Title))
			// On a Mac the firewall is checked before and after it is loaded, and
			// taken away again if DNS stops working.
			if p.Key == "firewall" && runtime.GOOS == "darwin" {
				if err := protect.InstallFirewall(os.Stdout); err != nil {
					return err
				}
				fmt.Println(green("  " + T("cli.done")))
				continue
			}
			if err := protect.Apply(p); err != nil {
				return err
			}
			for _, st := range p.Steps {
				if st.Manual != "" {
					fmt.Println("  " + amber(st.Manual))
				}
			}
			fmt.Println(green("  " + T("cli.done")))
		}
		return nil
	case "try":
		switch a.arg(2) {
		case "firewall":
			minutes := protect.TryDefaultMinutes
			if v, ok := a.flags["minutes"]; ok || a.bools["minutes"] {
				n, err := strconv.Atoi(v)
				if err != nil {
					return errors.New(T("cli.err.minutes"))
				}
				minutes = n
			}
			return tryFirewall(minutes)
		case "end":
			return protect.EndFirewallTry(os.Stdout)
		}
		return errors.New(T("cli.err.try"))
	}
	return errors.New(T("cli.err.unknownCommand", "command", "protect "+a.arg(1)))
}

// tryFirewall runs a trial of the firewall in the foreground. Enter, Ctrl-C or a
// closed terminal end it at once, and its launchd job ends it at the deadline even
// when this program is gone.
func tryFirewall(minutes int) error {
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(stop)
	t, err := protect.TryFirewall(minutes, os.Stdout)
	if err != nil {
		return err
	}
	deadline := t.Deadline.Format("15:04")
	fmt.Println("\n" + T("cli.try.yourself"))
	fmt.Println("  dig example.com                " + T("cli.try.answers"))
	fmt.Println("  dig +tcp @1.1.1.1 example.com  " + T("cli.try.refused"))
	fmt.Println("  dig @1.1.1.1 example.com       " + T("cli.try.waits"))
	fmt.Println("  nc -z -G 3 1.1.1.1 443         " + T("cli.try.refused"))
	if !isTerminal() {
		fmt.Println(T("cli.try.endsAt", "time", deadline))
		return nil
	}
	fmt.Println(bold("\n"+T("cli.try.pressEnter")) + " " + dim(T("cli.try.orAt", "time", deadline)))
	line := make(chan struct{})
	go func() {
		_, _ = stdin.ReadString('\n')
		close(line)
	}()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for waiting := true; waiting; {
		select {
		case <-line:
			waiting = false
		case <-stop:
			fmt.Println()
			waiting = false
		case now := <-tick.C:
			waiting = now.Before(t.Deadline) // the wall clock, also after the Mac has slept
		}
	}
	return t.End()
}

// Editing the text file

func editorCommand() []string {
	for _, env := range []string{"VISUAL", "EDITOR"} {
		if e := strings.TrimSpace(os.Getenv(env)); e != "" {
			return strings.Fields(e)
		}
	}
	if runtime.GOOS == "windows" {
		return []string{"notepad"}
	}
	for _, e := range []string{"nano", "vim", "vi"} {
		if _, err := exec.LookPath(e); err == nil {
			return []string{e}
		}
	}
	return []string{"vi"}
}

func editText(s store.Store, p core.Policy) error {
	f, err := os.CreateTemp("", "extrablocker-*.txt")
	if err != nil {
		return err
	}
	path := f.Name()
	original := core.RenderText(p)
	_, _ = f.WriteString(original)
	f.Close()
	for {
		ed := editorCommand()
		cmd := exec.Command(ed[0], append(ed[1:], path)...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return errors.New(T("cli.err.editor", "editor", ed[0], "error", err.Error()))
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if string(data) == original {
			os.Remove(path)
			fmt.Println(T("text.noChanges"))
			return nil
		}
		next, errs := core.ParseText(string(data), p)
		if len(errs) > 0 {
			fmt.Println(red(T("cli.edit.errors")))
			for i, e := range errs {
				if i == 10 {
					fmt.Println("  " + T("text.moreErrors", "n", len(errs)-10))
					break
				}
				fmt.Println("  " + e)
			}
			if confirm(T("cli.edit.again")) {
				continue
			}
			fmt.Println(T("cli.edit.notSaved", "path", path))
			return nil
		}
		if core.RenderText(next) == core.RenderText(p) {
			os.Remove(path)
			fmt.Println(T("cli.edit.formatOnly"))
			return nil
		}
		reasons := core.UnlockReasons(p, next)
		if len(reasons) == 0 {
			fmt.Println(green(T("cli.edit.onlyMore")))
		} else {
			fmt.Println(amber(T("cli.edit.loosens")))
			for _, r := range reasons {
				fmt.Println("  " + texts().Reason(r))
			}
		}
		if !confirm(T("cli.edit.save")) {
			fmt.Println(T("cli.edit.notSaved", "path", path))
			return nil
		}
		if _, err := save(s, p, next); err != nil {
			fmt.Println(T("cli.edit.kept", "path", path))
			return err
		}
		os.Remove(path)
		fmt.Println(green(T("cli.edit.saved")))
		return nil
	}
}

var stdin = bufio.NewReader(os.Stdin)

func ask(prompt string) string {
	fmt.Print(prompt)
	line, _ := stdin.ReadString('\n')
	return strings.TrimSpace(line)
}

// confirm asks a yes or no question. Yes is y or yes, or the language's own words.
func confirm(question string) bool {
	answer := strings.ToLower(ask(question + " " + T("cli.yesNo") + " "))
	if answer == "" {
		return false
	}
	for _, w := range append([]string{"y", "yes"}, strings.Fields(strings.ToLower(T("cli.yesWords")))...) {
		if answer == w {
			return true
		}
	}
	return false
}

// ruleNote is what happened to a rule on the way in, such as stars that were dropped.
func ruleNote(r core.ParsedRule) string {
	switch r.NoteCode {
	case "covered":
		return T("hint.covered", "typed", r.NoteFrom, "rule", core.Display(r.Text))
	case "stars":
		return T("hint.stars")
	}
	return ""
}
