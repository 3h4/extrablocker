package apps

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var apple struct {
	mu  sync.Mutex
	at  time.Time
	ids map[string]bool
}

// AppleApps are the signing identifiers of Apple's apps in the places where a person
// opens them, such as Music and Safari. They change only with macOS itself, so the
// folders are read once an hour at most.
func AppleApps() map[string]bool {
	apple.mu.Lock()
	defer apple.mu.Unlock()
	if apple.ids == nil || time.Since(apple.at) > time.Hour {
		apple.ids, apple.at = identifiersIn(appleApps, ReadIdentity), time.Now()
	}
	return apple.ids
}

// identifiersIn reads the main programs of the apps in dirs and one folder down.
func identifiersIn(dirs []string, read func(string) (Identity, error)) map[string]bool {
	ids := map[string]bool{}
	for _, dir := range dirs {
		for _, pattern := range []string{"*.app", "*/*.app"} {
			found, _ := filepath.Glob(filepath.Join(dir, pattern, "Contents/MacOS/*"))
			for _, file := range found {
				if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() || strings.Count(file, ".app/") != 1 {
					continue
				}
				if id, err := read(file); err == nil && id.Apple {
					ids[id.ID] = true
				}
			}
		}
	}
	return ids
}
