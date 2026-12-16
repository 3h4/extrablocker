package main

// The padlock. With the root service only an administrator can open it, through the
// system's own dialog. In development mode the app asks itself. Anyone may lock again.

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"extrablocker/service"
	"extrablocker/store"
)

func (a *App) Unlock() Result {
	if a.st == nil {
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
	if err := a.st.Unlock(); err != nil {
		return Result{Message: err.Error()}
	}
	return Result{OK: true, Message: T("msg.unlocked", "n", service.UnlockMinutes)}
}

func (a *App) Lock() Result {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.st == nil {
		return Result{Message: T("msg.noPolicy")}
	}
	if err := a.st.Lock(); err != nil {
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
	_, ok := a.st.(*store.Service)
	return !ok || store.DevMode()
}

// elevate runs a shell command as an administrator through the macOS dialog, which asks
// for an administrator's name and password, and returns what the command wrote.
func elevate(shell, prompt string) (string, error) {
	quote := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace
	script := `do shell script "` + quote(shell) + `" with administrator privileges with prompt "` +
		quote(prompt) + `"`
	out, err := exec.Command("/usr/bin/osascript", "-e", script).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// cancelled reports whether osascript's output says the dialog was cancelled.
func cancelled(out string) bool { return strings.Contains(out, "(-128)") }
