//go:build integration

package backup

// The restore endpoint's background runner (M7-T01e, API§2.11): maintenance
// was entered by the handler before the 202 (R8-F14), run stops the workers,
// a committed restore exits the process with status 0 (step 8), and a failed
// one restarts the workers and leaves maintenance. The HTTP surface is pinned
// by the api package's tests.

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestRestoreHandlerRunFailureLeavesMaintenance(t *testing.T) {
	e := newRestoreEnv(t)
	// An archive that is not a zip at all: Restore fails before it changes
	// anything, which is the failure path run() must survive.
	junk := filepath.Join(Dir(e.DataDir), "thicket-backup-20260101-000000-manual.zip")
	if err := os.MkdirAll(Dir(e.DataDir), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(junk, []byte("not a zip"), 0o600); err != nil {
		t.Fatal(err)
	}

	gate := &Gate{}
	var stops, restarts atomic.Int32
	var exits atomic.Int32
	h := &RestoreHandlers{
		DataDir:     e.DataDir,
		DatabaseURL: e.dbURL("thicket"),
		Migrations:  testMigrations(),
		Gate:        gate,
		Stop:        func() { stops.Add(1) },
		Restart:     func() { restarts.Add(1) },
		Exit:        func(int) { exits.Add(1) },
	}

	gate.Enter() // the handler enters maintenance before answering 202 (R8-F14)
	h.run(context.Background(), junk)

	if stops.Load() != 1 {
		t.Errorf("Stop calls = %d, want 1", stops.Load())
	}
	if restarts.Load() != 1 {
		t.Errorf("Restart calls = %d, want 1", restarts.Load())
	}
	if exits.Load() != 0 {
		t.Error("a failed restore must not exit the process")
	}
	if gate.Active() {
		t.Error("maintenance still on after a failed restore")
	}
	if h.running.Load() {
		t.Error("running flag still set after a failed restore")
	}
	// The old installation is untouched.
	if got := e.scalar("thicket", "SELECT count(*) FROM spaces"); got != int64(1) {
		t.Errorf("spaces = %v after the failed restore, want 1", got)
	}
}

func TestRestoreHandlerRunCommitExits(t *testing.T) {
	e := newRestoreEnv(t)
	archive := e.makeBackup()

	gate := &Gate{}
	var restarts atomic.Int32
	codes := make(chan int, 1)
	h := &RestoreHandlers{
		DataDir:     e.DataDir,
		DatabaseURL: e.dbURL("thicket"),
		Migrations:  testMigrations(),
		Gate:        gate,
		Restart:     func() { restarts.Add(1) },
		Exit:        func(code int) { codes <- code },
	}

	gate.Enter() // the handler enters maintenance before answering 202 (R8-F14)
	h.run(context.Background(), archive)

	select {
	case code := <-codes:
		if code != 0 {
			t.Errorf("exit code = %d, want 0", code)
		}
	default:
		t.Fatal("a committed restore must exit the process")
	}
	if restarts.Load() != 0 {
		t.Error("a committed restore must not restart the workers")
	}
	// The process is going down, so maintenance stays on; the journal says
	// the restore committed (step 8).
	if !gate.Active() {
		t.Error("maintenance switched off after a committed restore")
	}
	j, err := readJournal(e.DataDir)
	if err != nil || j == nil {
		t.Fatalf("read journal: %v", err)
	}
	if j.State != journalCommitted {
		t.Errorf("journal state = %q, want %q", j.State, journalCommitted)
	}
}
