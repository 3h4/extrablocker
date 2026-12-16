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

	"extrablocker/store"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
)

//go:embed all:frontend
var assets embed.FS

func developmentMenu() bool {
	return runtime.GOOS == "darwin" && (os.Getenv("EXTRABLOCKER_POLICY") != "" || store.DevMode())
}

func main() {
	content, err := fs.Sub(assets, "frontend")
	if err != nil {
		log.Fatal(err)
	}
	app := NewApp()
	if addr := os.Getenv("EXTRABLOCKER_PREVIEW"); addr != "" {
		// EXTRABLOCKER_FRONTEND serves the interface from disk, for editing it live.
		if dir := os.Getenv("EXTRABLOCKER_FRONTEND"); dir != "" {
			content = os.DirFS(dir)
		}
		log.Fatal(runPreview(addr, app, content))
	}
	devMenu := developmentMenu()
	err = wails.Run(&options.App{
		Menu:             app.newMenu(), // see menu.go
		Title:            "Extra Blocker",
		Width:            windowWidth,
		Height:           windowHeight,
		MinWidth:         windowMinWidth,
		MinHeight:        windowMinHeight,
		StartHidden:      true, // until FitWindow
		AssetServer:      &assetserver.Options{Assets: content},
		BackgroundColour: &options.RGBA{R: 255, G: 255, B: 255, A: 255},
		OnStartup:        app.startup,
		OnShutdown:       func(context.Context) { app.ForgetPassword() },
		// The close button, Cmd+Q and the Dock's Quit all ask here.
		OnBeforeClose: func(ctx context.Context) bool { return devMenu && app.keepShield(ctx) },
		OnDomReady: func(ctx context.Context) {
			app.showAnyway(ctx)
			if devMenu {
				app.installStatusMenu(ctx)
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
