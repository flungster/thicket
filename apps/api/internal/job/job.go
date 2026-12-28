// Package job is the durable job queue (specs/database.md §1.3): producers
// enqueue rows inside their own transactions, a small worker pool claims
// them (§11.5) and runs the registered handler, with exponential-backoff
// retries up to the job's max_attempts.
package job

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// Handler runs one claimed job. The returned value is stored in the job's
// result column (nil stores NULL); an error triggers the retry policy. The
// error goes to the log; WithMessage chooses what the job's creator sees, and
// Permanent skips the retries. ctx ends at the job's deadline and at shutdown,
// so a handler must pass it to every slow call and must not detach from it.
type Handler func(ctx context.Context, q *db.Queries, payload json.RawMessage) (json.RawMessage, error)

// Retry and pool timing (plan M2-T04): 30 s × 2^attempt capped at 1 h,
// 2 workers, shutdown grace 30 s. The fields exist so tests shorten them.
const (
	defaultWorkers     = 2
	defaultBackoffBase = 30 * time.Second
	backoffCeiling     = 1 * time.Hour
	defaultPoll        = time.Second
	defaultGrace       = 30 * time.Second
	// A job RUNNING this long has lost its worker. A live one never gets there:
	// defaultTimeout must stay shorter, or a job runs twice at once.
	staleAfter     = 1 * time.Hour
	defaultTimeout = 45 * time.Minute
	// Recording a job's outcome.
	recordTimeout = 30 * time.Second
	reclaimPeriod = time.Minute
	// How long Stop waits for a job it cancelled.
	cancelWait = time.Second
)

// Enqueue inserts a job row within the caller's transaction (or on the pool
// when no transaction is open). payload is JSON-marshalled; nil stores {}.
// A zero runAt means "now".
func Enqueue(ctx context.Context, exec db.DBTX, kind ref.JobKind, payload any, runAt time.Time) (db.Job, error) {
	return EnqueueAs(ctx, exec, kind, payload, runAt, nil)
}

// EnqueueAs is Enqueue with a recorded creator: the job is then visible to
// that user through GET /jobs/{jobId} (specs/api.md §2.10). A nil createdBy
// leaves the column NULL, visible to admins only.
func EnqueueAs(ctx context.Context, exec db.DBTX, kind ref.JobKind, payload any, runAt time.Time, createdBy *uuid.UUID) (db.Job, error) {
	body := []byte("{}")
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return db.Job{}, fmt.Errorf("marshal job payload: %w", err)
		}
		body = b
	}
	if runAt.IsZero() {
		runAt = time.Now().UTC()
	}
	row, err := db.New(exec).EnqueueJobBy(ctx, db.EnqueueJobByParams{
		JobKindKey: kind,
		Payload:    body,
		RunAt:      pgtype.Timestamptz{Time: runAt, Valid: true},
		CreatedBy:  pgutil.UUIDPtr(createdBy),
	})
	if err != nil {
		return db.Job{}, fmt.Errorf("enqueue %s job: %w", kind, err)
	}
	return row, nil
}

// Worker is the pool that drains the queue. Start it once; Stop waits for
// running jobs (up to the grace period), then cancels the unfinished ones and
// returns them to the queue.
type Worker struct {
	pool *pgxpool.Pool
	id   string

	handlers map[ref.JobKind]Handler

	// Tunables; the defaults match the plan's numbers.
	workers     int
	backoffBase time.Duration
	poll        time.Duration
	grace       time.Duration
	timeout     time.Duration

	cancel context.CancelFunc
	// jobs is the context of the running handlers; it outlives cancel.
	jobs       context.Context
	cancelJobs context.CancelFunc
	done       chan struct{}
	stopOnce   sync.Once

	inflight sync.WaitGroup // one entry per run goroutine
}

// NewWorker returns an unstarted Worker with a fresh worker identity. Register
// handlers before calling Start.
func NewWorker(pool *pgxpool.Pool) *Worker {
	return &Worker{
		pool:        pool,
		id:          uuid.NewString(),
		handlers:    map[ref.JobKind]Handler{},
		workers:     defaultWorkers,
		backoffBase: defaultBackoffBase,
		poll:        defaultPoll,
		grace:       defaultGrace,
		timeout:     defaultTimeout,
		done:        make(chan struct{}),
	}
}

// Register sets the handler for a job kind; it must be called before Start.
func (w *Worker) Register(kind ref.JobKind, h Handler) {
	w.handlers[kind] = h
}

// Start launches the worker pool. The workers stop when Stop is called or
// the process is done.
func (w *Worker) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel = cancel
	w.jobs, w.cancelJobs = context.WithCancel(context.Background())
	for range w.workers {
		w.inflight.Go(func() { w.run(ctx) })
	}
	w.inflight.Go(func() { w.reclaim(ctx) })
}

// reclaim returns stale RUNNING jobs to the queue, at start and then
// periodically.
func (w *Worker) reclaim(ctx context.Context) {
	log := slog.With("component", "job", "worker", w.id)
	ticker := time.NewTicker(reclaimPeriod)
	defer ticker.Stop()
	for {
		n, err := db.New(w.pool).ReclaimStaleJobs(ctx,
			pgtype.Timestamptz{Time: time.Now().Add(-staleAfter), Valid: true})
		if err != nil && ctx.Err() == nil {
			log.Error("reclaim stale jobs", "err", err)
		} else if n > 0 {
			log.Warn("reclaimed stale jobs", "jobs", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-w.done:
			return
		case <-ticker.C:
		}
	}
}

// run claims jobs until the worker is stopped. A panic in a handler becomes
// an ordinary failure so one bad job cannot kill the pool.
func (w *Worker) run(ctx context.Context) {
	log := slog.With("component", "job", "worker", w.id)
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.done:
			return
		default:
		}
		job, err := w.claim(ctx)
		switch {
		case err != nil:
			if ctx.Err() != nil {
				return
			}
			log.Error("claim job", "err", err)
		case job != nil:
			w.execute(*job) //nolint:contextcheck // a claimed job outlives ctx: it runs on w.jobs
		default:
			select {
			case <-ctx.Done():
				return
			case <-w.done:
				return
			case <-time.After(w.poll):
			}
		}
	}
}

// claim takes one due QUEUED job (§11.5); nil means the queue was empty.
func (w *Worker) claim(ctx context.Context) (*db.Job, error) {
	job, err := db.New(w.pool).ClaimJob(ctx, pgutil.Text(w.id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("claim: %w", err)
	}
	return &job, nil
}

// execute runs one claimed job to a terminal state or a re-queue. It always
// runs inside a run goroutine, so the worker's inflight wait covers it.
func (w *Worker) execute(job db.Job) {
	log := slog.With("component", "job", "worker", w.id,
		"job_id", pgutil.FromUUID(job.ID), "kind", job.JobKindKey)

	var result json.RawMessage
	var runErr error
	h, ok := w.handlers[job.JobKindKey]
	switch {
	case !ok:
		runErr = fmt.Errorf("no handler for kind %s", job.JobKindKey)
	default:
		handlerCtx, cancel := context.WithTimeout(w.jobs, w.timeout)
		// The handler may need its own job id (e.g. the export writes
		// under /data/exports/<job-id>/); JobID reads it back.
		runErr = w.guarded(withJobID(handlerCtx, job.ID), h, job.Payload, &result)
		cancel()
	}

	// The outcome of a finished job is recorded even during shutdown.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(w.jobs), recordTimeout)
	defer cancel()

	q := db.New(w.pool)
	id := job.ID
	if runErr == nil {
		if err := q.CompleteJob(ctx, db.CompleteJobParams{
			ID:       id,
			Result:   result,
			LockedBy: pgutil.Text(w.id),
		}); err != nil {
			log.Error("complete job", "err", err)
		} else {
			log.Info("job succeeded", "attempts", job.Attempts)
		}
		return
	}

	if w.jobs.Err() != nil {
		// Shutdown cancelled it, which is not a failure: Stop re-queues it.
		log.Warn("job cancelled by shutdown", "err", runErr)
		return
	}

	permanent := IsPermanent(runErr)
	if permanent || job.Attempts >= job.MaxAttempts {
		if err := q.FailJob(ctx, db.FailJobParams{
			ID:        id,
			LastError: pgutil.Text(PublicMessage(runErr)),
			LockedBy:  pgutil.Text(w.id),
		}); err != nil {
			log.Error("fail job", "err", err)
		} else {
			log.Error("job failed", "attempts", job.Attempts, "permanent", permanent, "err", runErr)
		}
		return
	}
	runAt := time.Now().UTC().Add(w.backoff(job.Attempts))
	if err := q.RescheduleJob(ctx, db.RescheduleJobParams{
		ID:        id,
		RunAt:     pgtype.Timestamptz{Time: runAt, Valid: true},
		LastError: pgutil.Text(PublicMessage(runErr)),
		LockedBy:  pgutil.Text(w.id),
	}); err != nil {
		log.Error("reschedule job", "err", err)
		return
	}
	log.Warn("job failed, retrying", "attempt", job.Attempts, "retry_at", runAt, "err", runErr)
}

// guarded runs a handler, turning a panic into an error.
func (w *Worker) guarded(ctx context.Context, h Handler, payload json.RawMessage, result *json.RawMessage) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("job panic: %v", r)
		}
	}()
	out, err := h(ctx, db.New(w.pool), payload)
	if out != nil {
		*result = out
	}
	return err
}

// Stop signals the pool and waits for running jobs until the grace period or
// ctx ends. Jobs still running then are cancelled and go back to QUEUED.
func (w *Worker) Stop(ctx context.Context) error {
	w.stopOnce.Do(func() {
		close(w.done)
		if w.cancel != nil {
			w.cancel()
		}
	})
	finished := make(chan struct{})
	go func() {
		w.inflight.Wait()
		close(finished)
	}()
	select {
	case <-finished:
		return nil
	case <-ctx.Done():
	case <-time.After(w.grace):
	}
	slog.Warn("jobs unfinished at shutdown, re-queueing", "worker", w.id)
	// Cancel before releasing: a job that commits after its release would run
	// a second time.
	w.cancelJobs()
	select {
	case <-finished:
	case <-time.After(cancelWait):
	}
	// ctx may have ended already.
	releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return db.New(w.pool).ReleaseLockedJobs(releaseCtx, pgutil.Text(w.id))
}

// backoff is the retry delay after the given (already incremented) attempt
// count: 30 s × 2^(attempt-1), capped at 1 h.
func (w *Worker) backoff(attempts int32) time.Duration {
	d := w.backoffBase
	for i := int32(1); i < attempts; i++ {
		d *= 2
		if d >= backoffCeiling {
			return backoffCeiling
		}
	}
	if d > backoffCeiling {
		return backoffCeiling
	}
	return d
}
