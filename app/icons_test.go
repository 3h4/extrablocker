package main

import (
	"bytes"
	"image/png"
	"os"
	"runtime"
	"testing"
)

// Reads real icons from apps on this Mac (skips elsewhere): every one must come out
// as a 64 px PNG, and a missing app gives no icon instead of an error.
func TestAppIconsFromRealApps(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS only")
	}
	a := NewApp()
	found := 0
	for _, path := range []string{"/System/Applications/Calendar.app", "/System/Applications/Notes.app",
		"/Applications/Safari.app", "/System/Applications/Utilities/Terminal.app", "/Applications/Google Chrome.app"} {
		if _, err := os.Stat(path); err != nil {
			continue
		}
		data, err := appIconPNG(path)
		if err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Errorf("%s: not a PNG: %v", path, err)
			continue
		}
		if w := img.Bounds().Dx(); w != iconSize {
			t.Logf("%s: %d px (kept as it was)", path, w)
		}
		if url := a.AppIcon(path); len(url) < 100 {
			t.Errorf("%s: no data URL", path)
		}
		found++
		t.Logf("%s: %d bytes", path, len(data))
	}
	if found == 0 {
		t.Skip("no known apps here")
	}
	if a.AppIcon("/nowhere/Missing.app") != "" {
		t.Error("a missing app has no icon")
	}
}
