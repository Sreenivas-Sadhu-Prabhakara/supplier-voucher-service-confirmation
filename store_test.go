package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A damaged file must never open as an empty register.
func TestDamagedFilesAreRefused(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"empty":   "",
		"cut-off": `{"format":"svsc-register-v1","entries":[{"v":`,
		"foreign": `{"permits":[]}`,
	} {
		path := filepath.Join(dir, name+".json")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenStore(path); err == nil {
			t.Errorf("%s file opened", name)
		}
	}
	s, err := OpenStore(filepath.Join(dir, "new.json"))
	if err != nil || !strings.HasSuffix(s.Path(), "new.json") {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "new.json")); err == nil {
		t.Fatal("opening created a file")
	}
}
