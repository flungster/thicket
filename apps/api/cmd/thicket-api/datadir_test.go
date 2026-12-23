package main

import (
	"os"
	"path/filepath"
	"testing"
)

// configuration.md §1: the data directory's folders are created on start.
func TestCreateDataDirs(t *testing.T) {
	root := filepath.Join(t.TempDir(), "data")
	if err := createDataDirs(root); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"files", "backups", "exports", "imports"} {
		if info, err := os.Stat(filepath.Join(root, name)); err != nil || !info.IsDir() {
			t.Errorf("%s not created: %v", name, err)
		}
	}
}
