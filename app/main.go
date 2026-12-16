// ExtraBlocker, the desktop app (Wails). The same Go core and the same policy as the
// extrablocker command. The interface is plain HTML, CSS and JavaScript in frontend/.
// It runs as the everyday user and never needs administrator rights itself.
package main

import (
	"context"
	"embed"
	"io/fs"
	"log"
	"os"
	"runtime"
	"slices"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/menu"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
)

//go:embed all:frontend
var assets embed.FS

// hasShield says whether the app has a shield in the menu bar, or in the panel on Linux.
// There the app stays when its window closes, as long as the shield shows.
const hasShield = runtime.GOOS == "darwin" || runtime.GOOS == "linux"

// startsInBackground is true when the app opens by itself at login: only the shield
// shows, until the person opens the window.
func startsInBackground(args []string) bool {
	return hasShield && slices.Contains(args, "--background")
}

func main() {
	content, err := fs.Sub(assets, "frontend")
	if err != nil {
		log.Fatal(err)
	}
	app := &App{}
	if addr := os.Getenv("EXTRABLOCKER_PREVIEW"); addr != "" {
		// EXTRABLOCKER_FRONTEND serves the interface from disk, for editing it live.
		if dir := os.Getenv("EXTRABLOCKER_FRONTEND"); dir != "" {
			content = os.DirFS(dir)
		}
		log.Fatal(runPreview(addr, app, content))
	}
	app.window.background = startsInBackground(os.Args[1:])
	var single *options.SingleInstanceLock
	if runtime.GOOS == "linux" { // macOS sees to it by itself
		single = &options.SingleInstanceLock{UniqueId: "se.extrablocker.app",
			OnSecondInstanceLaunch: func(d options.SecondInstanceData) {
				if !startsInBackground(d.Args) {
					app.showDesktop()
				}
			}}
	}
	// None on Linux, where Wails loses what the items do each time the menu is updated, and
	// a click then ends the app. The shield's menu has the choices there.
	var windowMenu *menu.Menu
	if runtime.GOOS != "linux" {
		windowMenu = app.newMenu() // see menu.go
	}
	err = wails.Run(&options.App{
		SingleInstanceLock: single,
		Menu:               windowMenu,
		Title:              "Extra Blocker",
		Width:              windowWidth,
		Height:             windowHeight,
		MinWidth:           windowMinWidth,
		MinHeight:          windowMinHeight,
		StartHidden:        true, // until FitWindow
		AssetServer:        &assetserver.Options{Assets: content},
		BackgroundColour:   &options.RGBA{R: 255, G: 255, B: 255, A: 255},
		OnStartup:          app.startup,
		OnShutdown:         func(context.Context) { app.ForgetPassword() },
		// The close button, Cmd+Q and the Dock's Quit all ask here.
		OnBeforeClose: func(ctx context.Context) bool { return hasShield && app.keepShield(ctx) },
		OnDomReady: func(ctx context.Context) {
			if hasShield {
				app.installStatusMenu(ctx)
			}
			if app.window.background {
				app.waitForShield(ctx)
			} else {
				app.showAnyway(ctx)
			}
		},
		Bind: []interface{}{app},
		Mac: &mac.Options{
			TitleBar: mac.TitleBarHiddenInset(),
			About:    &mac.AboutInfo{Title: "Extra Blocker", Message: T("menu.about")},
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}
