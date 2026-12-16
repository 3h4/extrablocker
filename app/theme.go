package main

// The appearance: light, dark or the same as the system. The interface keeps the
// choice, like the layout, and sets its own colours (applyTheme in layout.js). Go
// follows with what only the window can do: the check in the View menu, the
// window's background behind the page and, on Windows, the title bar.

import (
	"runtime"

	"github.com/wailsapp/wails/v2/pkg/menu"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// The choices, in the order of the View menu.
var themes = []string{"system", "light", "dark"}

// The window's background behind the page, the --bg of each theme in style.css.
var (
	lightBackground = [3]uint8{0xff, 0xff, 0xff}
	darkBackground  = [3]uint8{0x0e, 0x13, 0x20}
)

// addThemeMenu adds Appearance to the View menu (newMenu in menu.go, which holds
// a.menu.mu). A choice goes to the interface, which keeps it and calls SetTheme back.
func (a *App) addThemeMenu(view *menu.Menu) {
	look := menu.NewMenu()
	view.Append(a.menu.label(menu.SubMenu(T("menu.theme"), look), "menu.theme"))
	a.menu.themes = map[string]*menu.MenuItem{}
	for _, name := range themes {
		a.menu.themes[name] = a.menu.label(look.AddRadio(T("menu.theme."+name), name == "system", nil, func(_ *menu.CallbackData) {
			wruntime.EventsEmit(a.ctx, "theme", name)
		}), "menu.theme."+name)
	}
}

// SetTheme is the interface telling which appearance it chose and whether that came
// out dark. It changes nothing in the blocking.
func (a *App) SetTheme(choice string, dark bool) {
	if a.ctx == nil {
		return // the preview in a browser has no window and no menu
	}
	a.menu.mu.Lock()
	defer a.menu.mu.Unlock()
	if item := a.menu.themes[choice]; item != nil && !item.Checked {
		for name, it := range a.menu.themes {
			it.Checked = name == choice
		}
		wruntime.MenuUpdateApplicationMenu(a.ctx)
	}
	bg := lightBackground
	if dark {
		bg = darkBackground
	}
	wruntime.WindowSetBackgroundColour(a.ctx, bg[0], bg[1], bg[2], 255)
	if runtime.GOOS == "windows" {
		switch choice {
		case "light":
			wruntime.WindowSetLightTheme(a.ctx)
		case "dark":
			wruntime.WindowSetDarkTheme(a.ctx)
		default:
			wruntime.WindowSetSystemDefaultTheme(a.ctx)
		}
	}
}
