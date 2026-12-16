//go:build !linux

package main

import (
	"context"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// fixWindow gives the window this size, which the person cannot change. The limits go
// first, since they would stop the change. SetSize keeps the top edge.
func fixWindow(ctx context.Context, width, height int) {
	wruntime.WindowSetMinSize(ctx, 1, 1)
	wruntime.WindowSetMaxSize(ctx, 0, 0)
	wruntime.WindowSetSize(ctx, width, height)
	wruntime.WindowSetMinSize(ctx, width, height)
	wruntime.WindowSetMaxSize(ctx, width, height)
}

// freeWindow gives the window this size to start from.
func freeWindow(ctx context.Context, width, height, minWidth, minHeight int) {
	wruntime.WindowSetMaxSize(ctx, 0, 0)
	wruntime.WindowSetSize(ctx, width, height)
	wruntime.WindowSetMinSize(ctx, minWidth, minHeight)
}
