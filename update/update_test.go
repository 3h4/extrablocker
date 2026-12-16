package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"extrablocker/service"
	"extrablocker/version"
)

func TestNewerComparesNumbers(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{{"0.2.0", "0.1.0", true}, {"0.10.0", "0.9.9", true}, {"1.0.0", "0.9.9", true}, {"0.1.0", "0.1.0", false},
		{"0.1.0", "0.2.0", false}, {"", "0.1.0", false}, {"0.2", "0.1.0", false}, {"0.2.0-beta", "0.1.0", false}, {"0.2.-1", "0.1.0", false}} {
		if Newer(tc.a, tc.b) != tc.want {
			t.Errorf("Newer(%q, %q) is not %v", tc.a, tc.b, tc.want)
		}
	}
	if _, ok := numbers(version.Version); !ok {
		t.Errorf("version %q cannot be compared, so nobody would be told of an update", version.Version)
	}
}

// published serves a release the way GitHub does: the latest SHA256SUMS, and the
// packages under their version. bad gives a sum that does not match.
func published(t *testing.T, v string, bad bool, files map[string][]byte) string {
	t.Helper()
	var sums strings.Builder
	mux := http.NewServeMux()
	for name, data := range files {
		sum := sha256.Sum256(data)
		if bad {
			sum[0]++
		}
		sums.WriteString(hex.EncodeToString(sum[:]) + "  " + name + "\n")
		mux.HandleFunc("/releases/download/v"+v+"/"+name, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(data) })
	}
	mux.HandleFunc("/releases/latest/download/SHA256SUMS", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, sums.String()) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL + "/releases"
}

func tarOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	w := tar.NewWriter(gz)
	for name, text := range files {
		if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(text)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(w, text)
	}
	w.Close()
	gz.Close()
	return b.Bytes()
}

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, text := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(f, text)
	}
	w.Close()
	return b.Bytes()
}

func TestEverySystemFindsItsPackage(t *testing.T) {
	names := []string{"ExtraBlocker-0.2.0-macos.pkg", "ExtraBlocker-0.2.0-windows-amd64.zip", "ExtraBlocker-0.2.0-linux-amd64.tar.gz", "ExtraBlocker-0.2.0-linux-arm64.tar.gz"}
	files := map[string][]byte{}
	for _, n := range names {
		files[n] = []byte(n)
	}
	url := published(t, "0.2.0", false, files)
	for i, system := range [][2]string{{"darwin", "arm64"}, {"windows", "amd64"}, {"linux", "amd64"}, {"linux", "arm64"}} {
		r, err := Latest(context.Background(), url, system[0], system[1])
		if err != nil || r.File != names[i] || r.Version != "0.2.0" {
			t.Errorf("%v: %+v %v", system, r, err)
			continue
		}
		if _, err := Download(context.Background(), r, t.TempDir(), nil); err != nil {
			t.Error(err)
		}
	}
	if _, err := Latest(context.Background(), url, "linux", "riscv64"); err == nil {
		t.Error("a processor without a package")
	}
}

// startedJob is the job an updater under test started.
type startedJob struct{ program, dir string }

func testUpdater(t *testing.T, url string) (*Updater, chan startedJob) {
	launched := make(chan startedJob, 1)
	u := &Updater{Dir: filepath.Join(t.TempDir(), "update"), Releases: url, goos: "linux", arch: "amd64", version: "0.1.0",
		launch: func(program, dir string) error { launched <- startedJob{program, dir}; return nil }}
	return u, launched
}

func wait(t *testing.T, u *Updater, stage string) service.UpdateStatus {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if st := u.Status(); st.Stage == stage {
			return st
		}
	}
	t.Fatalf("never %s: %+v", stage, u.Status())
	return service.UpdateStatus{}
}

func TestOnlyANewerPackageThatMatchesIsInstalled(t *testing.T) {
	folder := "ExtraBlocker-0.2.0-linux-amd64"
	files := map[string][]byte{folder + ".tar.gz": tarOf(t, map[string]string{folder + "/extrablocker": "new", folder + "/extrablockerd": "new"})}

	u, launched := testUpdater(t, published(t, "0.2.0", false, files))
	if u.Status().Stage != "" {
		t.Error("nothing has happened yet")
	}
	u.Start()
	st := wait(t, u, service.UpdateInstalling)
	var started startedJob
	select {
	case started = <-launched:
	case <-time.After(5 * time.Second):
	}
	if st.Version != "0.2.0" || started.dir != u.Dir {
		t.Fatalf("%+v, started %q", st, started)
	}
	if data, _ := os.ReadFile(filepath.Join(u.Dir, folder, "extrablockerd")); string(data) != "new" {
		t.Error("the programs were not unpacked")
	}
	if info, _ := os.Stat(u.Dir); info.Mode().Perm() != 0o700 {
		t.Errorf("others can read or write the update: %v", info.Mode())
	}

	for name, prepare := range map[string]func() *Updater{
		"a sum that does not match": func() *Updater { u, launched = testUpdater(t, published(t, "0.2.0", true, files)); return u },
		"the version it has": func() *Updater {
			u, launched = testUpdater(t, published(t, "0.2.0", false, files))
			u.version = "0.2.0"
			return u
		},
		"an older version": func() *Updater {
			u, launched = testUpdater(t, published(t, "0.2.0", false, files))
			u.version = "0.3.0"
			return u
		},
	} {
		u := prepare()
		u.Start()
		if st := wait(t, u, service.UpdateFailed); st.Error == "" || len(launched) != 0 {
			t.Errorf("%s: %+v", name, st)
		}
	}
}

func TestArchivesStayInTheirFolder(t *testing.T) {
	for name, data := range map[string][]byte{
		"a.tar.gz": tarOf(t, map[string]string{"../outside": "x"}),
		"b.zip":    zipOf(t, map[string]string{"../outside": "x"}),
		"c.zip":    zipOf(t, map[string]string{`..\outside`: "x"}),
		"d.tar.gz": tarOf(t, map[string]string{"/outside": "x"}),
	} {
		dir := filepath.Join(t.TempDir(), "in")
		_ = os.MkdirAll(dir, 0o755)
		archive := filepath.Join(dir, name)
		_ = os.WriteFile(archive, data, 0o644)
		if _, err := unpack(archive, dir); err == nil {
			t.Errorf("%s was unpacked", name)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "outside")); err == nil {
			t.Errorf("%s wrote outside its folder", name)
		}
	}
	dir := t.TempDir()
	archive := filepath.Join(dir, "ExtraBlocker-0.2.0-windows-amd64.zip")
	_ = os.WriteFile(archive, zipOf(t, map[string]string{"ExtraBlocker-0.2.0-windows-amd64/Extra Blocker.exe": "x"}), 0o644)
	if from, err := unpack(archive, dir); err != nil || filepath.Base(from) != "ExtraBlocker-0.2.0-windows-amd64" {
		t.Error(from, err)
	}
}

// The job that replaces the programs: what it leaves for the service to read, and that
// the old version comes back when the new one does not answer.
func TestAFailedUpdatePutsTheOldVersionBack(t *testing.T) {
	broken := errors.New("the service does not answer")
	for _, tc := range []struct {
		name                       string
		backup, install, restore   error
		wantRestored, wantRecovery bool
		stage                      string
	}{
		{name: "works", stage: service.UpdateDone},
		{name: "no copy of the old", backup: broken, stage: service.UpdateFailed},
		{name: "new is broken", install: broken, wantRestored: true, stage: service.UpdateFailed},
		{name: "both are broken", install: broken, restore: broken, wantRestored: true, wantRecovery: true, stage: service.UpdateFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u, _ := testUpdater(t, "")
			_ = os.MkdirAll(u.Dir, 0o700)
			_ = os.WriteFile(filepath.Join(u.Dir, jobFile), []byte(`{"version":"0.2.0","package":"new"}`), 0o600)
			restored, recovered := false, false
			f := finisher{
				backup: func(to string) error {
					_ = os.MkdirAll(to, 0o755)
					return tc.backup
				},
				install: func(pkg string) error {
					if pkg != "new" {
						t.Error(pkg)
					}
					return tc.install
				},
				restore: func(from string) error {
					restored = true
					if _, err := os.Stat(from); err != nil {
						t.Error(err)
					}
					if u.Status().Stage != service.UpdateFailed {
						t.Error("the old service must be able to read what happened when it starts")
					}
					return tc.restore
				},
				recover: func() error { recovered = true; return nil },
				out:     io.Discard,
			}
			u.st.Stage = service.UpdateInstalling
			err := f.run(u.Dir)
			if (err != nil) != (tc.stage == service.UpdateFailed) || restored != tc.wantRestored || recovered != tc.wantRecovery {
				t.Errorf("%v, restored %v, recovered %v", err, restored, recovered)
			}
			if st := u.Status(); st.Stage != tc.stage || st.Version != "0.2.0" {
				t.Errorf("%+v", st)
			}
			_, kept := os.Stat(filepath.Join(u.Dir, oldPrograms))
			if (kept == nil) != tc.wantRecovery {
				t.Error("the old programs are kept only when they are still needed")
			}
		})
	}
}

// SELinux does not let systemd start a program that lies in the service folder, so on Linux
// the installed one does the job. Elsewhere its file is in the way of the new one.
func TestWhichProgramFinishesTheUpdate(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	const name = "ExtraBlocker-0.2.0-"
	url := published(t, "0.2.0", false, map[string][]byte{name + "macos.pkg": []byte("x"),
		name + "windows-amd64.zip":  zipOf(t, map[string]string{name + "windows-amd64/extrablocker.exe": "x"}),
		name + "linux-amd64.tar.gz": tarOf(t, map[string]string{name + "linux-amd64/extrablocker": "x"})})
	for goos, copied := range map[string]string{"linux": "", "darwin": "extrablocker-update", "windows": "extrablocker-update.exe"} {
		u, launched := testUpdater(t, url)
		u.goos = goos
		if err := u.run(); err != nil {
			t.Fatalf("%s: %v", goos, err)
		}
		want := self
		if copied != "" {
			want = filepath.Join(u.Dir, copied)
		}
		if got := <-launched; got.program != want || !fileIs(got.program, self) {
			t.Errorf("%s: %s does the job, want %s", goos, got.program, want)
		}
	}
}

func fileIs(path, original string) bool {
	a, err := os.Stat(path)
	b, _ := os.Stat(original)
	return err == nil && a.Size() == b.Size() && a.Mode()&0o100 != 0
}

// A job that cannot read what to do says so. The app would wait for it without end.
func TestAJobWithoutItsFileIsAFailedUpdate(t *testing.T) {
	u, _ := testUpdater(t, "")
	if err := os.MkdirAll(u.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	u.st.Stage = service.UpdateInstalling
	if err := (finisher{out: io.Discard}).run(u.Dir); err == nil {
		t.Error("nothing to install, yet no error")
	}
	if st := u.Status(); st.Stage != service.UpdateFailed || st.Error == "" {
		t.Errorf("%+v", st)
	}
}

func TestFinishOnlyInItsOwnFolder(t *testing.T) {
	if err := Finish(t.TempDir()); err == nil {
		t.Error("any folder will do")
	}
}
