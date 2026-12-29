package system

import (
	"errors"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/logx"
)

func TestEncodeDecodeCursor(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Microsecond)
	id := uuid.New()
	got := encodeCursor(now, id)
	ts, back, err := decodeCursor(got)
	if err != nil {
		t.Fatal(err)
	}
	if !ts.Equal(now) {
		t.Errorf("time = %v, want %v", ts, now)
	}
	if back != id {
		t.Errorf("id = %v, want %v", back, id)
	}
	if _, _, err := decodeCursor("not base64!!"); err == nil {
		t.Error("garbage cursor decoded")
	}
	if _, _, err := decodeCursor("bm9waXBl"); err == nil {
		t.Error("pipe-less cursor decoded")
	}
}

// The writable check probes the data directory itself: a file appears and
// goes again, and an unwritable directory fails the check.
func TestCheckDataDirWritable(t *testing.T) {
	h := &Handlers{DataDir: t.TempDir()}
	item := h.checkDataDirWritable()
	if !item.Ok || item.Name != CheckDataDirWritable {
		t.Errorf("writable dir: %+v", item)
	}

	locked := t.TempDir()
	if err := os.Chmod(locked, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	h = &Handlers{DataDir: locked}
	item = h.checkDataDirWritable()
	if item.Ok {
		t.Errorf("read-only dir reported writable: %+v", item)
	}
	if item.Message == nil || *item.Message == "" {
		t.Error("no failure message")
	}
}

// The migrations check rides on database.DB.MigrationsPending: no pending
// migrations is ok, pending ones or an error are not.
func TestCheckMigrations(t *testing.T) {
	if item := (&Handlers{}).checkMigrations(); item.Ok {
		t.Error("missing pending-func reported ok")
	}
	h := &Handlers{MigrationsPending: func() (int, error) { return 0, nil }}
	if item := h.checkMigrations(); !item.Ok {
		t.Errorf("no pending: %+v", item)
	}
	h = &Handlers{MigrationsPending: func() (int, error) { return 2, nil }}
	item := h.checkMigrations()
	if item.Ok || item.Message == nil || *item.Message == "" {
		t.Errorf("2 pending: %+v", item)
	}
	h = &Handlers{MigrationsPending: func() (int, error) { return 0, errBoom }}
	if item := h.checkMigrations(); item.Ok {
		t.Error("error reported ok")
	}
}

var errBoom = errors.New("boom")

// The entries filter is what GET /system/logs?level= rides on.
func TestRingEntriesLevelFilter(t *testing.T) {
	ring := logx.NewRing(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}), 10)
	log := slog.New(ring)
	log.Debug("d")
	log.Info("i")
	log.Warn("w")
	log.Error("e")

	if all := ring.Entries(slog.LevelDebug - 1); len(all) != 4 {
		t.Errorf("unfiltered = %d, want 4", len(all))
	}
	warnUp := ring.Entries(slog.LevelWarn)
	if len(warnUp) != 2 || warnUp[0].Level != slog.LevelWarn || warnUp[1].Level != slog.LevelError {
		t.Errorf("WARN+ = %+v", warnUp)
	}
}
