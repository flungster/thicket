package backup

import (
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

// TestUndoFilesCrashPoints builds the attachment folders and a running
// journal by hand for every crash point of swapFiles, then checks that Undo
// restores the original state from what exists on disk (R8-F03). The
// journals carry no database names, so Undo never touches Postgres.
func TestUndoFilesCrashPoints(t *testing.T) {
	mu, err := url.Parse("postgres://thicket:thicket@localhost/postgres")
	if err != nil {
		t.Fatal(err)
	}

	writeFile := func(t *testing.T, path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct {
		name      string
		j         journal
		setup     func(t *testing.T, dir string) // folders before Undo runs
		wantFiles map[string]string              // files/<name> -> content afterwards; nil means the folder must be empty or missing
	}{
		{
			name: "after intent, before any rename",
			j:    journal{State: journalRunning, FilesSwapping: true, HadFiles: true},
			setup: func(t *testing.T, dir string) {
				writeFile(t, filepath.Join(dir, "files", "picture.png"), "original")
			},
			wantFiles: map[string]string{"picture.png": "original"},
		},
		{
			name: "after files moved aside",
			j:    journal{State: journalRunning, FilesSwapping: true, HadFiles: true},
			setup: func(t *testing.T, dir string) {
				writeFile(t, filepath.Join(dir, "files.old", "picture.png"), "original")
			},
			wantFiles: map[string]string{"picture.png": "original"},
		},
		{
			name: "after both renames",
			j:    journal{State: journalRunning, FilesSwapping: true, HadFiles: true},
			setup: func(t *testing.T, dir string) {
				writeFile(t, filepath.Join(dir, "files", "restored.txt"), "new")
				writeFile(t, filepath.Join(dir, "files.old", "picture.png"), "original")
			},
			wantFiles: map[string]string{"picture.png": "original"},
		},
		{
			name: "after both renames without an original folder",
			j:    journal{State: journalRunning, FilesSwapping: true}, // HadFiles false
			setup: func(t *testing.T, dir string) {
				writeFile(t, filepath.Join(dir, "files", "restored.txt"), "new")
			},
			wantFiles: map[string]string{},
		},
		{
			name: "no swap intent",
			j:    journal{State: journalRunning}, // FilesSwapping false (old-format or database-only undo)
			setup: func(t *testing.T, dir string) {
				writeFile(t, filepath.Join(dir, "files", "picture.png"), "original")
				writeFile(t, filepath.Join(dir, "files.restore", "restored.txt"), "new")
			},
			wantFiles: map[string]string{"picture.png": "original"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			tc.setup(t, dir)

			if err := writeJournal(dir, &tc.j); err != nil {
				t.Fatal(err)
			}
			if err := Undo(t.Context(), mu, dir, &tc.j); err != nil {
				t.Fatalf("Undo: %v", err)
			}

			filesDir := filepath.Join(dir, "files")
			got := map[string]string{}
			_ = filepath.WalkDir(filesDir, func(p string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err // a missing folder is OK; other errors are not
				}
				data, err := os.ReadFile(p)
				if err != nil {
					return err
				}
				rel, _ := filepath.Rel(filesDir, p)
				got[filepath.ToSlash(rel)] = string(data)
				return nil
			})
			if tc.wantFiles != nil {
				if len(got) != len(tc.wantFiles) {
					t.Fatalf("files = %v, want %v", got, tc.wantFiles)
				}
				for name, content := range tc.wantFiles {
					if got[name] != content {
						t.Errorf("%s = %q, want %q", name, got[name], content)
					}
				}
			} else if len(got) != 0 {
				t.Errorf("files = %v, want empty or missing", got)
			}
			if _, err := os.Stat(filepath.Join(dir, "files.old")); !os.IsNotExist(err) {
				t.Error("files.old left behind")
			}
			if _, err := os.Stat(filepath.Join(dir, "files.restore")); !os.IsNotExist(err) {
				t.Error("files.restore left behind")
			}
		})
	}
}
