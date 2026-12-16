package main

// The configuration file: every list as one text. What only blocks more is saved at once, what
// loosens needs the padlock, as everywhere else.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"extrablocker/core"
)

type TextCheck struct {
	Changed bool
	Errors  []string
	Reasons []string // why saving needs the padlock, if it does
}

func (a *App) Text() string {
	p, err := a.load()
	if err != nil {
		return ""
	}
	return core.RenderText(p)
}

// CheckText says what saving an edited text would do, while typing.
func (a *App) CheckText(text string) TextCheck {
	p, err := a.load()
	if err != nil {
		return TextCheck{}
	}
	next, errs := core.ParseText(text, p)
	if len(errs) > 0 {
		return TextCheck{Changed: true, Errors: errs}
	}
	if core.RenderText(next) == core.RenderText(p) {
		return TextCheck{}
	}
	check := TextCheck{Changed: true}
	for _, r := range core.UnlockReasons(p, next) {
		check.Reasons = append(check.Reasons, lang().texts.Reason(r))
	}
	return check
}

func (a *App) SaveText(text, original string) Result {
	return a.commit(func(p *core.Policy) error {
		// The comments follow the language, which may have changed since.
		if !core.SameText(core.RenderText(*p), original) {
			return errors.New(T("msg.stale"))
		}
		next, errs := core.ParseText(text, *p)
		if len(errs) > 0 {
			return errors.New(errs[0])
		}
		*p = next
		return nil
	}, T("msg.textSaved"))
}

// A configuration file bigger than this is not one.
const maxTextFile = 5 << 20

type TextFile struct {
	OK      bool
	Name    string // the file's name, for the warning
	Text    string
	Message string // why it could not be read, empty when the person cancelled
}

// ExportText saves the text in the box as a file the person chooses. It changes no
// blocking.
func (a *App) ExportText(text string) Result {
	path, err := wruntime.SaveFileDialog(a.ctx, wruntime.SaveDialogOptions{
		Title:           T("text.exportPick"),
		DefaultFilename: "Extra Blocker.txt",
		Filters:         []wruntime.FileFilter{{DisplayName: T("text.filter"), Pattern: "*.txt"}},
	})
	if err != nil {
		return Result{Message: err.Error()}
	}
	if path == "" {
		return Result{}
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		return Result{Message: err.Error()}
	}
	return Result{OK: true, Message: T("text.exported", "file", filepath.Base(path))}
}

// ImportText reads a file the person chooses. It only reads: the interface puts the
// text in the box, and saving goes through SaveText and its padlock like any edit.
func (a *App) ImportText() TextFile {
	path, err := wruntime.OpenFileDialog(a.ctx, wruntime.OpenDialogOptions{
		Title:   T("text.importPick"),
		Filters: []wruntime.FileFilter{{DisplayName: T("text.filter"), Pattern: "*.txt"}},
	})
	if err != nil {
		return TextFile{Message: err.Error()}
	}
	if path == "" {
		return TextFile{}
	}
	return readTextFile(path)
}

func readTextFile(path string) TextFile {
	info, err := os.Stat(path)
	if err != nil {
		return TextFile{Message: err.Error()}
	}
	if info.Size() > maxTextFile {
		return TextFile{Message: T("text.tooBig")}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return TextFile{Message: err.Error()}
	}
	if !utf8.Valid(data) {
		return TextFile{Message: T("text.notText")}
	}
	text := strings.TrimPrefix(string(data), "\ufeff")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return TextFile{OK: true, Name: filepath.Base(path), Text: text}
}
