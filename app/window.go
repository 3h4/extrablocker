package main

import (
	"context"
	"sync"
	"time"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	windowWidth, windowHeight       = 1120, 740
	windowMinWidth, windowMinHeight = 780, 540
	wizardWidth                     = 500 // the same as body.firstrun .sheet in style.css
)

// window is hidden until the interface has said which size it wants, so that the main
// window never flashes by before the wizard.
type window struct {
	mu     sync.Mutex
	shown  bool
	wizard bool
}

// FitWindow makes the window as tall as the wizard. Zero gives the main window's size.
func (a *App) FitWindow(height int) {
	if a.preview || a.ctx == nil {
		return // in a browser
	}
	w := &a.window
	w.mu.Lock()
	defer w.mu.Unlock()
	if height > 0 {
		// The limits go first, since they would stop the change. SetSize keeps the top edge.
		wruntime.WindowSetMinSize(a.ctx, 1, 1)
		wruntime.WindowSetMaxSize(a.ctx, 0, 0)
		wruntime.WindowSetSize(a.ctx, wizardWidth, height)
		wruntime.WindowSetMinSize(a.ctx, wizardWidth, height)
		wruntime.WindowSetMaxSize(a.ctx, wizardWidth, height)
		if !w.wizard {
			wruntime.WindowCenter(a.ctx)
		}
		w.wizard = true
	} else if w.wizard {
		w.wizard = false
		wruntime.WindowSetMaxSize(a.ctx, 0, 0)
		wruntime.WindowSetSize(a.ctx, windowWidth, windowHeight)
		wruntime.WindowSetMinSize(a.ctx, windowMinWidth, windowMinHeight)
		wruntime.WindowCenter(a.ctx)
	}
	w.show(a.ctx)
}

func (w *window) show(ctx context.Context) {
	if !w.shown {
		w.shown = true
		wruntime.WindowShow(ctx)
	}
}

// showAnyway shows the window if the interface has not asked for it, so that an error
// there is not an app without a window.
func (a *App) showAnyway(ctx context.Context) {
	time.AfterFunc(5*time.Second, func() {
		a.window.mu.Lock()
		defer a.window.mu.Unlock()
		a.window.show(ctx)
	})
}
