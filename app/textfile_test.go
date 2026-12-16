package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Importing only reads the file, and only a real text file.
func TestReadTextFile(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	r := readTextFile(write("a.txt", []byte("\ufefflist: A\r\nblock:\r\n  x.com\r\n")))
	if !r.OK || r.Name != "a.txt" || r.Text != "list: A\nblock:\n  x.com\n" {
		t.Errorf("text file: %+v", r)
	}
	if r := readTextFile(write("b.txt", []byte{0xff, 0xfe, 0x00})); r.OK || r.Message == "" {
		t.Errorf("not text: %+v", r)
	}
	if r := readTextFile(write("c.txt", make([]byte, maxTextFile+1))); r.OK || r.Message == "" {
		t.Errorf("too big: %+v", r)
	}
	if r := readTextFile(filepath.Join(dir, "missing.txt")); r.OK || r.Message == "" {
		t.Errorf("missing: %+v", r)
	}
}

// The preview runs in a browser and has no dialogs for files. Wails ends the whole
// program when it is asked for one.
func TestNoFileDialogsInThePreview(t *testing.T) {
	a := &App{preview: true}
	if r := a.ExportText("list: A"); r.OK || r.Message != "" {
		t.Errorf("export: %+v", r)
	}
	if f := a.ImportText(); f.OK || f.Message != "" {
		t.Errorf("import: %+v", f)
	}
}
