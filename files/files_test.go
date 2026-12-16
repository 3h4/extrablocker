package files

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestWriteReplacesTheWholeFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "policy.json")
	for _, content := range []string{"a long first version", "short"} {
		if err := Write(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(path); string(got) != content {
			t.Errorf("%q, want %q", got, content)
		}
	}
	if info, err := os.Stat(path); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o644 {
		t.Errorf("%v %v", info.Mode(), err)
	}
	only(t, filepath.Dir(path), "policy.json")
}

func TestAWriteThatFailsLeavesTheOldFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.json")
	if err := Write(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	broken := errors.New("in use")
	if err := WriteWith(func(string, string) error { return broken }, path, []byte("new"), 0o600); err != broken {
		t.Errorf("%v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "old" {
		t.Errorf("%q", got)
	}
	only(t, filepath.Dir(path), "policy.json")
}

func TestAFileThatCannotBeReplacedLeavesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.json")
	if err := os.MkdirAll(filepath.Join(path, "not empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Write(path, []byte("{}"), 0o644); err == nil {
		t.Fatal("wrote over a folder")
	}
	only(t, filepath.Dir(path), "policy.json")
}

func only(t *testing.T, dir, name string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != name {
		t.Errorf("the folder has %v (%v)", entries, err)
	}
}
