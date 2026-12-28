//go:build integration

package job

// The daily-job scheduler (M2-T04b): due daily jobs are enqueued once per
// day with the scheduledFor payload date; a second tick dedups
// (specs/configuration.md §2).

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// handling returns a worker, never started, with handlers for kinds.
func handling(pool *pgxpool.Pool, kinds ...ref.JobKind) *Worker {
	w := NewWorker(pool)
	for _, kind := range kinds {
		w.Register(kind, func(context.Context, *db.Queries, json.RawMessage) (json.RawMessage, error) {
			return nil, nil
		})
	}
	return w
}

func scheduledForOf(t *testing.T, ctx context.Context, pool *pgxpool.Pool, kind ref.JobKind) (int, string) {
	t.Helper()
	var count int
	var day string
	err := pool.QueryRow(ctx,
		`SELECT count(*), coalesce(max(payload->>'scheduledFor'), '') FROM jobs
		 WHERE job_kind_key = $1 AND deleted_at IS NULL`, kind).Scan(&count, &day)
	if err != nil {
		t.Fatalf("scheduled jobs: %v", err)
	}
	return count, day
}

func TestSchedulerEnqueuesDueJobsOnce(t *testing.T) {
	pool, ctx := newPool(t)
	s := NewScheduler(pool, handling(pool, ref.JobKindPurge, ref.JobKindBackup, ref.JobKindExport))
	// Fixed clock: 05:00 local, past the default purge (03:30) and backup
	// (03:00) times; the scheduled markdown export is disabled by default.
	fixed := time.Date(2026, 12, 20, 5, 0, 0, 0, time.Local)
	s.now = func() time.Time { return fixed }

	s.Tick(ctx)

	purge, purgeDay := scheduledForOf(t, ctx, pool, ref.JobKindPurge)
	if purge != 1 || purgeDay != "2026-12-20" {
		t.Fatalf("PURGE: count=%d day=%q", purge, purgeDay)
	}
	backup, _ := scheduledForOf(t, ctx, pool, ref.JobKindBackup)
	if backup != 1 {
		t.Fatalf("BACKUP: count=%d", backup)
	}
	if export, _ := scheduledForOf(t, ctx, pool, ref.JobKindExport); export != 0 {
		t.Fatalf("EXPORT enqueued although disabled: %d", export)
	}

	// Second tick: dedup keeps one job per kind for the day.
	s.Tick(ctx)
	if purge, _ = scheduledForOf(t, ctx, pool, ref.JobKindPurge); purge != 1 {
		t.Fatalf("PURGE after second tick: %d", purge)
	}
	if backup, _ = scheduledForOf(t, ctx, pool, ref.JobKindBackup); backup != 1 {
		t.Fatalf("BACKUP after second tick: %d", backup)
	}

	// RunAt is the configured fire time (03:30 local for PURGE).
	var runAt time.Time
	if err := pool.QueryRow(ctx,
		`SELECT run_at FROM jobs WHERE job_kind_key = $1`, ref.JobKindPurge).Scan(&runAt); err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 12, 20, 3, 30, 0, 0, time.Local)
	if !runAt.Equal(want) {
		t.Fatalf("run_at = %v, want %v", runAt, want)
	}
}

// Before the configured time nothing is enqueued; a late tick after the
// time enqueues with a run_at already in the past (due immediately).
func TestSchedulerRespectsTimeAndLateTick(t *testing.T) {
	pool, ctx := newPool(t)
	s := NewScheduler(pool, handling(pool, ref.JobKindPurge, ref.JobKindBackup, ref.JobKindExport))
	day := time.Date(2026, 12, 20, 0, 0, 0, 0, time.Local)

	s.now = func() time.Time { return day.Add(time.Hour) } // 01:00, before all times
	s.Tick(ctx)
	if purge, _ := scheduledForOf(t, ctx, pool, ref.JobKindPurge); purge != 0 {
		t.Fatalf("PURGE enqueued before its time: %d", purge)
	}

	s.now = func() time.Time { return day.Add(6 * time.Hour) } // 06:00
	s.Tick(ctx)
	var runAt time.Time
	if err := pool.QueryRow(ctx,
		`SELECT run_at FROM jobs WHERE job_kind_key = $1`, ref.JobKindPurge).Scan(&runAt); err != nil {
		t.Fatalf("no PURGE job after 06:00 tick: %v", err)
	}
	if !runAt.Before(day.Add(6 * time.Hour)) {
		t.Fatalf("late enqueue run_at %v not immediately due", runAt)
	}
}

// A daily job nothing can run yet is not enqueued: it would only fail.
func TestSchedulerSkipsKindsWithoutHandler(t *testing.T) {
	pool, ctx := newPool(t)
	s := NewScheduler(pool, handling(pool, ref.JobKindPurge))
	s.now = func() time.Time { return time.Date(2026, 12, 20, 5, 0, 0, 0, time.Local) }

	s.Tick(ctx)

	if purge, _ := scheduledForOf(t, ctx, pool, ref.JobKindPurge); purge != 1 {
		t.Errorf("PURGE: count=%d, want 1", purge)
	}
	if backup, _ := scheduledForOf(t, ctx, pool, ref.JobKindBackup); backup != 0 {
		t.Errorf("BACKUP enqueued without a handler: %d", backup)
	}
}

// Stop waits for a running tick, so nothing uses the pool once it returns.
func TestSchedulerStopWaitsForTheTick(t *testing.T) {
	pool, _ := newPool(t)
	s := NewScheduler(pool, handling(pool, ref.JobKindPurge))
	s.tick = time.Millisecond
	inTick, finishTick := make(chan struct{}), make(chan struct{})
	var once sync.Once
	s.now = func() time.Time {
		once.Do(func() { close(inTick); <-finishTick })
		return time.Date(2026, 12, 20, 0, 0, 0, 0, time.Local)
	}
	s.Start()
	<-inTick
	stopped := make(chan struct{})
	go func() { s.Stop(); close(stopped) }()
	select {
	case <-stopped:
		t.Error("Stop returned during a tick")
	case <-time.After(50 * time.Millisecond):
	}
	close(finishTick)
	<-stopped
}
