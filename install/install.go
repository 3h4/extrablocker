// Package install puts ExtraBlocker on a computer and takes it off again, on macOS,
// Linux and Windows.
//
// Everything is a Plan first: the files it will write and the commands it will run,
// shown before anything happens. With Options.Root set, the plan is carried out inside
// that folder instead and no command runs, so it can be reviewed and tested without
// touching the computer.
package install

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"extrablocker/admin"
	"extrablocker/core"
	"extrablocker/files"
	"extrablocker/locale/lang"
	"extrablocker/protect"
	"extrablocker/santa"
	"extrablocker/service"
	"extrablocker/sysdns"
)

type Options struct {
	GOOS string
	// Root is a staging folder. Empty means this computer.
	Root string
	// From is the folder with the programs (extrablocker and extrablockerd, plain or with
	// -<os>-<arch>), and on macOS optionally "Extra Blocker.app".
	From string
	// Seed is a Cold Turkey export to start from when there is no policy yet. Empty:
	// the default list (core.DefaultList) and the DNS services list.
	Seed string
	// Purge removes the policy too when uninstalling.
	Purge bool
	// KeepApp leaves the installed app open when uninstalling. The app asks for that when it is the
	// one uninstalling, since it says that it is done and then quits by itself.
	KeepApp bool
	// NoBrowserPolicy leaves the browsers' secure DNS setting alone.
	NoBrowserPolicy bool
	// NoOpen leaves the app closed on macOS, when nobody is there to see it or
	// install.sh opens it.
	NoOpen bool
	// Language is the one the app starts in, when the person chose one.
	Language string
}

type Step struct {
	Title   string
	Path    string // file or folder to create
	Content []byte // file content
	Copy    string // a file or folder to copy to Path instead
	Dir     bool   // Path is a folder
	Mode    fs.FileMode
	Remove  bool // remove Path
	Command []string
	// Keep going when the command fails (stopping something that may not run).
	MayFail bool
	// Func is work done in this program (recovery, waiting for the service).
	Func     func() error
	FuncNote string
}

type Plan struct {
	OS    string
	Title string
	Steps []Step
	Notes []string
}

// Paths for each system.
type layout struct {
	bin, cli, daemon, app string
	appFrom               string // the app's name in the release folder, see findApp
	shortcut              string // Windows: Start menu shortcut
	desktop, login, icon  string // Linux: menu entry, the one that opens the app at login, and icon
	paths                 service.Paths
}

func layoutFor(goos string) layout {
	p := service.PathsFor(goos)
	switch goos {
	case "windows":
		bin := `C:\Program Files\ExtraBlocker`
		return layout{bin: bin, cli: bin + `\extrablocker.exe`, daemon: bin + `\extrablockerd.exe`, paths: p,
			app: bin + `\Extra Blocker.exe`, appFrom: "extrablocker-app.bin",
			shortcut: `C:\ProgramData\Microsoft\Windows\Start Menu\Programs\Extra Blocker.lnk`}
	case "darwin":
		return layout{bin: "/usr/local/bin", cli: "/usr/local/bin/extrablocker", daemon: "/usr/local/bin/extrablockerd",
			app: "/Applications/Extra Blocker.app", appFrom: "Extra Blocker.app", paths: p}
	default:
		return layout{bin: "/usr/local/bin", cli: "/usr/local/bin/extrablocker", daemon: "/usr/local/bin/extrablockerd", paths: p,
			app: "/usr/local/bin/extrablocker-app", appFrom: "extrablocker-app",
			desktop: "/usr/share/applications/extrablocker.desktop", login: service.LoginDesktop,
			icon: "/usr/share/icons/hicolor/256x256/apps/extrablocker.png"}
	}
}

// findProgram looks for name, or name-<os>-<arch>, in dir.
func findProgram(dir, name, goos string) (string, error) {
	ext := ""
	if goos == "windows" {
		ext = ".exe"
	}
	arch := runtime.GOARCH
	for _, n := range []string{name + ext, fmt.Sprintf("%s-%s-%s%s", name, goos, arch, ext)} {
		p := filepath.Join(dir, n)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p, nil
		}
	}
	return "", errors.New(lang.T("install.err.notFound", "name", name, "folder", dir))
}

// findApp is the desktop app in a release folder, or where build.sh puts it, which
// Spotlight skips. On Windows it is not called .exe there. A search on the computer then
// finds only the installed app. "" when there is none.
func findApp(from string, l layout) string {
	for _, p := range []string{filepath.Join(from, l.appFrom), filepath.Join(from, "apps.noindex", l.appFrom)} {
		if l.appFrom != "" && exists(p) {
			return p
		}
	}
	return ""
}

// hasWebKit says whether this Linux has the library the app's window needs. The app is
// left out without it, since it could not start, and the padlock is then locked at once.
// Tests stand in for it.
var hasWebKit = func() bool {
	if runtime.GOOS != "linux" {
		return true
	}
	for _, ldconfig := range []string{"/sbin/ldconfig", "/usr/sbin/ldconfig"} {
		if out, err := exec.Command(ldconfig, "-p").Output(); err == nil {
			return strings.Contains(string(out), "libwebkit2gtk-4.1.so.0")
		}
	}
	return false
}

// Install makes the installation plan.
func Install(o Options) (Plan, error) {
	if o.GOOS == "" {
		o.GOOS = runtime.GOOS
	}
	cli, err := findProgram(o.From, "extrablocker", o.GOOS)
	if err != nil {
		return Plan{}, err
	}
	daemon, err := findProgram(o.From, "extrablockerd", o.GOOS)
	if err != nil {
		return Plan{}, err
	}
	l := layoutFor(o.GOOS)
	plan := Plan{OS: o.GOOS, Title: lang.T("install.title")}
	add := func(s Step) { plan.Steps = append(plan.Steps, s) }

	if o.GOOS != "windows" {
		add(Step{Title: lang.T("install.step.binSafe", "folder", l.bin),
			Func: func() error { return rootOnly(o.Root, l.bin) }, FuncNote: lang.T("install.note.rootOwned")})
	} else {
		add(Step{Title: lang.T("install.step.programFolder"), Path: l.bin, Dir: true, Mode: 0o755})
	}
	add(Step{Title: lang.T("install.step.copyCommand"), Path: l.cli, Copy: cli, Mode: 0o755})
	add(Step{Title: lang.T("install.step.copyService"), Path: l.daemon, Copy: daemon, Mode: 0o755})
	if o.GOOS == "linux" && findApp(o.From, l) != "" && !hasWebKit() {
		// A server, or a desktop without the library. The command does everything there.
		plan.Notes = append(plan.Notes, lang.T("install.note.noWebKit", "packages",
			"libwebkit2gtk-4.1-0 (Ubuntu, Debian), webkit2gtk4.1 (Fedora), webkit2gtk-4.1 (Arch)"))
		l.appFrom = ""
	}
	if app := findApp(o.From, l); app != "" {
		add(Step{Title: lang.T("install.step.copyApp"), Path: l.app, Copy: app, Mode: 0o755})
		switch o.GOOS {
		case "windows":
			add(Step{Title: lang.T("install.step.startMenu"), Command: []string{"powershell.exe", "-NoProfile", "-Command",
				"$s = (New-Object -ComObject WScript.Shell).CreateShortcut('" + l.shortcut + "'); $s.TargetPath = '" + l.app + "'; $s.Save()"}, MayFail: true})
		case "linux":
			add(Step{Title: lang.T("install.step.appMenu"), Path: l.desktop, Content: []byte(desktopEntry(l.app)), Mode: 0o644})
			if icon := filepath.Join(o.From, "extrablocker.png"); exists(icon) {
				add(Step{Title: lang.T("install.step.appIcon"), Path: l.icon, Copy: icon, Mode: 0o644})
				add(iconCache())
			}
		}
	}
	add(Step{Title: lang.T("install.step.serviceFolder"), Path: l.paths.Dir, Dir: true, Mode: 0o755})
	if o.GOOS == "windows" {
		// Language-independent SIDs: SYSTEM, Administrators, Users (read only).
		add(Step{Title: lang.T("install.step.serviceFolderAdmins"), Command: []string{"icacls.exe", l.paths.Dir,
			"/inheritance:r", "/grant:r", "*S-1-5-18:(OI)(CI)F", "*S-1-5-32-544:(OI)(CI)F", "*S-1-5-32-545:(OI)(CI)RX"}})
	}

	cfg := service.DefaultConfig()
	// The network zones are this computer's own setting (printers and other names only
	// the local network knows), so an earlier config.json keeps them.
	if old, err := service.LoadConfig(stage(o.Root, l.paths.Config)); err == nil && len(old.Resolver.NetworkZones) > 0 {
		cfg.Resolver.NetworkZones = old.Resolver.NetworkZones
	}
	cfgJSON, _ := json.MarshalIndent(cfg, "", "  ")
	add(Step{Title: lang.T("install.step.config"), Path: l.paths.Config, Content: append(cfgJSON, '\n'), Mode: 0o644})

	if !exists(stage(o.Root, l.paths.Installation)) {
		add(Step{Title: lang.T("install.step.installation"), Path: l.paths.Installation,
			Content: []byte(strconv.FormatInt(time.Now().UnixNano(), 36) + "\n"), Mode: 0o644})
	}
	kept := l.paths.Policy
	if !exists(stage(o.Root, kept)) {
		kept = l.paths.PolicyCopy // the service goes on with it
	}
	if !exists(stage(o.Root, kept)) {
		pol, from, err := seedPolicy(o)
		if err != nil {
			return Plan{}, err
		}
		data, _ := json.MarshalIndent(pol, "", "  ")
		add(Step{Title: lang.T("install.step.policy", "from", from), Path: l.paths.Policy, Content: data, Mode: 0o644})
		// A new installation is open until the person locks it in the app, which asks them
		// to. Never when there was a policy already, or installing again would open it,
		// and not without the app, where nothing would remind them.
		if hasApp(o, l) {
			add(Step{Title: lang.T("install.step.openUntilLock"), Path: l.paths.Unlock, Content: service.SetupUnlock(), Mode: 0o644})
		}
	} else {
		plan.Notes = append(plan.Notes, lang.T("install.note.keepPolicy", "path", kept))
	}

	switch o.GOOS {
	case "darwin":
		if hasApp(o, l) {
			add(Step{Title: lang.T("install.step.loginApp"), Path: service.LoginPlist, Content: []byte(loginPlist(l.app)), Mode: 0o644})
		}
		add(Step{Title: lang.T("step.writeLaunchd"), Path: service.LaunchdPlist, Content: []byte(launchdPlist(l.daemon)), Mode: 0o644})
		add(stopLaunchd())
		add(Step{Title: lang.T("install.step.start"), Command: []string{"/bin/launchctl", "bootstrap", "system", service.LaunchdPlist}})
	case "linux":
		if hasApp(o, l) {
			add(Step{Title: lang.T("install.step.loginApp"), Path: service.LoginDesktop, Content: []byte(loginDesktop(l.app)), Mode: 0o644})
		}
		add(Step{Title: lang.T("step.writeUnit"), Path: service.SystemdPath, Content: []byte(systemdUnit(l.daemon)), Mode: 0o644})
		add(Step{Title: lang.T("install.step.reload"), Command: []string{"systemctl", "daemon-reload"}})
		add(Step{Title: lang.T("install.step.enable"), Command: []string{"systemctl", "enable", service.SystemdUnit}})
		add(Step{Title: lang.T("install.step.restart"), Command: []string{"systemctl", "restart", service.SystemdUnit}})
	case "windows":
		add(stopTask())
		add(Step{Title: lang.T("install.step.task"), Command: []string{"schtasks.exe", "/Create",
			"/TN", service.WindowsTask, "/TR", `"` + l.daemon + `" keep`, "/SC", "ONSTART", "/RU", "SYSTEM", "/RL", "HIGHEST", "/F"}})
		add(Step{Title: lang.T("install.step.task"), Command: service.TaskLimitsOff(service.WindowsTask), MayFail: true})
		add(Step{Title: lang.T("install.step.start"), Command: []string{"schtasks.exe", "/Run", "/TN", service.WindowsTask}})
	}
	add(Step{Title: lang.T("install.step.wait"), Func: func() error { return waitForService(l.paths.Socket, 20*time.Second) },
		FuncNote: l.paths.Socket})
	// On a Mac the app shows what is left, one thing at a time, the profile too.
	opensApp := o.GOOS == "darwin" && !o.NoOpen && hasApp(o, l)
	if !o.NoBrowserPolicy {
		steps, _, notes := browserPolicy(o.GOOS, o.Root, !opensApp && !o.NoOpen)
		plan.Steps = append(plan.Steps, steps...)
		plan.Notes = append(plan.Notes, notes...)
	}
	if o.GOOS == "linux" && !o.NoOpen && hasApp(o, l) {
		// One that is open is the version before, and stays in the panel.
		add(quitApps(l.app, func(program string) bool { return strings.TrimSuffix(program, " (deleted)") == l.app }))
	}
	if opensApp {
		// One that is open is the version before, and opening would only bring it forward.
		add(quitApps(l.app, func(program string) bool { return program == appProgram(l.app) }))
		add(Step{Title: lang.T("install.step.openApp"), MayFail: true, FuncNote: lang.T("install.note.asPerson"),
			Func: func() error { return openForConsoleUser(openAppArgs(l.app, o.Language)...) }})
	}
	plan.Notes = append(plan.Notes,
		lang.T("install.note.recovery", "command", recoveryCommand(o.GOOS)),
		lang.T("install.note.health"))
	return plan, nil
}

func recoveryCommand(goos string) string {
	if goos == "windows" {
		return lang.T("install.asAdmin", "command", `"C:\Program Files\ExtraBlocker\extrablocker.exe" stop`)
	}
	return "sudo extrablocker stop"
}

// Uninstall makes the plan for taking ExtraBlocker off: DNS back first.
func Uninstall(o Options, recoverFn func() error) (Plan, error) {
	if o.GOOS == "" {
		o.GOOS = runtime.GOOS
	}
	l := layoutFor(o.GOOS)
	plan := Plan{OS: o.GOOS, Title: lang.T("install.uninstallTitle")}
	add := func(s Step) { plan.Steps = append(plan.Steps, s) }
	there := func(path string) bool { return path != "" && exists(stage(o.Root, path)) }
	takeAway := func(paths ...string) {
		for _, p := range paths {
			if there(p) {
				add(Step{Title: lang.T("step.remove", "name", filepath.Base(p)), Path: p, Remove: true})
			}
		}
	}
	add(Step{Title: lang.T("install.step.recover"), Func: recoverFn, FuncNote: lang.T("install.note.same", "command", recoveryCommand(o.GOOS))})
	switch o.GOOS {
	case "darwin":
		// The firewall first: it stops every DNS question but Extra Blocker's.
		job, files := protect.MacFirewallFiles()
		if there(job) {
			add(Step{Title: lang.T("protect.step.stopJob"), Command: []string{"/bin/launchctl", "bootout", "system", job}, MayFail: true})
		}
		takeAway(files...)
		add(Step{Title: lang.T("install.step.removeLaunchd"), Path: service.LaunchdPlist, Remove: true})
		takeAway(service.LoginPlist)
		if there(santa.App) {
			plan.Notes = append(plan.Notes, lang.T("install.note.santaStays"))
		}
	case "linux":
		unit, files, folder := protect.LinuxFirewallFiles()
		if there(files[0]) {
			add(Step{Title: lang.T("protect.step.stopUnit"), Command: []string{"systemctl", "disable", "--now", unit}, MayFail: true})
		}
		takeAway(files...)
		if there(folder) { // rmdir refuses if there is something else in it
			add(Step{Title: lang.T("step.remove", "name", folder), Command: []string{"rmdir", folder}, MayFail: true})
		}
		add(Step{Title: lang.T("install.step.disable"), Command: []string{"systemctl", "disable", service.SystemdUnit}, MayFail: true})
		add(Step{Title: lang.T("install.step.removeUnit"), Path: service.SystemdPath, Remove: true})
		add(Step{Title: lang.T("install.step.reload"), Command: []string{"systemctl", "daemon-reload"}, MayFail: true})
	case "windows":
		add(Step{Title: lang.T("install.step.removeTask"), Command: []string{"schtasks.exe", "/Delete", "/TN", service.WindowsTask, "/F"}, MayFail: true})
	}
	_, undo, _ := browserPolicy(o.GOOS, o.Root, false)
	plan.Steps = append(plan.Steps, undo...)
	add(Step{Title: lang.T("install.step.removeService"), Path: l.daemon, Remove: true})
	if o.GOOS != "windows" {
		add(quitApps(lang.T("install.note.anyFolder"), func(program string) bool {
			return anyApp(program) && !(o.KeepApp && program == appProgram(l.app))
		}))
	} else if !o.KeepApp {
		add(Step{Title: lang.T("install.step.quitApp"), MayFail: true,
			Command: []string{"taskkill.exe", "/F", "/IM", l.app[strings.LastIndex(l.app, `\`)+1:]}})
	}
	if there(l.app) {
		add(Step{Title: lang.T("install.step.removeApp"), Path: l.app, Remove: true})
	}
	takeAway(l.shortcut, l.desktop, l.login, l.icon)
	if there(l.icon) {
		add(iconCache())
	}
	if o.Purge {
		add(Step{Title: lang.T("install.step.removePolicy"), Path: l.paths.Dir, Remove: true})
	} else {
		takeAway(l.paths.Installation)
		plan.Notes = append(plan.Notes, lang.T("install.note.policyKept", "folder", l.paths.Dir))
	}
	add(Step{Title: lang.T("install.step.removeCommand"), Path: l.cli, Remove: true})
	return plan, nil
}

// Text shows the plan, in the program's language.
func (p Plan) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s (%s)\n\n", p.Title, p.OS)
	l := lang.Labels("plan.remove", "plan.copy", "plan.to", "plan.folder", "plan.write", "plan.run")
	// "to" ends where "copy" ends, so that both paths start in the same column.
	to := strings.TrimRight(l[2], " ")
	to = strings.Repeat(" ", lang.Width(l[2])-lang.Width(to)) + to
	for i, s := range p.Steps {
		fmt.Fprintf(&b, "  %2d. %s\n", i+1, s.Title)
		switch {
		case s.Remove:
			fmt.Fprintf(&b, "      %s %s\n", l[0], s.Path)
		case s.Copy != "":
			fmt.Fprintf(&b, "      %s %s\n      %s %s\n", l[1], s.Copy, to, s.Path)
		case s.Dir:
			fmt.Fprintf(&b, "      %s %s\n", l[3], s.Path)
		case s.Path != "":
			fmt.Fprintf(&b, "      %s %s\n", l[4], s.Path)
		}
		if len(s.Command) > 0 {
			fmt.Fprintf(&b, "      %s %s\n", l[5], strings.Join(s.Command, " "))
		}
		if s.FuncNote != "" {
			fmt.Fprintf(&b, "      (%s)\n", s.FuncNote)
		}
	}
	if len(p.Notes) > 0 {
		b.WriteString("\n")
		for _, n := range p.Notes {
			fmt.Fprintf(&b, "  %s: %s\n", lang.T("plan.note"), n)
		}
	}
	return b.String()
}

// Installed reports whether the service is set up to start with the computer, whether or
// not it runs now.
func Installed() bool {
	l := layoutFor(runtime.GOOS)
	switch runtime.GOOS {
	case "darwin":
		return exists(l.daemon) && exists(service.LaunchdPlist)
	case "linux":
		return exists(l.daemon) && exists(service.SystemdPath)
	}
	return exists(l.daemon)
}

// Start is the way back after `extrablocker stop`: it starts the installed service and
// waits until it answers. A service that hangs is stopped first.
func Start(goos string) Plan {
	l := layoutFor(goos)
	p := Plan{OS: goos, Title: lang.T("install.step.start")}
	var start []string
	switch goos {
	case "darwin":
		p.Steps = append(p.Steps, stopLaunchd())
		start = []string{"/bin/launchctl", "bootstrap", "system", service.LaunchdPlist}
	case "windows":
		p.Steps = append(p.Steps, stopTask())
		start = []string{"schtasks.exe", "/Run", "/TN", service.WindowsTask}
	default:
		start = []string{"systemctl", "restart", service.SystemdUnit}
	}
	p.Steps = append(p.Steps, Step{Title: lang.T("install.step.start"), Command: start},
		Step{Title: lang.T("install.step.wait"), Func: func() error { return waitForService(l.paths.Socket, 20*time.Second) }, FuncNote: l.paths.Socket})
	return p
}

// stopLaunchd stops the service on a Mac, if it is there, and waits until launchd has
// let go of it. launchd would not start it again before that.
func stopLaunchd() Step {
	return Step{Title: lang.T("install.step.stopOld"), Command: []string{"/bin/launchctl", "bootout", "system/" + service.LaunchdLabel}, MayFail: true,
		Func: func() error {
			return service.StopLaunchd(sysdns.ExecRunner{}, service.LaunchdLabel, service.LaunchdWait)
		}}
}

// stopTask is stopLaunchd for Windows.
func stopTask() Step {
	return Step{Title: lang.T("install.step.stopOld"), Command: []string{"schtasks.exe", "/End", "/TN", service.WindowsTask}, MayFail: true,
		Func: func() error { return service.StopTask(sysdns.ExecRunner{}, 10*time.Second) }}
}

// Run carries out the plan. With o.Root set, files go under it and commands and
// in-program work are only listed.
func Run(p Plan, o Options, out io.Writer) error {
	if o.Root == "" {
		if p.OS != runtime.GOOS {
			return errors.New(lang.T("plan.otherOS", "os", p.OS, "here", runtime.GOOS))
		}
		if !admin.Is() {
			return errors.New(lang.T("plan.needsAdmin"))
		}
	}
	for i, s := range p.Steps {
		fmt.Fprintf(out, "%2d/%d %s\n", i+1, len(p.Steps), s.Title)
		target := stage(o.Root, s.Path)
		var err error
		switch {
		case s.Path != "" && s.Remove:
			err = removeAll(target)
		case s.Path != "" && s.Dir:
			err = os.MkdirAll(target, s.Mode)
		case s.Path != "" && s.Copy != "":
			err = copyAny(s.Copy, target, s.Mode)
		case s.Path != "":
			err = files.WriteWith(replace, target, s.Content, s.Mode)
		}
		if err == nil && len(s.Command) > 0 {
			if o.Root != "" {
				fmt.Fprintf(out, "      (%s)\n", lang.T("install.run.notRun", "command", strings.Join(s.Command, " ")))
			} else if res, cerr := exec.Command(s.Command[0], s.Command[1:]...).CombinedOutput(); cerr != nil {
				if s.MayFail && strings.Contains(string(res), "No such process") {
					// launchctl had nothing to stop, which is not worth a word.
				} else if s.MayFail {
					fmt.Fprintf(out, "      (%s)\n", lang.T("install.run.mayFail", "reason", firstLine(string(res), cerr)))
				} else {
					err = fmt.Errorf("%v: %s", cerr, strings.TrimSpace(string(res)))
				}
			}
		}
		if err == nil && s.Func != nil {
			if o.Root != "" {
				fmt.Fprintf(out, "      (%s)\n", lang.T("install.run.skip"))
			} else if err = s.Func(); err != nil && s.MayFail {
				fmt.Fprintf(out, "      (%s)\n", lang.T("install.run.mayFail", "reason", err.Error()))
				err = nil
			}
		}
		if err != nil {
			return fmt.Errorf("%s: %w", lang.T("install.run.step", "n", i+1, "title", s.Title), err)
		}
	}
	return nil
}

func stage(root, path string) string {
	if root == "" || path == "" {
		return path
	}
	clean := strings.NewReplacer(":", "").Replace(path)
	return filepath.Join(root, filepath.FromSlash(strings.ReplaceAll(clean, `\`, "/")))
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// rootOnly refuses a program folder the daily account could write to: launchd and
// systemd would run whatever it put there as root.
func rootOnly(root, dir string) error {
	if root != "" {
		return os.MkdirAll(stage(root, dir), 0o755)
	}
	_, err := os.Stat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return os.MkdirAll(dir, 0o755)
	}
	if err != nil {
		return err
	}
	if !service.Trusted(dir) {
		return errors.New(lang.T("install.err.notRootOnly", "folder", dir))
	}
	return nil
}

// Backup copies the installed programs to a folder that Install can take them from, so
// that a failed update can be undone.
func Backup(goos, root, to string) error {
	l := layoutFor(goos)
	ext := ""
	if goos == "windows" {
		ext = ".exe"
	}
	for from, name := range map[string]string{l.cli: "extrablocker" + ext, l.daemon: "extrablockerd" + ext, l.app: l.appFrom} {
		from = stage(root, from)
		if name == l.appFrom && !exists(from) {
			continue // installed without the app
		}
		if err := copyAny(from, filepath.Join(to, name), 0o755); err != nil {
			return err
		}
	}
	return nil
}

// copyAny copies a file (atomically, so a running program can be replaced) or a folder.
func copyAny(from, to string, mode fs.FileMode) error {
	info, err := os.Stat(from)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		data, err := os.ReadFile(from)
		if err != nil {
			return err
		}
		return files.WriteWith(replace, to, data, mode)
	}
	tmp := to + ".new"
	_ = os.RemoveAll(tmp)
	err = filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		dst := filepath.Join(tmp, rel)
		fi, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(dst, 0o755)
		case fi.Mode()&fs.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(link, dst)
		default:
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			return os.WriteFile(dst, data, fi.Mode().Perm())
		}
	})
	if err != nil {
		return err
	}
	_ = os.RemoveAll(to)
	return os.Rename(tmp, to)
}

// seedPolicy is the policy a new installation starts with, and where it comes from.
func seedPolicy(o Options) (core.Policy, string, error) {
	p, from := core.Policy{Version: 1, Lists: []core.List{core.DefaultList("list-1")}}, lang.T("install.from.default")
	if o.Seed != "" {
		data, err := os.ReadFile(o.Seed)
		if err != nil {
			return core.Policy{}, "", err
		}
		if p, _, err = core.ImportColdTurkey(data); err != nil {
			return core.Policy{}, "", err
		}
		from = lang.T("install.from.file", "file", filepath.Base(o.Seed))
	}
	p = core.EnsureDNSList(p)
	p.Normalize()
	return p, from, nil
}

func waitForService(socket string, limit time.Duration) error {
	end := time.Now().Add(limit)
	for time.Now().Before(end) {
		if c, err := net.DialTimeout("unix", socket, time.Second); err == nil {
			_ = c.SetDeadline(time.Now().Add(5 * time.Second))
			_, _ = c.Write([]byte(`{"op":"policy"}` + "\n"))
			buf := make([]byte, 64)
			n, _ := c.Read(buf)
			c.Close()
			if strings.Contains(string(buf[:n]), `"ok":true`) {
				return nil
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	return errors.New(lang.T("install.err.noAnswer", "log", logHint()))
}

func logHint() string {
	switch runtime.GOOS {
	case "darwin":
		return "/var/log/extrablockerd.log"
	case "linux":
		return "journalctl -u extrablocker"
	}
	return lang.T("install.eventViewer")
}

func firstLine(out string, err error) string {
	for _, l := range strings.Split(out, "\n") {
		if t := strings.TrimSpace(l); t != "" {
			return t
		}
	}
	return err.Error()
}

func launchdPlist(daemon string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>` + service.LaunchdLabel + `</string>
	<key>ProgramArguments</key>
	<array><string>` + daemon + `</string><string>run</string></array>
	<key>RunAtLoad</key><true/>
	<key>KeepAlive</key><true/>
	<key>ThrottleInterval</key><integer>10</integer>
	<key>ExitTimeOut</key><integer>30</integer>
	<key>StandardOutPath</key><string>/var/log/extrablockerd.log</string>
	<key>StandardErrorPath</key><string>/var/log/extrablockerd.log</string>
</dict>
</plist>
`
}

// loginPlist opens the app without its window at login. It goes through open, so that the
// app is an ordinary one and not a part of the job, which would end it at an update.
func loginPlist(app string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>se.extrablocker.app</string>
	<key>ProgramArguments</key>
	<array><string>/usr/bin/open</string><string>-g</string><string>` + app + `</string><string>--args</string><string>--background</string></array>
	<key>RunAtLoad</key><true/>
	<key>LimitLoadToSessionType</key><string>Aqua</string>
</dict>
</plist>
`
}

// browserPolicy turns the protection plan for the browsers into installation steps,
// and the steps that undo it. A file that is already there with other content is
// someone else's (a distribution's Firefox policy, for example): it is left alone and
// named in a note, and undoing only removes files that still hold ExtraBlocker's text.
//
// openProfile opens the profile on a Mac, for when no app does it.
func browserPolicy(goos, root string, openProfile bool) (steps, undo []Step, notes []string) {
	plans, err := protect.Plans(goos)
	if err != nil {
		return nil, nil, nil
	}
	for _, p := range plans {
		if p.Key != "browser" || !p.Ready {
			continue
		}
		for _, s := range p.Steps {
			if s.Path != "" {
				if data, err := os.ReadFile(stage(root, s.Path)); err == nil && string(data) != s.Content && !ownFolder(s.Path) {
					notes = append(notes, lang.T("install.note.foreign", "path", s.Path))
					continue
				}
				steps = append(steps, Step{Title: s.Title, Path: s.Path, Content: s.File(), Mode: 0o644})
				if goos == "linux" {
					path, content := s.Path, s.Content
					undo = append(undo, Step{Title: lang.T("step.remove", "name", path), MayFail: true,
						Func: func() error { return removeIfOurs(path, content) }, FuncNote: lang.T("install.note.onlyOurs")})
				}
			}
			if len(s.Command) > 0 {
				if goos == "darwin" && s.Command[0] == "/usr/bin/open" {
					if !openProfile {
						continue
					}
					profile := s.Command[1]
					steps = append(steps, Step{Title: lang.T("install.step.openProfile"), MayFail: true,
						Func: func() error { return openForConsoleUser(profile) }, FuncNote: lang.T("install.note.asPerson")})
				} else {
					steps = append(steps, Step{Title: s.Title, Command: s.Command})
				}
			}
			if s.Manual != "" {
				notes = append(notes, s.Manual)
			}
		}
		if goos != "linux" {
			for _, s := range p.Undo {
				undo = append(undo, Step{Title: s.Title, Path: s.Path, Content: s.File(), Mode: 0o644, Command: s.Command, MayFail: true})
			}
		}
	}
	return steps, undo, notes
}

// ownFolder says whether a path is in a folder of Extra Blocker's own (on a Mac and on
// Windows), where a file with other content is an earlier version of Extra Blocker's.
func ownFolder(path string) bool {
	return strings.HasPrefix(path, "/Library/Application Support/ExtraBlocker/") || strings.HasPrefix(path, `C:\ProgramData\ExtraBlocker\`)
}

// removeIfOurs removes a browser's policy file that nobody has changed. If it is all there
// is in the browser's folder, installing made that folder, and it goes too. A link to
// another folder is somebody's own.
func removeIfOurs(path, content string) error {
	data, err := os.ReadFile(path)
	if err != nil || string(data) != content {
		return nil
	}
	browser, _, _ := strings.Cut(path, "/policies/") // such as /etc/opt/chrome
	made := []string{path}
	for dir := filepath.Dir(path); len(dir) >= len(browser); dir = filepath.Dir(dir) {
		info, err := os.Lstat(dir)
		if entries, _ := os.ReadDir(dir); err != nil || !info.IsDir() || len(entries) != 1 {
			return os.Remove(path)
		}
		made = append(made, dir)
	}
	for _, p := range made {
		if err := os.Remove(p); err != nil {
			return err
		}
	}
	return nil
}

// quitApps ends every open app whose program quit says yes to, for everyone who has it
// open. The app's own Quit only closes the window, so it is told to end, and made to
// after five seconds.
func quitApps(note string, quit func(program string) bool) Step {
	return Step{Title: lang.T("install.step.quitApp"), MayFail: true, FuncNote: note,
		Func: func() error { return quitPrograms(quit, 5*time.Second) }}
}

// appProgram is the program inside an app on a Mac, and the app itself on Linux.
func appProgram(app string) string {
	if strings.HasSuffix(app, ".app") {
		return app + "/Contents/MacOS/ExtraBlocker"
	}
	return app
}

// anyApp says whether a program is Extra Blocker's app, in any folder, such as the one
// build.sh makes for development.
func anyApp(program string) bool {
	return strings.HasSuffix(program, "/Extra Blocker.app/Contents/MacOS/ExtraBlocker") ||
		strings.HasPrefix(program[strings.LastIndex(program, "/")+1:], "extrablocker-app")
}

func quitPrograms(quit func(program string) bool, wait time.Duration) error {
	for end := time.Now().Add(wait); ; time.Sleep(100 * time.Millisecond) {
		pids, err := openPrograms(quit)
		if err != nil || len(pids) == 0 {
			return err
		}
		late := time.Now().After(end)
		for _, pid := range pids {
			p, err := os.FindProcess(pid)
			if err != nil {
				continue
			}
			if late {
				_ = p.Kill()
			} else {
				_ = p.Signal(syscall.SIGTERM)
			}
		}
		if late {
			return nil
		}
	}
}

// openPrograms are the processes whose program quit says yes to.
func openPrograms(quit func(program string) bool) ([]int, error) {
	// On a Mac comm is the program's whole path. Linux cuts it, and has the path first in args.
	column := "comm="
	if runtime.GOOS == "linux" {
		column = "args="
	}
	out, err := exec.Command("ps", "-axww", "-o", "pid=", "-o", column).Output()
	if err != nil {
		return nil, err
	}
	var pids []int
	for _, line := range strings.Split(string(out), "\n") {
		id, program, _ := strings.Cut(strings.TrimSpace(line), " ")
		program = strings.TrimSpace(program)
		if runtime.GOOS == "linux" {
			program, _, _ = strings.Cut(program, " ")
		}
		if pid, err := strconv.Atoi(id); err == nil && pid != os.Getpid() && quit(program) {
			pids = append(pids, pid)
		}
	}
	return pids, nil
}

// openForConsoleUser opens a file as the person at the screen, since the installer
// runs as root and macOS installs a profile only from that person's own session.
func openForConsoleUser(args ...string) error {
	uid := consoleUID()
	if uid <= 0 {
		return errors.New(lang.T("install.err.nobody", "path", args[0]))
	}
	// asuser reaches the person's session but keeps root, so sudo makes the program theirs.
	run := append([]string{"asuser", fmt.Sprint(uid), "/usr/bin/sudo", "-u", "#" + fmt.Sprint(uid), "/usr/bin/open"}, args...)
	return exec.Command("/bin/launchctl", run...).Run()
}

func openAppArgs(app, language string) []string {
	if language == "" {
		return []string{app}
	}
	return []string{app, "--args", "--lang=" + language}
}

// hasApp says whether this installation has the desktop app, brought along or put in
// place by the Mac package.
func hasApp(o Options, l layout) bool {
	return findApp(o.From, l) != "" || exists(stage(o.Root, l.app))
}

// iconCache has the desktop read its icons again. Without it a new one shows as a gear
// wherever the list of icons is older, and a computer without the program has no list.
func iconCache() Step {
	const icons = "/usr/share/icons/hicolor"
	return Step{Title: lang.T("install.step.iconCache"), MayFail: true, FuncNote: icons, Func: func() error {
		for _, name := range []string{"gtk-update-icon-cache", "gtk4-update-icon-cache"} {
			if path, err := exec.LookPath(name); err == nil {
				return exec.Command(path, "-f", "-q", "-t", icons).Run()
			}
		}
		return nil
	}}
}

// loginDesktop opens the app in the panel when somebody logs in.
func loginDesktop(app string) string {
	return `[Desktop Entry]
Type=Application
Name=Extra Blocker
Exec=` + app + ` --background
Icon=extrablocker
Terminal=false
NoDisplay=true
`
}

// desktopEntry is the app's menu entry, its comment in every language.
func desktopEntry(app string) string {
	var comments strings.Builder
	for _, code := range lang.Languages[1:] {
		fmt.Fprintf(&comments, "Comment[%s]=%s\n", code, lang.In(code).T("install.desktopComment"))
	}
	return `[Desktop Entry]
Type=Application
Name=Extra Blocker
Comment=` + lang.In("en").T("install.desktopComment") + `
` + comments.String() + `Exec=` + app + `
Icon=extrablocker
StartupWMClass=extrablocker-app
Categories=Utility;Network;
Terminal=false
`
}

func systemdUnit(daemon string) string {
	return `[Unit]
Description=Extra Blocker (DNS blocking)
After=network.target
Before=nss-lookup.target
Wants=nss-lookup.target

[Service]
ExecStart=` + daemon + ` run
Restart=always
RestartSec=2
TimeoutStopSec=30

[Install]
WantedBy=multi-user.target
`
}
