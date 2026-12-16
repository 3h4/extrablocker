package service

import (
	"fmt"
	"os"
	"strings"
	"time"

	"extrablocker/locale/lang"
	"extrablocker/sysdns"
)

// Service names on each system, shared with the installer.
const (
	LaunchdLabel = "se.extrablocker.appd"
	LaunchdPlist = "/Library/LaunchDaemons/se.extrablocker.appd.plist"
	// LoginPlist opens the app in the menu bar when somebody logs in.
	LoginPlist = "/Library/LaunchAgents/se.extrablocker.app.plist"
	// LoginDesktop does the same on Linux, in the panel.
	LoginDesktop = "/etc/xdg/autostart/extrablocker.desktop"
	SystemdUnit  = "extrablocker.service"
	SystemdPath  = "/etc/systemd/system/" + SystemdUnit
	WindowsTask  = "ExtraBlocker"
)

const windowsProgram = "extrablockerd.exe"

// santaRules is where the service records its Santa rules. Tests point it elsewhere.
var santaRules = func(goos string) string { return PathsFor(goos).Santa }

// launchdHas says whether launchd has a job. One that is stopping is still there.
func launchdHas(run sysdns.Runner, label string) bool {
	_, err := run.Run(10*time.Second, "/bin/launchctl", "print", "system/"+label)
	return err == nil
}

// LaunchdWait is how long a job may take to stop. launchd ends the service itself after
// 30 seconds (ExitTimeOut).
const LaunchdWait = 35 * time.Second

// macAnchors is where pf keeps anchor files on a Mac. Tests replace it, so that the
// firewall on the computer they run on makes no difference.
var macAnchors = "/etc/pf.anchors/"

// StopLaunchd stops a job, if launchd has it, and waits until it is gone. launchctl
// bootout can return while the job still stops, with status 36 (operation now in
// progress), and launchd does not start it again before it is gone. So ask until then.
func StopLaunchd(run sysdns.Runner, label string, wait time.Duration) error {
	for end := time.Now().Add(wait); ; time.Sleep(200 * time.Millisecond) {
		_, err := run.Run(10*time.Second, "/bin/launchctl", "bootout", "system/"+label)
		stopping := err != nil && strings.Contains(err.Error(), "exit status 36")
		if !stopping && !launchdHas(run, label) {
			return nil
		}
		if time.Now().After(end) {
			return fmt.Errorf("%s did not stop within %v", label, wait)
		}
	}
}

// endTask ends the service on Windows. The Task Scheduler may ask it to close first and
// come back before it has, so its programs are ended too: the service, and the one that
// starts it again when it ends.
func endTask(run sysdns.Runner) {
	_, _ = run.Run(30*time.Second, "schtasks.exe", "/End", "/TN", WindowsTask)
	_, _ = run.Run(30*time.Second, "taskkill.exe", "/F", "/IM", windowsProgram)
}

// StopTask ends the service on Windows and waits until the Task Scheduler says so. It
// leaves a task that still runs as it is when asked to start it.
func StopTask(run sysdns.Runner, wait time.Duration) error {
	for end := time.Now().Add(wait); ; time.Sleep(200 * time.Millisecond) {
		endTask(run)
		state, _ := run.Run(30*time.Second, "powershell.exe", "-NoProfile", "-Command", "(Get-ScheduledTask -TaskName '"+WindowsTask+"').State")
		if strings.TrimSpace(state) != "Running" {
			return nil
		}
		if time.Now().After(end) {
			return fmt.Errorf("%s did not stop within %v", WindowsTask, wait)
		}
	}
}

// TaskLimitsOff is the command that takes away what the Task Scheduler gives every task:
// that it only starts on mains power, ends when the cable is pulled, and lasts three days.
func TaskLimitsOff(task string) []string {
	return []string{"powershell.exe", "-NoProfile", "-Command", "Set-ScheduledTask -TaskName '" + task + "' -Settings (New-ScheduledTaskSettingsSet" +
		" -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit ([TimeSpan]::Zero)) | Out-Null"}
}

// Recover is `extrablocker stop`, the way back to a working computer:
//
//  1. Stop the service, so nothing points DNS here again. The service gives the
//     DNS back itself when it is stopped.
//  2. Give every network service its saved DNS back, and automatic DNS to any that
//     still points here without a record.
//  3. Empty the firewall anchor, if one was ever installed. The DNS works from here on.
//  4. On a Mac the service may still be stopping, and may have pointed a network
//     service here at the last moment. When it is gone, look again, and remove the
//     Santa rules it added.
//  5. Report what is broken, afterwards.
//
// It needs no network, no socket and no healthy installation. It lasts until the
// next restart, when the service starts again. The report is put in words only when
// it is read, so the language is looked up after the DNS is back.
func Recover(goos string, run sysdns.Runner, sw sysdns.Switcher) (*Report, error) {
	r := &Report{}
	note := r.say
	stopping := false
	switch goos {
	case "darwin":
		stopping = launchdHas(run, LaunchdLabel)
		_, _ = run.Run(10*time.Second, "/bin/launchctl", "bootout", "system/"+LaunchdLabel)
	case "linux":
		if _, err := run.Run(30*time.Second, "systemctl", "stop", SystemdUnit); err == nil {
			note("stop.service")
		}
	case "windows":
		endTask(run)
	}

	err := r.giveBack(sw, true)
	switch goos {
	case "darwin":
		const anchor = "se.extrablocker"
		// Rules in use stop every other DNS, also when their file has gone.
		rules, _ := run.Run(20*time.Second, "/sbin/pfctl", "-a", anchor, "-s", "rules")
		if _, err := os.Stat(macAnchors + anchor); err == nil || strings.Contains(rules, "block") {
			if _, ferr := run.Run(20*time.Second, "/sbin/pfctl", "-a", anchor, "-F", "all"); ferr == nil {
				note("stop.anchor", "anchor", anchor)
			} else {
				note("stop.anchorFailed", "anchor", anchor, "error", ferr.Error())
			}
		}
	case "linux":
		if _, ferr := run.Run(10*time.Second, "nft", "delete", "table", "inet", "extrablocker"); ferr == nil {
			note("stop.table")
		}
	case "windows":
		if _, ferr := run.Run(30*time.Second, "powershell.exe", "-NoProfile", "-Command",
			"Remove-NetFirewallRule -Group 'ExtraBlocker' -ErrorAction SilentlyContinue"); ferr == nil {
			note("stop.rules")
		}
	}
	sw.FlushCaches()

	if stopping {
		if StopLaunchd(run, LaunchdLabel, LaunchdWait) == nil {
			note("stop.service")
		}
		err = r.giveBack(sw, false)
	}
	if goos == "darwin" {
		// The apps may start again, like the sites. The service puts the rules back
		// when it starts.
		if key, args := liftSanta(santaRules(goos), run); key != "" {
			note(key, args...)
		}
	}

	// Damage report, after DNS is back.
	var needed, missing []string
	switch goos {
	case "darwin":
		needed = []string{LaunchdPlist, "/usr/local/bin/extrablockerd"}
	case "linux":
		needed = []string{SystemdPath, "/usr/local/bin/extrablockerd"}
	}
	for _, p := range needed {
		if _, statErr := os.Stat(p); statErr != nil {
			missing = append(missing, p)
		}
	}
	if len(missing) > 0 {
		note("stop.broken", "paths", strings.Join(missing, ", "))
		note("stop.reinstall")
	} else {
		note("stop.restart")
	}
	return r, err
}

// Report is what Recover did, put in words when it is read.
type Report struct{ lines []func() string }

func (r *Report) say(key string, args ...any) {
	r.lines = append(r.lines, func() string { return lang.T(key, args...) })
}

// giveBack gives the DNS back and says how it went. The second time it only says what
// was left to do.
func (r *Report) giveBack(sw sysdns.Switcher, first bool) error {
	report, err := sw.Restore(true)
	if !report.Empty() || first && err == nil {
		r.lines = append(r.lines, report.Text)
	}
	if err != nil {
		r.lines = append(r.lines, func() string { return lang.T("stop.error", "error", err.Error()) })
	}
	return err
}

// Text is the report in the program's language (lang.Use), a line for each thing done.
func (r *Report) Text() string {
	var b strings.Builder
	for _, line := range r.lines {
		if s := strings.TrimRight(line(), "\n"); s != "" {
			b.WriteString(s + "\n")
		}
	}
	return b.String()
}
