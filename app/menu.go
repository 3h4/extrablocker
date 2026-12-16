package main

// The window's menu: the app menu on macOS, Edit (without it copy and paste do not
// work in text fields on macOS), View with the two layouts and the appearance, and Help
// with updates and uninstalling. The texts of View and Help follow the language the
// interface chooses (SetLanguage). The app menu and Edit are Wails' own and stay in
// English, and the About box keeps the computer's language, since Wails writes it once
// when the window opens.

import (
	"context"
	"runtime"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/menu"
	"github.com/wailsapp/wails/v2/pkg/menu/keys"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

type windowMenu struct {
	mu     sync.Mutex
	texts  map[*menu.MenuItem]string // the items with a text of ours, by its key
	themes map[string]*menu.MenuItem // the appearances, by name, see theme.go
	remove *menu.MenuItem            // Uninstall, off while locked
}

// newMenu builds the menu in the language in use.
func (a *App) newMenu() *menu.Menu {
	a.menu.mu.Lock()
	defer a.menu.mu.Unlock()
	a.menu.texts = map[*menu.MenuItem]string{}
	root := menu.NewMenu()
	if runtime.GOOS == "darwin" {
		root.Append(menu.AppMenu())
	}
	root.Append(menu.EditMenu())
	view := menu.NewMenu()
	root.Append(a.menu.label(menu.SubMenu(T("menu.view"), view), "menu.view"))
	if hasShield {
		open := view.AddText(T("tray.open"), keys.CmdOrCtrl("o"), func(_ *menu.CallbackData) { a.showDesktop() })
		a.menu.label(open, "tray.open")
		view.AddSeparator()
	}
	layout := func(name string) menu.Callback {
		return func(_ *menu.CallbackData) { wruntime.EventsEmit(a.ctx, "layout", name) }
	}
	a.menu.label(view.AddText(T("menu.lists"), keys.CmdOrCtrl("1"), layout("lists")), "menu.lists")
	a.menu.label(view.AddText(T("menu.pages"), keys.CmdOrCtrl("2"), layout("pages")), "menu.pages")
	view.AddSeparator()
	a.addThemeMenu(view)
	help := menu.NewMenu()
	root.Append(a.menu.label(menu.SubMenu(T("menu.help"), help), "menu.help"))
	ask := func(action string) menu.Callback {
		return func(_ *menu.CallbackData) { wruntime.EventsEmit(a.ctx, "shield", action, "") }
	}
	a.menu.label(help.AddText(T("menu.update"), nil, ask("update")), "menu.update")
	help.AddSeparator()
	a.menu.remove = a.menu.label(help.AddText(T("menu.uninstall"), nil, ask("uninstall")), "menu.uninstall")
	a.menu.remove.Disabled = true // until the padlock is known to be open
	return root
}

// followPadlock turns Uninstall in the menu on while the padlock is open.
func (a *App) followPadlock(open bool) {
	a.menu.mu.Lock()
	defer a.menu.mu.Unlock()
	if a.menu.remove == nil || a.menu.remove.Disabled == !open {
		return
	}
	a.menu.remove.Disabled = !open
	if a.ctx != nil {
		wruntime.MenuUpdateApplicationMenu(a.ctx)
	}
}

// label keeps the key of an item's text, so the item can follow the language.
func (m *windowMenu) label(item *menu.MenuItem, key string) *menu.MenuItem {
	m.texts[item] = key
	return item
}

// relabelMenu writes the menu's own texts in the language in use, and has the window
// show them. The preview in a browser has no menu.
func (a *App) relabelMenu() {
	a.menu.mu.Lock()
	defer a.menu.mu.Unlock()
	for item, key := range a.menu.texts {
		item.Label = T(key)
	}
	if a.ctx != nil && len(a.menu.texts) > 0 {
		wruntime.MenuUpdateApplicationMenu(a.ctx)
	}
}

// keepShield answers Quit where the shield is in the menu bar: the window closes and
// the shield stays, without a place in the Dock or the app switcher until the window is
// opened again. A blocker is uninstalled, not quit. It says whether the app stays.
func (a *App) keepShield(ctx context.Context) bool {
	if a.leaving.Load() || !shieldShows() {
		return false
	}
	wruntime.Hide(ctx)
	onlyShield()
	return true
}

// waitForShield keeps the app without a window after a login start. The panel on Linux
// may come after the app. Without one, nothing would show that the app is there, so it
// ends, and the blocking goes on in the service.
func (a *App) waitForShield(ctx context.Context) {
	go func() {
		for end := time.Now().Add(time.Minute); !shieldShows(); time.Sleep(time.Second) {
			if time.Now().After(end) {
				if a.window.waits() {
					a.leave()
				}
				return
			}
		}
		if a.window.waits() {
			a.keepShield(ctx)
		}
	}()
}

func (a *App) showDesktop() {
	a.window.mu.Lock()
	a.window.background, a.window.shown = false, true
	a.window.mu.Unlock()
	ctx := a.ctx
	wruntime.Show(ctx)
	wruntime.WindowUnminimise(ctx)
	wruntime.WindowShow(ctx)
}
