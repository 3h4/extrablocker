package main

// The padlock. With the root service only an administrator can open it, through the
// system's own dialog. In development mode the app asks itself. Anyone may lock again.

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"extrablocker/service"
	"extrablocker/store"
)

func (a *App) Unlock() Result {
	st := a.source()
	if st == nil {
		return Result{}
	}
	// With the root service, an administrator has to open the padlock: the system's own
	// dialog runs `extrablocker unlock` as an administrator. The app never sees a password.
	if !a.devAdmin() {
		if _, err := asAdmin(T("padlock.prompt", "n", service.UnlockMinutes), "unlock"); err != nil {
			return Result{Message: T("msg.unlockCancelled")}
		}
		return Result{OK: true, Message: T("msg.unlocked", "n", service.UnlockMinutes)}
	}
	// In development mode the interface has already asked, and the unlock is made as
	// the person.
	if err := st.Unlock(); err != nil {
		return Result{Message: err.Error()}
	}
	return Result{OK: true, Message: T("msg.unlocked", "n", service.UnlockMinutes)}
}

func (a *App) Lock() Result {
	a.mu.Lock()
	defer a.mu.Unlock()
	st := a.source()
	if st == nil {
		return Result{Message: T("msg.noPolicy")}
	}
	if err := st.Lock(); err != nil {
		return Result{Message: err.Error()}
	}
	return Result{OK: true, Message: T("msg.locked.again")}
}

// cliPath finds the extrablocker command: inside the app bundle, next to the app, or installed.
func cliPath() string {
	exe, _ := os.Executable()
	name := "extrablocker"
	if runtime.GOOS == "windows" {
		name = "extrablocker.exe"
	}
	for _, p := range []string{
		filepath.Join(filepath.Dir(exe), "..", "Resources", name),
		filepath.Join(filepath.Dir(exe), name),
		"/usr/local/bin/extrablocker",
	} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return name
}

// devAdmin reports whether nothing on the computer is at stake: no root service, or
// one in development mode. The interface then asks for an administrator in its own
// dialog, which accepts any name and password, even none, and keeps neither.
func (a *App) devAdmin() bool {
	_, ok := a.source().(*store.Service)
	return !ok || store.DevMode()
}

// elevate runs a shell command as an administrator through the macOS dialog, which asks
// for an administrator's name and password, and returns what the command wrote.
func elevate(shell, prompt string) (string, error) {
	script := "do shell script " + appleQuote(shell) + " with administrator privileges with prompt " + appleQuote(prompt)
	out, err := exec.Command("/usr/bin/osascript", "-e", script).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// shellQuote is s as one word to the shell, and appleQuote as a text in AppleScript.
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
func appleQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// cancelled reports whether the person said no in the system's own dialog. osascript says
// so in its output, and the others with a code: pkexec with 126, Windows with 1223.
func cancelled(out string, err error) bool {
	var exit interface{ ExitCode() int }
	return strings.Contains(out, "(-128)") || errors.As(err, &exit) && (exit.ExitCode() == 126 || exit.ExitCode() == 1223)
}
