//go:build integration

package api_test

// The scheduled Markdown export (M6-T07, CFG§2): the scheduler's daily run
// writes the workspace ZIP into <exports>/scheduled/ and prunes the
// directory to export.scheduled_markdown_keep.

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/flungster/thicket/apps/api/internal/job"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

func TestScheduledMarkdownExport(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	spaceID := createSpaceReq(t, h, admin, map[string]any{"name": "Homelab"})
	newSpacePage(t, h, admin, spaceID, "Getting Started", nil)

	// Keep only 2 archives, and seed three older ones.
	resp, body := h.do(t, http.MethodPatch, "/settings", map[string]any{
		"export.scheduled_markdown_keep": 2,
	}, admin)
	statusCode(t, resp, body, http.StatusOK)

	dir := filepath.Join(h.dataDir, "exports", "scheduled")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, day := range []string{"2026-01-01", "2026-01-02", "2026-01-03"} {
		if err := os.WriteFile(filepath.Join(dir, "thicket-"+day+".zip"), []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// The scheduler's payload: only scheduledFor (M2-T04b).
	const day = "2026-12-28"
	row, err := job.Enqueue(context.Background(), h.pool, ref.JobKindExport,
		map[string]string{"scheduledFor": day}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if status := waitForJob(t, h, admin, row.ID.String()); status != "SUCCEEDED" {
		t.Fatalf("scheduled export status = %s", status)
	}

	path := filepath.Join(dir, "thicket-"+day+".zip")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("scheduled export missing: %v", err)
	}
	if info.Size() == 0 {
		t.Error("the scheduled archive is empty")
	}
	if data, err := os.ReadFile(path); err != nil || !strings.Contains(string(data), "PK") {
		t.Errorf("the scheduled archive is not a ZIP: %v", err)
	}

	// Keep-N: the two newest of the seeds plus today's run survive.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if len(names) != 2 {
		t.Fatalf("scheduled dir = %v, want keep=2", names)
	}
	want := map[string]bool{"thicket-2026-01-03.zip": true, "thicket-" + day + ".zip": true}
	for _, name := range names {
		if !want[name] {
			t.Errorf("unexpected archive kept: %s (all: %v)", name, names)
		}
	}
}
