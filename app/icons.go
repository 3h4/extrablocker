package main

// App icons for the app list. On macOS the icon is read straight from the app's .icns
// file (modern icns files hold PNG images), scaled to 64 px. sips is the fallback for
// old icon formats, and the system's own icon (NSWorkspace) for apps that keep theirs
// in an asset catalog. Elsewhere there is no app list, so no icons.

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

const iconSize = 64

// AppIcon returns a data URL with the icon of an app, or "" when there is none. ref is
// the app's path, or the bundle id or name of an installed app.
func (a *App) AppIcon(ref string) string {
	if runtime.GOOS != "darwin" || ref == "" {
		return ""
	}
	a.mu.Lock()
	url, known := a.icons[ref]
	apps := a.apps
	a.mu.Unlock()
	if known {
		return url
	}

	path := ""
	if strings.HasSuffix(ref, ".app") {
		path = ref
	} else {
		for _, c := range apps {
			if c.BundleID == ref || c.Name == ref || c.Path == ref {
				path = c.Path
				break
			}
		}
	}
	var data []byte
	var err error
	if path != "" {
		data, err = appIconPNG(path)
	} else {
		// An app added from Homebrew: its icon was saved when it was looked at.
		data, err = os.ReadFile(savedIconPath(ref))
	}
	if errors.Is(err, os.ErrNotExist) {
		return "" // not remembered: the apps may not have been read yet, or it is installed later
	}
	if err == nil {
		url = iconURL(data)
	}
	a.cacheIcon(ref, url)
	return url
}

// cacheIcon remembers an icon for AppIcon, "" for an app that has none.
func (a *App) cacheIcon(ref, url string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.icons == nil {
		a.icons = map[string]string{}
	}
	a.icons[ref] = url
}

func iconURL(png []byte) string {
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
}

// savedIconPath is where the icon of an app added from Homebrew is kept.
func savedIconPath(ref string) string {
	return filepath.Join(cacheDir(), "icons", safeName(ref)+".png")
}

var reIconFile = regexp.MustCompile(`<key>CFBundleIconFile</key>\s*<string>([^<]*)</string>`)

func appIconPNG(app string) ([]byte, error) {
	if _, err := os.Stat(app); err != nil {
		return nil, err // NSWorkspace would draw a generic icon for anything
	}
	res := filepath.Join(app, "Contents", "Resources")
	var candidates []string
	if name := iconFileName(filepath.Join(app, "Contents", "Info.plist")); name != "" {
		if !strings.HasSuffix(name, ".icns") {
			name += ".icns"
		}
		candidates = append(candidates, filepath.Join(res, name))
	}
	candidates = append(candidates, filepath.Join(res, "AppIcon.icns"))
	if matches, _ := filepath.Glob(filepath.Join(res, "*.icns")); len(matches) > 0 {
		candidates = append(candidates, matches...)
	}
	for _, c := range candidates {
		data, err := os.ReadFile(c)
		if err != nil {
			continue
		}
		if img, ok := pngFromICNS(data, iconSize); ok {
			return scaled(img)
		}
		if out, err := sipsPNG(c); err == nil {
			return scaled(out)
		}
	}
	if data, ok := systemIcon(app); ok {
		return data, nil
	}
	return nil, fmt.Errorf("no icon in %s", app)
}

func iconFileName(plist string) string {
	data, err := os.ReadFile(plist)
	if err != nil {
		return ""
	}
	if bytes.HasPrefix(data, []byte("bplist")) {
		out, err := exec.Command("/usr/bin/plutil", "-convert", "xml1", "-o", "-", plist).Output()
		if err != nil {
			return ""
		}
		data = out
	}
	if m := reIconFile.FindSubmatch(data); m != nil {
		return strings.TrimSpace(string(m[1]))
	}
	return ""
}

var pngMagic = []byte("\x89PNG\r\n\x1a\n")

// pngFromICNS picks the smallest PNG image at least want pixels wide from an icns
// file, or the largest one if all are smaller.
func pngFromICNS(data []byte, want int) ([]byte, bool) {
	if len(data) < 8 || string(data[:4]) != "icns" {
		return nil, false
	}
	var best []byte
	bestW := 0
	for off := 8; off+8 <= len(data); {
		n := int(binary.BigEndian.Uint32(data[off+4 : off+8]))
		if n < 8 || off+n > len(data) {
			break
		}
		body := data[off+8 : off+n]
		if bytes.HasPrefix(body, pngMagic) && len(body) >= 24 {
			w := int(binary.BigEndian.Uint32(body[16:20]))
			better := best == nil ||
				(bestW < want && w > bestW) ||
				(w >= want && w < bestW)
			if better {
				best, bestW = body, w
			}
		}
		off += n
	}
	return best, best != nil
}

func sipsPNG(icns string) ([]byte, error) {
	tmp, err := os.CreateTemp("", "extrablocker-icon-*.png")
	if err != nil {
		return nil, err
	}
	tmp.Close()
	defer os.Remove(tmp.Name())
	if err := exec.Command("/usr/bin/sips", "-s", "format", "png", "-Z", fmt.Sprint(iconSize), icns, "--out", tmp.Name()).Run(); err != nil {
		return nil, err
	}
	return os.ReadFile(tmp.Name())
}

// scaled shrinks a PNG to iconSize by averaging whole blocks of pixels, which is exact
// for the usual icon sizes (128, 256, 512). Other sizes are returned as they are.
func scaled(data []byte) ([]byte, error) {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= iconSize || w != h || w%iconSize != 0 {
		return data, nil
	}
	f := w / iconSize
	out := image.NewNRGBA(image.Rect(0, 0, iconSize, iconSize))
	for y := 0; y < iconSize; y++ {
		for x := 0; x < iconSize; x++ {
			var r, g, bl, al uint64
			for dy := 0; dy < f; dy++ {
				for dx := 0; dx < f; dx++ {
					c := color.NRGBA64Model.Convert(img.At(b.Min.X+x*f+dx, b.Min.Y+y*f+dy)).(color.NRGBA64)
					a := uint64(c.A)
					r += uint64(c.R) * a
					g += uint64(c.G) * a
					bl += uint64(c.B) * a
					al += a
				}
			}
			px := color.NRGBA{}
			if al > 0 {
				px = color.NRGBA{R: uint8(r / al >> 8), G: uint8(g / al >> 8), B: uint8(bl / al >> 8), A: uint8(al / uint64(f*f) >> 8)}
			}
			out.SetNRGBA(x, y, px)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, out); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
