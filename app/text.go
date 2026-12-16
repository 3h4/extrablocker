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
	Line    int      // where the first error is, from 1
	Lists   []string // the names of the lists in the text, without the DNS services
	Removed []string // the names of the lists that saving takes away
	Reasons []string // why saving needs the padlock, if it does
}

// ownLists are the names of the lists, without the DNS services that every policy has.
func ownLists(p core.Policy) []string {
	names := []string{}
	for _, l := range p.Lists {
		if l.Purpose != core.DNSPurpose {
			names = append(names, core.ListName(l.Name))
		}
	}
	return names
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
	next, wrong := core.ParseTextLines(text, p)
	check := TextCheck{Changed: true, Lists: ownLists(next)}
	if len(wrong) > 0 {
		check.Line = wrong[0].Line
		for _, e := range wrong {
			check.Errors = append(check.Errors, T("text.line", "n", e.Line, "problem", e.Problem))
		}
		return check
	}
	if core.RenderText(next) == core.RenderText(p) {
		check.Changed = false
		return check
	}
	for _, r := range core.UnlockReasons(p, next) {
		check.Reasons = append(check.Reasons, r.Text())
		if r.Kind == "list-removed" {
			check.Removed = append(check.Removed, core.ListName(r.List))
		}
	}
	return check
}

func (a *App) SaveText(text, original string) Result {
	lists := 0
	r := a.commit(func(p *core.Policy) error {
		// The comments follow the language, which may have changed since.
		if !core.SameText(core.RenderText(*p), original) {
			return errors.New(T("msg.stale"))
		}
		next, errs := core.ParseText(text, *p)
		if len(errs) > 0 {
			return errors.New(errs[0])
		}
		*p = next
		lists = len(ownLists(next))
		return nil
	}, "")
	if r.OK {
		r.Message = T("msg.textSaved", "n", lists)
	}
	return r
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
	if a.ctx == nil {
		return Result{} // the preview has no such dialog
	}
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
// CheckText says beforehand what is in it.
func (a *App) ImportText() TextFile {
	if a.ctx == nil {
		return TextFile{}
	}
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
