package main

// The shield in the panel on Linux, as a StatusNotifierItem with a D-Bus menu, which is
// what KDE, Ubuntu's GNOME and most other desktops show. A plain GNOME shows none
// without an extension, and the app is then an ordinary one that ends with its window.

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"sync"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
)

// The same shield as moonShield in status_darwin.m, an outline with a filled moon.
//
//go:embed icon/extrablocker-symbolic.svg
var shieldSVG []byte

const (
	trayItem    = "org.kde.StatusNotifierItem"
	trayWatcher = "org.kde.StatusNotifierWatcher"
	trayMenu    = "com.canonical.dbusmenu"
	itemPath    = dbus.ObjectPath("/StatusNotifierItem")
	menuPath    = dbus.ObjectPath("/MenuBar")
	properties  = "org.freedesktop.DBus.Properties"
	peer        = "org.freedesktop.DBus"
)

// tray is the shield and the rows of its menu.
type tray struct {
	app  *App
	conn *dbus.Conn

	mu       sync.Mutex
	shows    bool
	shown    shieldMenu
	rows     []trayRow // by number, the first is the menu itself
	revision uint32
}

// trayRow is one row of the menu. kind and key are what choosing it does.
type trayRow struct {
	props    map[string]dbus.Variant
	children []int32
	kind     string
	key      string
}

// trayLayout is a row as the D-Bus menu writes it.
type trayLayout struct {
	ID       int32
	Props    map[string]dbus.Variant
	Children []dbus.Variant
}

type trayPixels struct {
	W, H int32
	Data []byte
}

var panel struct {
	sync.Mutex
	tray *tray
}

func onlyShield() {} // a hidden window has no place in the dock

func shieldShows() bool {
	panel.Lock()
	t := panel.tray
	panel.Unlock()
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.shows
}

func (a *App) installStatusMenu(context.Context) {
	panel.Lock()
	defer panel.Unlock()
	if panel.tray != nil {
		return
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() { <-stop; a.leave() }()

	t := &tray{app: a}
	if err := t.start(); err != nil {
		log.Println("no shield in the panel:", err)
		return
	}
	panel.tray = t
}

func (t *tray) start() error {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return err
	}
	t.conn = conn
	t.build(t.app.shieldMenu())
	for _, e := range []struct {
		on    any
		path  dbus.ObjectPath
		iface string
	}{
		{trayClicks{t}, itemPath, trayItem},
		{trayProps{itemProperties()}, itemPath, properties},
		{trayMenuBus{t}, menuPath, trayMenu},
		{trayProps{menuProperties()}, menuPath, properties},
	} {
		if err := conn.Export(e.on, e.path, e.iface); err != nil {
			conn.Close()
			return err
		}
	}
	// The panel can come after the app, and again if it is restarted.
	changes := make(chan *dbus.Signal, 16)
	conn.Signal(changes)
	if err := conn.AddMatchSignal(dbus.WithMatchInterface(peer), dbus.WithMatchMember("NameOwnerChanged"),
		dbus.WithMatchArg(0, trayWatcher)); err != nil {
		conn.Close()
		return err
	}
	t.register()
	go t.follow(changes)
	return nil
}

// follow registers with a panel that comes, and keeps the menu up to date for those
// panels that do not ask for it when it opens.
func (t *tray) follow(changes chan *dbus.Signal) {
	every := time.NewTicker(20 * time.Second)
	defer every.Stop()
	for {
		select {
		case s, ok := <-changes:
			if !ok {
				t.setShows(false)
				return
			}
			if s.Name == peer+".NameOwnerChanged" && len(s.Body) == 3 {
				t.register()
			}
		case <-every.C:
			t.refresh()
		}
	}
}

func (t *tray) register() {
	err := t.conn.Object(trayWatcher, "/StatusNotifierWatcher").
		Call(trayWatcher+".RegisterStatusNotifierItem", 0, t.conn.Names()[0]).Err
	t.setShows(err == nil)
}

func (t *tray) setShows(on bool) {
	t.mu.Lock()
	t.shows = on
	t.mu.Unlock()
}

// refresh reads the lists again and says whether the menu changed.
func (t *tray) refresh() bool {
	m := t.app.shieldMenu()
	t.mu.Lock()
	same := reflect.DeepEqual(m, t.shown)
	t.mu.Unlock()
	if same {
		return false
	}
	t.build(m)
	t.mu.Lock()
	revision := t.revision
	t.mu.Unlock()
	_ = t.conn.Emit(menuPath, trayMenu+".LayoutUpdated", revision, int32(0))
	return true
}

// build makes the rows, the same as populate: in status_darwin.m.
func (t *tray) build(m shieldMenu) {
	rows := []trayRow{{props: map[string]dbus.Variant{"children-display": dbus.MakeVariant("submenu")}}}
	add := func(under int32, title, kind, key string, on bool) int32 {
		id := int32(len(rows))
		p := map[string]dbus.Variant{"label": dbus.MakeVariant(menuLabel(title)), "enabled": dbus.MakeVariant(on)}
		rows = append(rows, trayRow{props: p, kind: kind, key: key})
		rows[under].children = append(rows[under].children, id)
		return id
	}
	line := func() {
		rows[add(0, "", "", "", false)].props = map[string]dbus.Variant{"type": dbus.MakeVariant("separator")}
	}
	add(0, m.Open, "open", "", true)
	if m.Ready {
		add(0, m.New, "new", "", true)
	}
	group := func(title string, lists []shieldList) {
		line()
		add(0, title, "", "", false)
		if len(lists) == 0 {
			add(0, m.Empty, "", "", false)
		}
		for _, l := range lists {
			row := add(0, l.Name, "", "", true)
			rows[row].props["children-display"] = dbus.MakeVariant("submenu")
			add(row, l.Status, "", "", false)
			add(row, m.Add, "add", l.ID, true)
			add(row, m.List, "list", l.ID, true)
		}
	}
	group(m.Active, m.On)
	if len(m.Off) > 0 {
		group(m.Inactive, m.Off)
	}
	line()
	view := add(0, T("menu.view"), "", "", true)
	rows[view].props["children-display"] = dbus.MakeVariant("submenu")
	add(view, T("menu.lists"), "layout", "lists", true)
	add(view, T("menu.pages"), "layout", "pages", true)
	add(0, m.Update, "update", "", true)
	add(0, m.Uninstall, "uninstall", "", m.Unlocked)

	t.mu.Lock()
	defer t.mu.Unlock()
	t.shown, t.rows = m, rows
	t.revision++
}

// menuLabel writes a title for the menu, where one underscore marks a shortcut.
func menuLabel(s string) string {
	var b bytes.Buffer
	for _, r := range s {
		if r == '_' {
			b.WriteRune(r)
		}
		b.WriteRune(r)
	}
	return b.String()
}

// layout is a row with those under it, depth levels down, or all of them with -1.
func (t *tray) layout(id, depth int32) trayLayout {
	row := t.rows[id]
	l := trayLayout{ID: id, Props: row.props, Children: []dbus.Variant{}}
	if depth != 0 {
		for _, c := range row.children {
			l.Children = append(l.Children, dbus.MakeVariant(t.layout(c, depth-1)))
		}
	}
	return l
}

// trayClicks answers a click on the shield itself. Most panels open the menu instead.
type trayClicks struct{ t *tray }

func (c trayClicks) Activate(x, y int32) *dbus.Error {
	go c.t.app.showDesktop()
	return nil
}
func (c trayClicks) SecondaryActivate(x, y int32) *dbus.Error           { return nil }
func (c trayClicks) ContextMenu(x, y int32) *dbus.Error                 { return nil }
func (c trayClicks) Scroll(delta int32, orientation string) *dbus.Error { return nil }

// trayMenuBus is the menu, as com.canonical.dbusmenu wants it.
type trayMenuBus struct{ t *tray }

func (b trayMenuBus) row(id int32) (trayRow, *dbus.Error) {
	if id < 0 || int(id) >= len(b.t.rows) {
		return trayRow{}, dbus.MakeFailedError(fmt.Errorf("no row %d", id))
	}
	return b.t.rows[id], nil
}

func (b trayMenuBus) GetLayout(id, depth int32, names []string) (uint32, trayLayout, *dbus.Error) {
	b.t.mu.Lock()
	defer b.t.mu.Unlock()
	if _, err := b.row(id); err != nil {
		return 0, trayLayout{}, err
	}
	return b.t.revision, b.t.layout(id, depth), nil
}

type trayRowProps struct {
	ID    int32
	Props map[string]dbus.Variant
}

func (b trayMenuBus) GetGroupProperties(ids []int32, names []string) ([]trayRowProps, *dbus.Error) {
	b.t.mu.Lock()
	defer b.t.mu.Unlock()
	if len(ids) == 0 {
		for i := range b.t.rows {
			ids = append(ids, int32(i))
		}
	}
	all := []trayRowProps{}
	for _, id := range ids {
		if row, err := b.row(id); err == nil {
			all = append(all, trayRowProps{id, row.props})
		}
	}
	return all, nil
}

func (b trayMenuBus) GetProperty(id int32, name string) (dbus.Variant, *dbus.Error) {
	b.t.mu.Lock()
	defer b.t.mu.Unlock()
	row, err := b.row(id)
	if err != nil {
		return dbus.Variant{}, err
	}
	if v, ok := row.props[name]; ok {
		return v, nil
	}
	return dbus.Variant{}, dbus.MakeFailedError(fmt.Errorf("no property %s", name))
}

func (b trayMenuBus) Event(id int32, event string, data dbus.Variant, when uint32) *dbus.Error {
	b.t.mu.Lock()
	row, err := b.row(id)
	b.t.mu.Unlock()
	if err != nil {
		return err
	}
	if event == "clicked" && row.kind != "" {
		go b.t.app.shieldChoice(row.kind, row.key)
	}
	return nil
}

type trayEvent struct {
	ID    int32
	Event string
	Data  dbus.Variant
	When  uint32
}

func (b trayMenuBus) EventGroup(events []trayEvent) ([]int32, *dbus.Error) {
	missing := []int32{}
	for _, e := range events {
		if b.Event(e.ID, e.Event, e.Data, e.When) != nil {
			missing = append(missing, e.ID)
		}
	}
	return missing, nil
}

func (b trayMenuBus) AboutToShow(id int32) (bool, *dbus.Error) {
	return id == 0 && b.t.refresh(), nil
}

func (b trayMenuBus) AboutToShowGroup(ids []int32) (updated, missing []int32, err *dbus.Error) {
	updated, missing = []int32{}, []int32{}
	for _, id := range ids {
		if ok, _ := b.AboutToShow(id); ok {
			updated = append(updated, id)
		}
	}
	return updated, missing, nil
}

// trayProps answers for properties that never change.
type trayProps struct {
	all map[string]map[string]dbus.Variant
}

func (p trayProps) Get(iface, name string) (dbus.Variant, *dbus.Error) {
	if v, ok := p.all[iface][name]; ok {
		return v, nil
	}
	return dbus.Variant{}, dbus.MakeFailedError(fmt.Errorf("no property %s", name))
}

func (p trayProps) GetAll(iface string) (map[string]dbus.Variant, *dbus.Error) {
	if all, ok := p.all[iface]; ok {
		return all, nil
	}
	return map[string]dbus.Variant{}, nil
}

func (p trayProps) Set(iface, name string, v dbus.Variant) *dbus.Error {
	return dbus.MakeFailedError(fmt.Errorf("%s cannot be changed", name))
}

func itemProperties() map[string]map[string]dbus.Variant {
	v := dbus.MakeVariant
	folder, icon := shieldIcon()
	return map[string]map[string]dbus.Variant{trayItem: {
		"Category": v("ApplicationStatus"), "Id": v("extrablocker"), "Title": v("Extra Blocker"),
		"Status": v("Active"), "WindowId": v(int32(0)), "ItemIsMenu": v(true), "Menu": v(menuPath),
		"IconName": v(icon), "IconThemePath": v(folder), "IconPixmap": v([]trayPixels{}),
		"OverlayIconName": v(""), "OverlayIconPixmap": v([]trayPixels{}),
		"AttentionIconName": v(""), "AttentionIconPixmap": v([]trayPixels{}), "AttentionMovieName": v(""),
	}}
}

func menuProperties() map[string]map[string]dbus.Variant {
	v := dbus.MakeVariant
	return map[string]map[string]dbus.Variant{trayMenu: {
		"Version": v(uint32(3)), "TextDirection": v("ltr"), "Status": v("normal"), "IconThemePath": v([]string{}),
	}}
}

// shieldIcon puts the icon in a folder of the app's own, where the panel reads it. Its
// name ends in symbolic, so the panel gives it the color of its other icons.
func shieldIcon() (folder, name string) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", "extrablocker"
	}
	folder = filepath.Join(cache, "extrablocker")
	if os.MkdirAll(folder, 0o755) != nil || os.WriteFile(filepath.Join(folder, "extrablocker-symbolic.svg"), shieldSVG, 0o644) != nil {
		return "", "extrablocker" // the app's own icon, from the installation
	}
	return folder, "extrablocker-symbolic"
}
