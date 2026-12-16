package update

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"extrablocker/files"
	"extrablocker/install"
	"extrablocker/service"
	"extrablocker/sysdns"
)

// The job that replaces the service has a name of its own in launchd, systemd and the
// Task Scheduler, so that it goes on when the service is stopped.
const (
	launchdJob  = "se.extrablocker.update"
	systemdJob  = "extrablocker-update"
	windowsJob  = "ExtraBlockerUpdate"
	jobFile     = "job.json"
	oldPrograms = "old"
)

type job struct {
	Version string `json:"version"`
	Package string `json:"package"` // the .pkg, or the unpacked folder
}

// launch starts `<program> finish-update <dir>`, outside the service.
func launch(program, dir string) error {
	switch runtime.GOOS {
	case "darwin":
		plist := filepath.Join(dir, launchdJob+".plist")
		if err := os.WriteFile(plist, []byte(launchdPlist(program, dir)), 0o644); err != nil {
			return err
		}
		_ = service.StopLaunchd(sysdns.ExecRunner{}, launchdJob, service.LaunchdWait) // one left from before
		_, err := command("/bin/launchctl", "bootstrap", "system", plist)
		return err
	case "windows":
		if _, err := command("schtasks.exe", "/Create", "/TN", windowsJob, "/TR", `"`+program+`" finish-update "`+dir+`"`,
			"/SC", "ONCE", "/ST", "00:00", "/RU", "SYSTEM", "/RL", "HIGHEST", "/F"); err != nil {
			return err
		}
		limits := service.TaskLimitsOff(windowsJob)
		_, _ = command(limits[0], limits[1:]...)
		_, err := command("schtasks.exe", "/Run", "/TN", windowsJob)
		return err
	}
	_, err := command("systemd-run", "--quiet", "--collect", "--unit="+systemdJob, program, "finish-update", dir)
	return err
}

func launchdPlist(program, dir string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>` + launchdJob + `</string>
	<key>ProgramArguments</key>
	<array><string>` + program + `</string><string>finish-update</string><string>` + dir + `</string></array>
	<key>RunAtLoad</key><true/>
	<key>LaunchOnlyOnce</key><true/>
	<key>StandardOutPath</key><string>/var/log/extrablockerd.log</string>
	<key>StandardErrorPath</key><string>/var/log/extrablockerd.log</string>
</dict>
</plist>
`
}

func command(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		err = fmt.Errorf("%s: %w: %s", filepath.Base(name), err, strings.TrimSpace(string(out)))
	}
	return string(out), err
}

// finisher is the job's steps, apart so that the tests can stand in for them.
type finisher struct {
	backup  func(to string) error
	install func(pkg string) error  // the new version. It fails unless the service answers
	restore func(from string) error // the old version again, the same way
	recover func() error            // without any version: the computer gets its DNS back
	out     io.Writer
}

// Finish is `extrablockerd finish-update <dir>`: it replaces the programs, and puts the
// old ones back if the new service does not answer. dir is the folder Updater prepared,
// which only root can write.
func Finish(dir string) error {
	if filepath.Clean(dir) != filepath.Clean(Folder(service.DefaultPaths())) {
		return errors.New("not the update folder: " + dir)
	}
	f := finisher{
		backup: func(to string) error { return install.Backup(runtime.GOOS, "", to) },
		install: func(pkg string) error {
			if runtime.GOOS == "darwin" {
				_, err := command("/usr/sbin/installer", "-pkg", pkg, "-target", "/")
				return err
			}
			return installFrom(pkg)
		},
		restore: installFrom,
		recover: func() error {
			_, err := service.Recover(runtime.GOOS, sysdns.ExecRunner{}, sysdns.For(runtime.GOOS))
			return err
		},
		out: os.Stdout,
	}
	err := f.run(dir)
	// The job takes itself away last. On a Mac that ends this program too.
	switch runtime.GOOS {
	case "windows":
		_, _ = command("schtasks.exe", "/Delete", "/TN", windowsJob, "/F")
	case "darwin":
		_, _ = command("/bin/launchctl", "bootout", "system/"+launchdJob)
	}
	return err
}

// installFrom installs the programs in a folder with their own installer. The browsers'
// policy stays as it is, since the person may have chosen to do without it.
func installFrom(dir string) error {
	cli := filepath.Join(dir, "extrablocker")
	if runtime.GOOS == "windows" {
		cli += ".exe"
	}
	_, err := command(cli, "install", "--from", dir, "--yes", "--no-open", "--no-browser-policy")
	return err
}

func (f finisher) run(dir string) error {
	var j job
	data, err := os.ReadFile(filepath.Join(dir, jobFile))
	if err == nil {
		err = json.Unmarshal(data, &j)
	}
	if err != nil {
		save(dir, j.Version, err)
		return err
	}
	// The app sees that the update is being installed before the service goes away.
	old := filepath.Join(dir, oldPrograms)
	if err = f.backup(old); err == nil {
		if err = f.install(j.Package); err != nil {
			fmt.Fprintf(f.out, "%s the update to %s failed, putting the old version back: %v\n", time.Now().Format(time.DateTime), j.Version, err)
			// The result is written first, for the old service to read when it starts.
			save(dir, j.Version, err)
			if rerr := f.restore(old); rerr != nil {
				err = fmt.Errorf("%w. The old version could not be put back: %v", err, rerr)
				if derr := f.recover(); derr != nil {
					err = fmt.Errorf("%w. The DNS could not be given back: %v", err, derr)
				}
				save(dir, j.Version, err)
				return err // the old programs stay in the folder
			}
		}
	}
	save(dir, j.Version, err)
	tidy(dir)
	return err
}

func save(dir, version string, err error) {
	r := result{Version: version, OK: err == nil}
	if err != nil {
		r.Error = err.Error()
	}
	data, _ := json.Marshal(r)
	_ = files.Write(filepath.Join(dir, resultFile), data, 0o600)
}

// tidy leaves only the result. Windows keeps the running program until the next update.
func tidy(dir string) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.Name() != resultFile {
			_ = os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
}
