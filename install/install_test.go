package install

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"extrablocker/core"
	"extrablocker/files"
	"extrablocker/locale/lang"
	"extrablocker/protect"
	"extrablocker/service"
)

func fakeRelease(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("#!/bin/sh\necho "+n+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func seedFile(t *testing.T) string {
	t.Helper()
	const export = `{"1. Distractions": {"enabled": "true", "type": "continuous", "web": ["youtube.com", "*.se"], "exceptions": ["smhi.se"]}}`
	path := filepath.Join(t.TempDir(), "export.ctbbl")
	if err := os.WriteFile(path, []byte(export), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// The network zones in config.json are the computer's own and survive a reinstall.
func TestReinstallKeepsNetworkZones(t *testing.T) {
	from := fakeRelease(t, "extrablocker", "extrablockerd")
	root := t.TempDir()
	paths := service.PathsFor("darwin")
	old := []byte(`{"resolver": {"networkZones": ["office.example.se"]}}`)
	if err := files.Write(stage(root, paths.Config), old, 0o644); err != nil {
		t.Fatal(err)
	}
	o := Options{GOOS: "darwin", Root: root, From: from, Seed: seedFile(t), NoBrowserPolicy: true}
	plan, err := Install(o)
	if err != nil {
		t.Fatal(err)
	}
	if err := Run(plan, o, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	cfg, err := service.LoadConfig(stage(root, paths.Config))
	if err != nil || len(cfg.Resolver.NetworkZones) != 1 || cfg.Resolver.NetworkZones[0] != "office.example.se" {
		t.Errorf("the network zones must survive a reinstall: %+v %v", cfg.Resolver, err)
	}
}

func TestStagedInstallAndUninstallOnMac(t *testing.T) {
	from := fakeRelease(t, "extrablocker", "extrablockerd")
	app := filepath.Join(from, "Extra Blocker.app", "Contents")
	_ = os.MkdirAll(filepath.Join(app, "MacOS"), 0o755)
	_ = os.WriteFile(filepath.Join(app, "Info.plist"), []byte("<plist/>"), 0o644)
	_ = os.WriteFile(filepath.Join(app, "MacOS", "ExtraBlocker"), []byte("bin"), 0o755)
	root := t.TempDir()
	o := Options{GOOS: "darwin", Root: root, From: from, Seed: seedFile(t)}
	plan, err := Install(o)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Run(plan, o, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	at := func(p string) string { return stage(root, p) }
	for _, p := range []string{"/usr/local/bin/extrablocker", "/usr/local/bin/extrablockerd"} {
		info, err := os.Stat(at(p))
		if err != nil || info.Mode().Perm() != 0o755 {
			t.Errorf("%s: %v %v", p, err, info)
		}
	}
	if _, err := os.Stat(at("/Applications/Extra Blocker.app/Contents/MacOS/ExtraBlocker")); err != nil {
		t.Error("the app must be copied")
	}
	plist := at(service.LaunchdPlist)
	if _, err := os.Stat("/usr/bin/plutil"); err == nil {
		if res, err := exec.Command("/usr/bin/plutil", "-lint", plist).CombinedOutput(); err != nil {
			t.Errorf("plist: %s", res)
		}
	}
	data, _ := os.ReadFile(plist)
	if !strings.Contains(string(data), "<string>/usr/local/bin/extrablockerd</string><string>run</string>") {
		t.Errorf("plist content:\n%s", data)
	}
	login := at(service.LoginPlist)
	if _, err := os.Stat("/usr/bin/plutil"); err == nil {
		if res, err := exec.Command("/usr/bin/plutil", "-lint", login).CombinedOutput(); err != nil {
			t.Errorf("login plist: %s", res)
		}
	}
	if data, _ := os.ReadFile(login); !strings.Contains(string(data), "<string>/Applications/Extra Blocker.app</string><string>--args</string><string>--background</string>") {
		t.Errorf("login plist content:\n%s", data)
	}
	paths := service.PathsFor("darwin")
	installation, err := os.ReadFile(at(paths.Installation))
	if err != nil || len(strings.TrimSpace(string(installation))) == 0 {
		t.Errorf("an installation must be told from the next: %q %v", installation, err)
	}
	cfg, err := service.LoadConfig(at(paths.Config))
	if err != nil || len(cfg.Resolver.Upstreams) == 0 {
		t.Errorf("config: %+v %v", cfg, err)
	}
	var pol core.Policy
	raw, _ := os.ReadFile(at(paths.Policy))
	if err := json.Unmarshal(raw, &pol); err != nil {
		t.Fatal(err)
	}
	if problems := core.Validate(pol); len(problems) > 0 || core.FindDNSList(&pol) == nil || len(pol.Lists[0].Blocks) != 2 {
		t.Errorf("seeded policy: %v %+v", problems, pol.Lists)
	}
	if !strings.Contains(out.String(), "test folder: /bin/launchctl bootstrap system") {
		t.Errorf("commands must only be listed in a staging folder:\n%s", out.String())
	}
	// A new installation is open until the first lock.
	trusted := func(string) bool { return true }
	unlock := service.Paths{Unlock: at(paths.Unlock)}
	if until, open := service.ReadUnlock(unlock, trusted); !open || !until.IsZero() {
		t.Errorf("a new installation must be open until the first lock: %v %v", open, until)
	}
	// Installing again keeps the policy that is there, and a locked padlock locked.
	if err := service.ClearUnlock(unlock); err != nil {
		t.Fatal(err)
	}
	plan2, _ := Install(o)
	for _, s := range plan2.Steps {
		if s.Path == paths.Installation {
			t.Error("installing again must stay the same installation")
		}
		if s.Path == paths.Unlock {
			t.Error("installing again must never open the padlock")
		}
	}
	if !strings.Contains(plan2.Text(), "The policy that is already there is kept: "+paths.Policy) {
		t.Error("a second install must keep the policy")
	}
	// The service goes on with its copy when the policy itself is gone. So must this.
	if err := os.Rename(at(paths.Policy), at(paths.PolicyCopy)); err != nil {
		t.Fatal(err)
	}
	plan3, err := Install(o)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range plan3.Steps {
		if s.Path == paths.Policy || s.Path == paths.Unlock {
			t.Errorf("a policy that is only there as a copy must be kept, and the padlock locked: %s", s.Path)
		}
	}
	if !strings.Contains(plan3.Text(), "The policy that is already there is kept: "+paths.PolicyCopy) {
		t.Error("the plan must say what it keeps")
	}

	un, err := Uninstall(Options{GOOS: "darwin", Root: root, Purge: true}, func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := Run(un, Options{GOOS: "darwin", Root: root}, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	for _, p := range []string{"/usr/local/bin/extrablocker", "/usr/local/bin/extrablockerd", service.LaunchdPlist, paths.Dir, "/Applications/Extra Blocker.app"} {
		if _, err := os.Stat(at(p)); !os.IsNotExist(err) {
			t.Errorf("%s should be gone", p)
		}
	}
	if !strings.Contains(un.Text(), "Give the DNS back") || un.Steps[0].Func == nil {
		t.Error("uninstalling starts by giving DNS back")
	}
}

func TestPlansForLinuxAndWindows(t *testing.T) {
	linux, err := Install(Options{GOOS: "linux", From: fakeRelease(t, "extrablocker", "extrablockerd")})
	if err != nil {
		t.Fatal(err)
	}
	text := linux.Text()
	for _, want := range []string{"/etc/systemd/system/extrablocker.service", "systemctl enable extrablocker.service", "/var/lib/extrablocker/config.json", "sudo extrablocker stop"} {
		if !strings.Contains(text, want) {
			t.Errorf("linux plan lacks %q:\n%s", want, text)
		}
	}
	if !strings.Contains(systemdUnit("/usr/local/bin/extrablockerd"), "ExecStart=/usr/local/bin/extrablockerd run") {
		t.Error("unit")
	}
	win, err := Install(Options{GOOS: "windows", From: fakeRelease(t, "extrablocker.exe", "extrablockerd.exe")})
	if err != nil {
		t.Fatal(err)
	}
	text = win.Text()
	// The task runs keep, since nothing else there starts the service again after a crash.
	for _, want := range []string{`"C:\Program Files\ExtraBlocker\extrablockerd.exe" keep /SC ONSTART /RU SYSTEM`, "*S-1-5-32-545:(OI)(CI)RX", `C:\ProgramData\ExtraBlocker\config.json`,
		"-AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit ([TimeSpan]::Zero)"} {
		if !strings.Contains(text, want) {
			t.Errorf("windows plan lacks %q:\n%s", want, text)
		}
	}
	if _, err := Install(Options{GOOS: "linux", From: t.TempDir()}); err == nil {
		t.Error("a missing program must stop the plan")
	}
}

// Without the app nothing would remind the person to lock, so it is locked at once.
func TestLockedAtOnceWithoutTheApp(t *testing.T) {
	plan, err := Install(Options{GOOS: "darwin", Root: t.TempDir(), From: fakeRelease(t, "extrablocker", "extrablockerd"), Seed: seedFile(t)})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range plan.Steps {
		if s.Path == service.PathsFor("darwin").Unlock {
			t.Error("open without the app")
		}
	}
}

// A Linux without WebKitGTK gets the command and the service, says why there is no app,
// and is locked at once.
func TestLinuxWithoutWebKitLeavesTheAppOut(t *testing.T) {
	had := hasWebKit
	defer func() { hasWebKit = had }()
	for _, has := range []bool{true, false} {
		hasWebKit = func() bool { return has }
		plan, err := Install(Options{GOOS: "linux", Root: t.TempDir(), From: fakeRelease(t, "extrablocker", "extrablockerd", "extrablocker-app"), Seed: seedFile(t)})
		if err != nil {
			t.Fatal(err)
		}
		app, open := false, false
		for _, s := range plan.Steps {
			app = app || s.Path == "/usr/local/bin/extrablocker-app"
			open = open || s.Path == service.PathsFor("linux").Unlock
		}
		if app != has || open != has || strings.Contains(plan.Text(), "WebKitGTK") == has {
			t.Errorf("WebKit %v: app %v, open %v\n%s", has, app, open, plan.Text())
		}
	}
}

func TestRefusesAProgramFolderOthersCanWrite(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root owns the folder here")
	}
	dir := t.TempDir() // owned by the person running the test, not root
	if err := rootOnly("", dir); err == nil {
		t.Error("a folder the daily account owns must be refused")
	}
}

func TestBrowserPolicyAndAppPerSystem(t *testing.T) {
	// macOS: the profile is written and opened for approval, unless asked not to.
	from := fakeRelease(t, "extrablocker", "extrablockerd")
	root := t.TempDir()
	o := Options{GOOS: "darwin", Root: root, From: from, Seed: seedFile(t)}
	plan, err := Install(o)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan.Text(), "Open the profile so that you can approve it") || !strings.Contains(plan.Text(), "System Settings") {
		t.Errorf("mac plan lacks the profile:\n%s", plan.Text())
	}
	var out bytes.Buffer
	if err := Run(plan, o, &out); err != nil {
		t.Fatal(err)
	}
	profile := stage(root, "/Library/Application Support/ExtraBlocker/protect/extrablocker-dns.mobileconfig")
	if data, err := os.ReadFile(profile); err != nil || !strings.Contains(string(data), "DnsOverHttpsMode") {
		t.Errorf("profile: %v", err)
	}
	if _, err := os.Stat("/usr/bin/plutil"); err == nil {
		if res, err := exec.Command("/usr/bin/plutil", "-lint", profile).CombinedOutput(); err != nil {
			t.Errorf("profile: %s", res)
		}
	}
	o.NoBrowserPolicy = true
	if plan, _ := Install(o); strings.Contains(plan.Text(), "profilen") {
		t.Error("--no-browser-policy must leave the browsers alone")
	}

	// Linux: policy files, the app with a menu entry, and someone else's Firefox policy
	// left alone, before and after.
	lfrom := fakeRelease(t, "extrablocker", "extrablockerd", "extrablocker-app", "extrablocker.png")
	lroot := t.TempDir()
	firefox := stage(lroot, "/etc/firefox/policies/policies.json")
	_ = os.MkdirAll(filepath.Dir(firefox), 0o755)
	_ = os.WriteFile(firefox, []byte(`{"policies": {"DisableTelemetry": true}}`), 0o644)
	had := hasWebKit
	hasWebKit = func() bool { return true }
	defer func() { hasWebKit = had }()
	lo := Options{GOOS: "linux", Root: lroot, From: lfrom}
	lplan, err := Install(lo)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(lplan.Text(), "is already there with other content") {
		t.Errorf("an existing Firefox policy must be named:\n%s", lplan.Text())
	}
	out.Reset()
	if err := Run(lplan, lo, &out); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(firefox); !strings.Contains(string(data), "DisableTelemetry") {
		t.Error("someone else's Firefox policy was overwritten")
	}
	if _, err := os.Stat(stage(lroot, "/etc/opt/chrome/policies/managed/extrablocker.json")); err != nil {
		t.Error("the Chrome policy must be written")
	}
	entry, err := os.ReadFile(stage(lroot, "/usr/share/applications/extrablocker.desktop"))
	if err != nil || !strings.Contains(string(entry), "Exec=/usr/local/bin/extrablocker-app") {
		t.Errorf("menu entry: %v %s", err, entry)
	}
	if _, err := os.Stat(stage(lroot, "/usr/share/icons/hicolor/256x256/apps/extrablocker.png")); err != nil {
		t.Error("the icon must be installed")
	}
	if !strings.Contains(string(entry), "StartupWMClass=extrablocker-app\n") || !strings.Contains(lplan.Text(), "Have the desktop find the icon") {
		t.Error("the desktop must find the icon, for the window and in the menu")
	}
	login, err := os.ReadFile(stage(lroot, service.LoginDesktop))
	if err != nil || !strings.Contains(string(login), "Exec=/usr/local/bin/extrablocker-app --background\n") {
		t.Errorf("login entry: %v %s", err, login)
	}
	un, _ := Uninstall(Options{GOOS: "linux", Root: lroot}, func() error { return nil })
	if !strings.Contains(un.Text(), "extrablocker.desktop") || !strings.Contains(un.Text(), "only if the file is still Extra Blocker's") {
		t.Errorf("linux uninstall:\n%s", un.Text())
	}
	if !slices.ContainsFunc(un.Steps, func(s Step) bool { return s.Path == service.LoginDesktop && s.Remove }) {
		t.Error("the login entry must go too")
	}
	ours := stage(lroot, "/etc/opt/chrome/policies/managed/extrablocker.json")
	data, _ := os.ReadFile(ours)
	if err := removeIfOurs(firefox, string(data)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(firefox); err != nil {
		t.Error("removeIfOurs must leave a file with other content")
	}
	if err := removeIfOurs(ours, string(data)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ours); !os.IsNotExist(err) {
		t.Error("removeIfOurs must remove ExtraBlocker's own file")
	}

	// Windows: the app in Program Files, a Start menu shortcut, the registry policy.
	wplan, err := Install(Options{GOOS: "windows", From: fakeRelease(t, "extrablocker.exe", "extrablockerd.exe", "extrablocker-app.bin")})
	if err != nil {
		t.Fatal(err)
	}
	text := wplan.Text()
	for _, want := range []string{`C:\Program Files\ExtraBlocker\Extra Blocker.exe`, "Start menu", "Extra Blocker.lnk", "browser-policy.ps1"} {
		if !strings.Contains(text, want) {
			t.Errorf("windows plan lacks %q:\n%s", want, text)
		}
	}
}

func TestWindowsProgramNamesAreDistinct(t *testing.T) {
	l := layoutFor("windows")
	if strings.EqualFold(l.cli, l.app) || strings.EqualFold(l.cli, l.daemon) || strings.EqualFold(l.app, l.daemon) {
		t.Fatal("Windows program paths must be distinct even on a case-insensitive filesystem")
	}
}

// On a Mac the app is opened last and then shows the profile. Without the app the
// installer opens the profile, and with NoOpen neither.
func TestOpensTheAppAfterInstalling(t *testing.T) {
	const app, profile = "Open the app, which shows", "Open the profile so that"
	for _, c := range []struct {
		name         string
		files        []string
		noOpen       bool
		app, profile bool
	}{
		{"with the app", []string{"extrablocker", "extrablockerd", "Extra Blocker.app"}, false, true, false},
		{"without the app", []string{"extrablocker", "extrablockerd"}, false, false, true},
		{"no open", []string{"extrablocker", "extrablockerd", "Extra Blocker.app"}, true, false, false},
	} {
		plan, err := Install(Options{GOOS: "darwin", Root: t.TempDir(), From: fakeRelease(t, c.files...), Seed: seedFile(t), NoOpen: c.noOpen})
		if err != nil {
			t.Fatal(err)
		}
		text := plan.Text()
		if strings.Contains(text, app) != c.app || strings.Contains(text, profile) != c.profile {
			t.Errorf("%s:\n%s", c.name, text)
		}
		if last := plan.Steps[len(plan.Steps)-1].Title; c.app && !strings.HasPrefix(last, app) {
			t.Errorf("%s: the app must be opened last, not %q", c.name, last)
		}
	}
	if got := strings.Join(openAppArgs("/A.app", "sv"), " "); got != "/A.app --args --lang=sv" {
		t.Error(got)
	}
}

// A copy of the installed programs can be installed again: how a failed update is undone.
func TestBackupCanBeInstalledAgain(t *testing.T) {
	for goos, names := range map[string][]string{
		"linux":   {"extrablocker", "extrablockerd"},
		"windows": {"extrablocker.exe", "extrablockerd.exe", "extrablocker-app.bin"},
		"darwin":  {"extrablocker", "extrablockerd"},
	} {
		from, root, old := fakeRelease(t, names...), t.TempDir(), filepath.Join(t.TempDir(), "old")
		if goos == "darwin" {
			_ = os.MkdirAll(filepath.Join(from, "Extra Blocker.app", "Contents"), 0o755)
		}
		o := Options{GOOS: goos, Root: root, From: from, NoBrowserPolicy: true, NoOpen: true}
		plan, err := Install(o)
		if err != nil {
			t.Fatal(err)
		}
		if err := Run(plan, o, &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
		if err := Backup(goos, root, old); err != nil {
			t.Fatalf("%s: %v", goos, err)
		}
		for _, n := range names {
			a, _ := os.ReadFile(filepath.Join(from, n))
			b, _ := os.ReadFile(filepath.Join(old, n))
			if len(a) == 0 || !bytes.Equal(a, b) {
				t.Errorf("%s: %s is not in the copy", goos, n)
			}
		}
		o.From = old
		if plan, err = Install(o); err != nil {
			t.Fatalf("%s: %v", goos, err)
		}
		if err := Run(plan, o, &bytes.Buffer{}); err != nil {
			t.Fatalf("%s: %v", goos, err)
		}
		if goos == "darwin" && !exists(stage(root, "/Applications/Extra Blocker.app/Contents")) {
			t.Error("the app did not come back")
		}
	}
}

// The Mac package's script passes on that the installation failed, and takes the programs it
// installs from away either way.
func TestMacPackageCleansUpAfterItself(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh here")
	}
	script, err := os.ReadFile("../packaging/macos/scripts/postinstall")
	if err != nil {
		t.Fatal(err)
	}
	const folder = "/Library/Application Support/ExtraBlocker/installer.noindex"
	if strings.Count(string(script), folder) != 1 {
		t.Fatal("the script names the folder in one place")
	}
	for want, line := range []string{"--no-open", "", ""} {
		dir := filepath.Join(t.TempDir(), "with a space")
		_ = os.MkdirAll(dir, 0o755)
		said := dir + ".txt"
		fake := fmt.Sprintf("#!/bin/sh\necho \"$@\" > '%s'\nexit %d\n", said, want)
		if err := os.WriteFile(filepath.Join(dir, "extrablocker"), []byte(fake), 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(sh, "-c", strings.Replace(string(script), folder, dir, 1))
		cmd.Env = append(os.Environ(), "COMMAND_LINE_INSTALL="+line)
		_ = cmd.Run()
		if got := cmd.ProcessState.ExitCode(); got != want {
			t.Errorf("the installer gave %d, the script %d", want, got)
		}
		if exists(dir) {
			t.Errorf("the programs are left after %d", want)
		}
		if got, _ := os.ReadFile(said); strings.TrimSpace(string(got)) != strings.TrimSpace("install --from "+dir+" --yes "+line) {
			t.Errorf("ran: %s", got)
		}
	}
}

// Start brings the service back after `extrablocker stop`: started, then waited for.
func TestStartAfterStop(t *testing.T) {
	for goos, want := range map[string]string{
		"darwin":  "/bin/launchctl bootstrap system " + service.LaunchdPlist,
		"linux":   "systemctl restart " + service.SystemdUnit,
		"windows": "schtasks.exe /Run /TN " + service.WindowsTask,
	} {
		steps := Start(goos).Steps
		n := len(steps)
		if n < 2 || strings.Join(steps[n-2].Command, " ") != want || steps[n-2].MayFail || steps[n-1].Func == nil {
			t.Errorf("%s: %+v", goos, steps)
		}
		for _, s := range steps[:n-2] {
			if !s.MayFail {
				t.Errorf("%s: stopping what may not run must not end the start: %+v", goos, s)
			}
		}
	}
}

// launchctl bootout and schtasks /End return while the service still stops. launchd refuses
// to start it until it is gone, and the Task Scheduler does nothing. Installing again and
// starting after a stop would fail.
func TestWaitsForTheOldService(t *testing.T) {
	for goos, words := range map[string]struct{ files, stop, start string }{
		"darwin":  {"extrablocker extrablockerd", "bootout", "bootstrap"},
		"windows": {"extrablocker.exe extrablockerd.exe", "/End", "/Run"},
	} {
		plan, err := Install(Options{GOOS: goos, Root: t.TempDir(), From: fakeRelease(t, strings.Fields(words.files)...), Seed: seedFile(t)})
		if err != nil {
			t.Fatal(err)
		}
		for name, steps := range map[string][]Step{"install": plan.Steps, "start": Start(goos).Steps} {
			stop := slices.IndexFunc(steps, func(s Step) bool { return slices.Contains(s.Command, words.stop) })
			start := slices.IndexFunc(steps, func(s Step) bool { return slices.Contains(s.Command, words.start) })
			if stop < 0 || start < stop || steps[stop].Func == nil || !steps[stop].MayFail {
				t.Errorf("%s %s: starts the service without waiting for the old one", goos, name)
			}
		}
	}
}

// An open app holds its file on Windows, and would stay with nothing behind it. The app
// that uninstalls stays to say that it is done.
func TestUninstallQuitsTheAppOnWindows(t *testing.T) {
	for _, keep := range []bool{false, true} {
		plan, err := Uninstall(Options{GOOS: "windows", Root: t.TempDir(), KeepApp: keep}, func() error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(plan.Text(), "taskkill.exe /F /IM Extra Blocker.exe") == keep {
			t.Errorf("keep is %v:\n%s", keep, plan.Text())
		}
	}
}

// The app is found in a release and in dist, where Spotlight does not see it.
func TestFindsTheAppWhereBuildPutsIt(t *testing.T) {
	for goos, name := range map[string]string{"darwin": "Extra Blocker.app", "windows": "extrablocker-app.bin"} {
		dir, l := t.TempDir(), layoutFor(goos)
		if findApp(dir, l) != "" {
			t.Errorf("%s: no app yet", goos)
		}
		for _, p := range []string{filepath.Join(dir, "apps.noindex", name), filepath.Join(dir, name)} {
			if err := os.MkdirAll(p, 0o755); err != nil {
				t.Fatal(err)
			}
			if got := findApp(dir, l); got != p {
				t.Errorf("%s: %s, want %s", goos, got, p)
			}
		}
	}
}

// An installed firewall goes with the rest. Its job loads the rules at every start, and
// without Extra Blocker they would leave the computer without DNS.
func TestUninstallTakesTheFirewallAway(t *testing.T) {
	root := t.TempDir()
	job, files := protect.MacFirewallFiles()
	for _, p := range files {
		if err := os.MkdirAll(filepath.Dir(stage(root, p)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(stage(root, p), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, purge := range []bool{false, true} {
		plan, err := Uninstall(Options{GOOS: "darwin", Root: root, Purge: purge}, func() error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		stopped := -1
		for i, s := range plan.Steps {
			if strings.Join(s.Command, " ") == "/bin/launchctl bootout system "+job {
				stopped = i
			}
			if s.Remove && s.Path == job && (stopped < 0 || stopped > i) {
				t.Error("the job is stopped before its file is removed")
			}
		}
		if stopped < 0 && !purge {
			t.Errorf("the firewall's job is not stopped:\n%s", plan.Text())
		}
		if err := Run(plan, Options{GOOS: "darwin", Root: root}, io.Discard); err != nil {
			t.Fatal(err)
		}
		for _, p := range files {
			if exists(stage(root, p)) {
				t.Errorf("purge=%v leaves %s", purge, p)
			}
		}
		// Without a firewall there is nothing of it in the plan.
		if purge && strings.Contains(plan.Text(), "se.extrablocker.pf") {
			t.Errorf("no firewall, yet:\n%s", plan.Text())
		}
	}
}

func TestUninstallTakesTheLinuxFirewallAway(t *testing.T) {
	root := t.TempDir()
	unit, files, folder := protect.LinuxFirewallFiles()
	for _, installed := range []bool{false, true} {
		if installed {
			for _, p := range files {
				if err := os.MkdirAll(filepath.Dir(stage(root, p)), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(stage(root, p), []byte("x"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
		}
		plan, err := Uninstall(Options{GOOS: "linux", Root: root}, func() error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(plan.Text(), "systemctl disable --now "+unit) != installed {
			t.Errorf("installed is %v, the plan:\n%s", installed, plan.Text())
		}
		// Its folder is empty once the files are gone, and is not left behind either.
		removed, emptied := 0, false
		for _, s := range plan.Steps {
			if s.Remove && (s.Path == files[0] || s.Path == files[1]) {
				removed++
			}
			emptied = emptied || removed == len(files) && strings.Join(s.Command, " ") == "rmdir "+folder
		}
		if (removed == len(files)) != installed || emptied != installed {
			t.Errorf("installed is %v, but %d files are removed, and the folder: %v", installed, removed, emptied)
		}
	}
}

// Where a browser is not installed, its folder is there for the policy file only. One that
// holds anything else is the browser's or somebody's, and stays as it is without the file.
func TestUninstallTakesTheBrowsersFoldersAway(t *testing.T) {
	for _, c := range []struct{ name, path, other, left string }{
		{"Chrome is not installed", "etc/opt/chrome/policies/managed/extrablocker.json", "", "etc/opt"},
		{"Firefox is not installed", "etc/firefox/policies/policies.json", "", "etc"},
		{"another policy", "etc/chromium/policies/managed/extrablocker.json", "etc/chromium/policies/managed/work.json", "etc/chromium/policies/managed"},
		{"the browser's own files", "etc/chromium/policies/managed/extrablocker.json", "etc/chromium/master_preferences", "etc/chromium/policies/managed"},
	} {
		root := t.TempDir()
		at := func(p string) string { return filepath.Join(root, filepath.FromSlash(p)) }
		put := func(p, content string) {
			t.Helper()
			if err := files.Write(at(p), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.MkdirAll(at("etc/opt"), 0o755); err != nil {
			t.Fatal(err)
		}
		if c.other != "" {
			put(c.other, "theirs")
		}
		put(c.path, "changed")
		if err := removeIfOurs(at(c.path), "ours"); err != nil || !exists(at(c.path)) {
			t.Errorf("%s: a file somebody has changed must stay: %v", c.name, err)
		}
		put(c.path, "ours")
		if err := removeIfOurs(at(c.path), "ours"); err != nil || exists(at(c.path)) {
			t.Errorf("%s: the file is left: %v", c.name, err)
		}
		if c.other != "" && !exists(at(c.other)) {
			t.Errorf("%s: %s is gone", c.name, c.other)
		}
		// The folder nearest to the file that is still there.
		dir := filepath.Dir(at(c.path))
		for !exists(dir) {
			dir = filepath.Dir(dir)
		}
		if dir != at(c.left) {
			t.Errorf("%s: %s is left, want %s", c.name, dir, at(c.left))
		}
		if err := removeIfOurs(at(c.path), "ours"); err != nil {
			t.Errorf("%s: again: %v", c.name, err)
		}
	}

	// Somebody lets Brave use Chromium's folder.
	etc := t.TempDir()
	if err := files.Write(filepath.Join(etc, "chromium/policies/managed/extrablocker.json"), []byte("ours"), 0o644); err != nil {
		t.Fatal(err)
	}
	brave := filepath.Join(etc, "brave")
	if err := os.Symlink("chromium", brave); err != nil {
		t.Skip("no links here:", err) // Windows wants a right for it
	}
	file := filepath.Join(brave, "policies/managed/extrablocker.json")
	if err := removeIfOurs(file, "ours"); err != nil || exists(file) || !exists(filepath.Dir(file)) {
		t.Errorf("the file goes and the link with its folders stays: %v", err)
	}
}

// TestStaysOpen is the program TestQuitsTheOpenApp opens. On its own it does nothing.
func TestStaysOpen(t *testing.T) {
	if os.Getenv("EXTRABLOCKER_STAYS_OPEN") != "" {
		time.Sleep(time.Minute)
	}
}

// Installing again ends the installed app only, and uninstalling every copy.
func TestQuitsTheOpenApp(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("an app is a folder on a Mac only")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	open := func(app string) chan error {
		program := appProgram(app)
		if err := os.MkdirAll(filepath.Dir(program), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := copyAny(self, program, 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(program, "-test.run=TestStaysOpen")
		cmd.Env = append(os.Environ(), "EXTRABLOCKER_STAYS_OPEN=1")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		t.Cleanup(func() { _ = cmd.Process.Kill() })
		return done
	}
	root := t.TempDir()
	app, other := filepath.Join(root, "Applications", "Extra Blocker.app"), filepath.Join(root, "dist", "Extra Blocker.app")
	ended, development := open(app), open(other)
	time.Sleep(300 * time.Millisecond)
	// Only the test's own copies, whatever else is open on this computer.
	inTest := func(program string) bool { return anyApp(program) && strings.Contains(program, root) }
	installed := func(program string) bool { return inTest(program) && strings.HasSuffix(program, appProgram(app)) }
	gone := func(done chan error, within time.Duration) bool {
		select {
		case <-done:
			return true
		case <-time.After(within):
			return false
		}
	}
	if err := quitPrograms(installed, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if !gone(ended, 5*time.Second) {
		t.Error("the installed app is still open")
	}
	if gone(development, 300*time.Millisecond) {
		t.Error("installing again ended the copy in another folder too")
	}
	if err := quitPrograms(inTest, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if !gone(development, 5*time.Second) {
		t.Error("uninstalling left the copy in another folder open")
	}
	if err := quitPrograms(inTest, 5*time.Second); err != nil {
		t.Errorf("no app open is no problem: %v", err)
	}
}

// The app is quit before it is removed or opened again. Not when nothing opens it
// afterwards, as in an update, where the app starts itself again.
func TestWhenTheAppIsQuit(t *testing.T) {
	root := t.TempDir()
	l := layoutFor("darwin")
	if err := os.MkdirAll(stage(root, l.app), 0o755); err != nil {
		t.Fatal(err)
	}
	from := t.TempDir()
	for _, n := range []string{"extrablocker", "extrablockerd"} {
		if err := os.WriteFile(filepath.Join(from, n), []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	quitBefore := func(p Plan, next string) string {
		for i, s := range p.Steps {
			if s.Title == lang.T("install.step.quitApp") {
				if p.Steps[i+1].Title != lang.T(next) {
					return "followed by " + p.Steps[i+1].Title
				}
				return "yes"
			}
		}
		return "no"
	}
	for _, c := range []struct {
		keep bool
		want string
	}{{false, "yes"}, {true, "yes"}} {
		p, err := Uninstall(Options{GOOS: "darwin", Root: root, KeepApp: c.keep}, func() error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		if got := quitBefore(p, "install.step.removeApp"); got != c.want {
			t.Errorf("uninstall, keep=%v: %s, want %s", c.keep, got, c.want)
		}
	}
	for _, c := range []struct {
		noOpen bool
		want   string
	}{{false, "yes"}, {true, "no"}} {
		p, err := Install(Options{GOOS: "darwin", Root: root, From: from, NoOpen: c.noOpen})
		if err != nil {
			t.Fatal(err)
		}
		if got := quitBefore(p, "install.step.openApp"); got != c.want {
			t.Errorf("install, no open=%v: %s, want %s", c.noOpen, got, c.want)
		}
	}
}
