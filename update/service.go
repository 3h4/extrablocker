package update

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"extrablocker/service"
	"extrablocker/version"
)

// Folder is where an update is prepared, in the service folder. Only root (or SYSTEM)
// can read or write it.
func Folder(p service.Paths) string { return filepath.Join(p.Dir, "update") }

const resultFile = "result.json"

// result is what the job that replaced the service leaves for the service that starts.
type result struct {
	Version string `json:"version"`
	OK      bool   `json:"ok"`
	Error   string `json:"error,omitempty"`
}

// Updater is the service's side of an update: service.Server asks it.
type Updater struct {
	Dir      string // Folder
	Releases string
	goos     string
	arch     string
	version  string                          // the one running
	launch   func(program, dir string) error // starts the job that replaces the programs

	mu sync.Mutex
	st service.UpdateStatus
}

func New(p service.Paths) *Updater {
	return &Updater{Dir: Folder(p), Releases: Releases, goos: runtime.GOOS, arch: runtime.GOARCH, version: version.Version, launch: launch}
}

// collect reads how the last update went. u.mu must be held.
func (u *Updater) collect() {
	data, err := os.ReadFile(filepath.Join(u.Dir, resultFile))
	if err != nil {
		return
	}
	var r result
	if json.Unmarshal(data, &r) != nil {
		return
	}
	u.st = service.UpdateStatus{Stage: service.UpdateDone, Version: r.Version, Error: r.Error}
	if !r.OK {
		u.st.Stage = service.UpdateFailed
		log.Printf("the update to %s failed: %s", r.Version, r.Error)
	}
}

func (u *Updater) Status() service.UpdateStatus {
	u.mu.Lock()
	defer u.mu.Unlock()
	// The job writes its result while the new service, or this one, is running.
	if u.st.Stage == "" || u.st.Stage == service.UpdateInstalling {
		u.collect()
	}
	return u.st
}

func (u *Updater) set(st service.UpdateStatus) {
	u.mu.Lock()
	u.st = st
	u.mu.Unlock()
}

// Start begins an update to the latest version and returns at once. One that is under
// way goes on.
func (u *Updater) Start() {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.st.Stage == service.UpdateDownloading || u.st.Stage == service.UpdateInstalling {
		return
	}
	u.st = service.UpdateStatus{Stage: service.UpdateDownloading}
	go func() {
		if err := u.run(); err != nil {
			log.Printf("update: %v", err)
			u.set(service.UpdateStatus{Stage: service.UpdateFailed, Version: u.Status().Version, Error: err.Error()})
		}
	}()
}

func (u *Updater) run() error {
	ctx := context.Background()
	r, err := Latest(ctx, u.Releases, u.goos, u.arch)
	if err != nil {
		return err
	}
	if !Newer(r.Version, u.version) {
		return errors.New("there is no newer version than " + u.version)
	}
	// A folder of its own, made anew, so that nothing in it is from before.
	if err := os.RemoveAll(u.Dir); err != nil {
		return err
	}
	if err := os.MkdirAll(u.Dir, 0o700); err != nil {
		return err
	}
	log.Printf("updating %s to %s", u.version, r.Version)
	tell := func(percent int) {
		u.set(service.UpdateStatus{Stage: service.UpdateDownloading, Version: r.Version, Percent: percent})
	}
	tell(0)
	pkg, err := Download(ctx, r, u.Dir, tell)
	if err != nil {
		return err
	}
	u.set(service.UpdateStatus{Stage: service.UpdateInstalling, Version: r.Version})
	if u.goos != "darwin" {
		from, err := unpack(pkg, u.Dir)
		if err != nil {
			return err
		}
		pkg = from
	}
	job, _ := json.Marshal(job{Version: r.Version, Package: pkg})
	if err := os.WriteFile(filepath.Join(u.Dir, jobFile), job, 0o600); err != nil {
		return err
	}
	program, err := os.Executable()
	if err != nil {
		return err
	}
	// The job is a copy of the service, whose own file is replaced. On Linux it is the
	// service itself: a program goes on from the file it was started from, and SELinux does
	// not let systemd start one that lies in the service folder.
	if helper := helperName(u.goos); helper != "" {
		copied := filepath.Join(u.Dir, helper)
		if err := copyProgram(program, copied); err != nil {
			return err
		}
		program = copied
	}
	return u.launch(program, u.Dir)
}

// helperName is what the copy that does the job is called, empty where there is none.
func helperName(goos string) string {
	switch goos {
	case "linux":
		return ""
	case "windows":
		return "extrablocker-update.exe"
	}
	return "extrablocker-update"
}

func copyProgram(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}
