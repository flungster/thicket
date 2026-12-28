//go:build integration

package job

// Job queue behaviour (M2-T04a): claim exclusivity with 2 workers,
// retry with backoff, FAILED after max attempts, and shutdown returning
// unfinished jobs to QUEUED (specs/database.md §11.5).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/testdb"
)

func newPool(t *testing.T) (*pgxpool.Pool, context.Context) {
	t.Helper()
	ctx := context.Background()
	h := testdb.Setup(ctx, t)
	return h.NewDB(ctx, t), ctx
}

// newTestWorker returns a started worker with short test timing.
func newTestWorker(t *testing.T, pool *pgxpool.Pool) *Worker {
	t.Helper()
	w := NewWorker(pool)
	w.backoffBase = 5 * time.Millisecond
	w.poll = 5 * time.Millisecond
	w.grace = 200 * time.Millisecond
	w.Start()
	t.Cleanup(func() {
		if err := w.Stop(context.Background()); err != nil {
			t.Errorf("stop: %v", err)
		}
	})
	return w
}

func jobStatus(t *testing.T, ctx context.Context, pool *pgxpool.Pool, id pgtype.UUID) (string, int32, *time.Time) {
	t.Helper()
	var status string
	var attempts int32
	var finished *time.Time
	err := pool.QueryRow(ctx,
		`SELECT job_status_key, attempts, finished_at FROM jobs WHERE id = $1`,
		id).Scan(&status, &attempts, &finished)
	if err != nil {
		t.Fatalf("job lookup: %v", err)
	}
	return status, attempts, finished
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", what)
}

// Two workers never run the same job, and every job runs exactly once.
func TestClaimExclusivity(t *testing.T) {
	pool, ctx := newPool(t)
	for i := 0; i < 10; i++ {
		if _, err := Enqueue(ctx, pool, ref.JobKindSearchIndex, map[string]int{"id": i}, time.Time{}); err != nil {
			t.Fatal(err)
		}
	}

	var (
		mu         sync.Mutex
		ran        = map[int]int{}
		concurrent int
		peak       int
	)
	w := NewWorker(pool)
	w.backoffBase = time.Millisecond
	w.poll = time.Millisecond
	w.Register(ref.JobKindSearchIndex, func(_ context.Context, _ *db.Queries, payload json.RawMessage) (json.RawMessage, error) {
		var p struct{ ID int }
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, err
		}
		mu.Lock()
		concurrent++
		if concurrent > peak {
			peak = concurrent
		}
		mu.Unlock()
		time.Sleep(20 * time.Millisecond) // overlap window
		mu.Lock()
		concurrent--
		ran[p.ID]++
		mu.Unlock()
		return nil, nil
	})
	w.Start()
	t.Cleanup(func() { _ = w.Stop(context.Background()) })

	waitFor(t, "all jobs done", func() bool {
		mu.Lock()
		defer mu.Unlock()
		total := 0
		for _, n := range ran {
			total += n
		}
		return total == 10
	})
	if len(ran) != 10 {
		t.Fatalf("ran ids = %v, want 10 distinct", ran)
	}
	for id, n := range ran {
		if n != 1 {
			t.Fatalf("job %d ran %d times", id, n)
		}
	}
	if peak > w.workers {
		t.Fatalf("peak concurrency %d > workers %d", peak, w.workers)
	}
	if peak < 2 {
		t.Logf("note: both workers never overlapped (peak %d)", peak)
	}
}

// A failed attempt re-queues with backoff and the retry succeeds.
func TestRetryBackoff(t *testing.T) {
	pool, ctx := newPool(t)
	job, err := Enqueue(ctx, pool, ref.JobKindSearchIndex, map[string]string{"k": "v"}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	// A long-enough backoff that the test can inspect the reschedule
	// before pulling run_at forward.
	const base = 300 * time.Millisecond

	var calls int
	w := newTestWorker(t, pool)
	w.backoffBase = base
	w.Register(ref.JobKindSearchIndex, func(_ context.Context, _ *db.Queries, payload json.RawMessage) (json.RawMessage, error) {
		calls++
		if calls == 1 {
			return nil, errors.New("open /data/secret: boom")
		}
		var p map[string]string
		if err := json.Unmarshal(payload, &p); err != nil || p["k"] != "v" {
			t.Errorf("payload = %s (err %v)", payload, err)
		}
		return json.RawMessage(`{"done":true}`), nil
	})

	// The failure re-queues the job: run_at carries the backoff delay and
	// last_error a message that is safe to show, not the error itself.
	var retryAt time.Time
	var lastErr *string
	waitFor(t, "job to be rescheduled", func() bool {
		var status string
		err := pool.QueryRow(ctx,
			`SELECT job_status_key, run_at, last_error FROM jobs WHERE id = $1`, job.ID).
			Scan(&status, &retryAt, &lastErr)
		return err == nil && status == string(ref.JobStatusQueued) && lastErr != nil
	})
	if *lastErr != "The job failed." {
		t.Fatalf("last_error = %q", *lastErr)
	}
	if delay := time.Until(retryAt); delay <= 0 || delay > base {
		t.Fatalf("backoff delay = %v, want (0, %v]", delay, base)
	}

	// Pull the retry forward and let it succeed.
	if _, err := pool.Exec(ctx, `UPDATE jobs SET run_at = now() WHERE id = $1`, job.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "job to succeed", func() bool {
		status, _, _ := jobStatus(t, ctx, pool, job.ID)
		return status == string(ref.JobStatusSucceeded)
	})
	if calls != 2 {
		t.Fatalf("handler calls = %d, want 2", calls)
	}
	status, attempts, _ := jobStatus(t, ctx, pool, job.ID)
	if status != string(ref.JobStatusSucceeded) || attempts != 2 {
		t.Fatalf("status=%s attempts=%d", status, attempts)
	}
}

// After max attempts the job is FAILED with the last error recorded.
func TestFailAfterMaxAttempts(t *testing.T) {
	pool, ctx := newPool(t)
	job, err := Enqueue(ctx, pool, ref.JobKindPurge, nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE jobs SET max_attempts = 2 WHERE id = $1`, job.ID); err != nil {
		t.Fatal(err)
	}

	var calls int
	w := newTestWorker(t, pool)
	w.Register(ref.JobKindPurge, func(_ context.Context, _ *db.Queries, _ json.RawMessage) (json.RawMessage, error) {
		calls++
		return nil, fmt.Errorf("handler: %w", WithMessage(errors.New("nope"), "You ran out of luck."))
	})

	waitFor(t, "job to fail", func() bool {
		status, _, _ := jobStatus(t, ctx, pool, job.ID)
		return status == string(ref.JobStatusFailed)
	})
	stored, err := db.New(pool).GetJobById(ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := stored.LastError.String; got != "You ran out of luck." {
		t.Errorf("last_error = %q, want the handler's message", got)
	}
	if calls != 2 {
		t.Fatalf("handler calls = %d, want 2 (max_attempts)", calls)
	}
	_, attempts, finished := jobStatus(t, ctx, pool, job.ID)
	if attempts != 2 || finished == nil {
		t.Fatalf("attempts=%d finished=%v", attempts, finished)
	}
}

// Stop waits for running jobs; ones that outlive the grace period go back
// to QUEUED with no claim.
func TestShutdownRequeuesUnfinished(t *testing.T) {
	pool, ctx := newPool(t)
	job, err := Enqueue(ctx, pool, ref.JobKindBackup, nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}

	started := make(chan struct{})
	release := make(chan struct{})
	w := NewWorker(pool)
	w.backoffBase = time.Millisecond
	w.poll = time.Millisecond
	w.grace = 100 * time.Millisecond
	w.workers = 1
	w.Register(ref.JobKindBackup, func(_ context.Context, _ *db.Queries, _ json.RawMessage) (json.RawMessage, error) {
		close(started)
		<-release
		return nil, nil
	})
	w.Start()

	<-started
	stopErr := make(chan error, 1)
	go func() { stopErr <- w.Stop(context.Background()) }()

	// The grace period expires while the job still runs.
	select {
	case err := <-stopErr:
		t.Fatalf("Stop returned before the grace period: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	if err := <-stopErr; err != nil {
		t.Fatalf("stop: %v", err)
	}
	status, _, _ := jobStatus(t, ctx, pool, job.ID)
	if status != string(ref.JobStatusSucceeded) {
		t.Fatalf("graceful finish: status = %s", status)
	}

	// Now the hard path: a job that never finishes is re-queued.
	job2, err := Enqueue(ctx, pool, ref.JobKindBackup, nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	stuck := make(chan struct{})
	t.Cleanup(func() { close(stuck) })
	w2 := NewWorker(pool)
	w2.backoffBase = time.Millisecond
	w2.poll = time.Millisecond
	w2.grace = 50 * time.Millisecond
	w2.workers = 1
	w2.Register(ref.JobKindBackup, func(_ context.Context, _ *db.Queries, _ json.RawMessage) (json.RawMessage, error) {
		<-stuck
		return nil, nil
	})
	w2.Start()
	waitFor(t, "second job claimed", func() bool {
		var status string
		_ = pool.QueryRow(ctx, `SELECT job_status_key FROM jobs WHERE id = $1`, job2.ID).Scan(&status)
		return status == string(ref.JobStatusRunning)
	})
	if err := w2.Stop(context.Background()); err != nil {
		t.Fatalf("stop: %v", err)
	}
	var finalStatus string
	var lockedBy *string
	if err := pool.QueryRow(ctx,
		`SELECT job_status_key, locked_by FROM jobs WHERE id = $1`, job2.ID).Scan(&finalStatus, &lockedBy); err != nil {
		t.Fatal(err)
	}
	if finalStatus != string(ref.JobStatusQueued) || lockedBy != nil {
		t.Fatalf("after shutdown: status=%s locked_by=%v", finalStatus, lockedBy)
	}
}

// A job left RUNNING by a crashed worker is claimed again once it is stale;
// a recently started one is left to its worker.
func TestStaleRunningJobsAreReclaimed(t *testing.T) {
	pool, ctx := newPool(t)
	orphan := func(age time.Duration, attempts int) pgtype.UUID {
		t.Helper()
		row, err := Enqueue(ctx, pool, ref.JobKindSearchIndex, nil, time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx,
			`UPDATE jobs SET job_status_key = 'RUNNING', locked_by = 'dead', started_at = $2, attempts = $3
			 WHERE id = $1`, row.ID, time.Now().Add(-age), attempts); err != nil {
			t.Fatal(err)
		}
		return row.ID
	}
	stale := orphan(2*time.Hour, 1)
	spent := orphan(2*time.Hour, 5)
	fresh := orphan(time.Minute, 1)

	w := NewWorker(pool)
	w.poll = 5 * time.Millisecond
	w.Register(ref.JobKindSearchIndex, func(context.Context, *db.Queries, json.RawMessage) (json.RawMessage, error) {
		return nil, nil
	})
	w.Start()
	t.Cleanup(func() { _ = w.Stop(context.Background()) })

	waitFor(t, "the stale job to succeed", func() bool {
		status, _, _ := jobStatus(t, ctx, pool, stale)
		return status == "SUCCEEDED"
	})
	if status, _, finished := jobStatus(t, ctx, pool, spent); status != "FAILED" || finished == nil {
		t.Errorf("job out of attempts = %s, want FAILED", status)
	}
	if status, _, _ := jobStatus(t, ctx, pool, fresh); status != "RUNNING" {
		t.Errorf("fresh job = %s, want RUNNING", status)
	}
}

// A caller that is out of time does not wait for the grace period: the job is
// cancelled and goes back to the queue, without counting as failed.
func TestStopHonoursItsContext(t *testing.T) {
	pool, ctx := newPool(t)
	job, err := Enqueue(ctx, pool, ref.JobKindBackup, nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE jobs SET max_attempts = 1 WHERE id = $1`, job.ID); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	w := NewWorker(pool)
	w.poll = time.Millisecond
	w.grace = 20 * time.Second
	w.Register(ref.JobKindBackup, func(ctx context.Context, _ *db.Queries, _ json.RawMessage) (json.RawMessage, error) {
		close(started)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(5 * time.Second):
			return nil, nil
		}
	})
	w.Start()
	<-started

	expired, cancel := context.WithCancel(ctx)
	cancel()
	begin := time.Now()
	if err := w.Stop(expired); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if took := time.Since(begin); took > 2*time.Second {
		t.Errorf("Stop took %v with an expired context", took)
	}
	if status, _, _ := jobStatus(t, ctx, pool, job.ID); status != string(ref.JobStatusQueued) {
		t.Errorf("status = %s, want QUEUED", status)
	}
}

// A job that hangs is cut off at its deadline and retried, so it cannot hold a
// worker for ever or still run when it is reclaimed as stale.
func TestJobDeadline(t *testing.T) {
	if defaultTimeout >= staleAfter {
		t.Errorf("deadline %v must end a job before it is stale (%v)", defaultTimeout, staleAfter)
	}
	pool, ctx := newPool(t)
	w := newTestWorker(t, pool)
	w.timeout = 50 * time.Millisecond
	w.backoffBase = time.Hour
	w.Register(ref.JobKindBackup, func(ctx context.Context, _ *db.Queries, _ json.RawMessage) (json.RawMessage, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})
	job, err := Enqueue(ctx, pool, ref.JobKindBackup, nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the hanging job to be rescheduled", func() bool {
		stored, err := db.New(pool).GetJobById(ctx, job.ID)
		return err == nil && stored.JobStatusKey == ref.JobStatusQueued && stored.LastError.Valid
	})
}

// A permanent failure is not retried.
func TestPermanentFailure(t *testing.T) {
	pool, ctx := newPool(t)
	w := newTestWorker(t, pool)
	w.Register(ref.JobKindPurge, func(context.Context, *db.Queries, json.RawMessage) (json.RawMessage, error) {
		return nil, fmt.Errorf("handler: %w", Permanent(WithMessage(errors.New("nope"), "No access.")))
	})
	job, err := Enqueue(ctx, pool, ref.JobKindPurge, nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the job to fail", func() bool {
		status, _, _ := jobStatus(t, ctx, pool, job.ID)
		return status == string(ref.JobStatusFailed)
	})
	stored, err := db.New(pool).GetJobById(ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Attempts != 1 || stored.LastError.String != "No access." {
		t.Errorf("attempts = %d, last_error = %q", stored.Attempts, stored.LastError.String)
	}
}
