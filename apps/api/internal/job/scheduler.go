package job

// The daily-job scheduler (plan M2-T04b): a 1-minute tick enqueues each
// daily job once per day at its configured local time, deduplicated by the
// scheduledFor payload date (specs/configuration.md §2).

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/setting"
)

const (
	defaultTick        = time.Minute
	scheduledForLayout = "2006-01-02"
	timeOfDayLayout    = "15:04"
)

// schedule describes one daily job: the kind to enqueue, the "HH:MM"
// setting that names its local time, and an optional enable setting that
// must be true ("" = always enabled).
type schedule struct {
	kind       ref.JobKind
	timeKey    string
	enabledKey string
}

// dailySchedules are the jobs the scheduler owns (specs/configuration.md §2).
var dailySchedules = []schedule{
	{kind: ref.JobKindPurge, timeKey: "retention.purge_time"},
	{kind: ref.JobKindBackup, timeKey: "backup.time", enabledKey: "backup.enabled"},
	{kind: ref.JobKindExport, timeKey: "export.scheduled_markdown_time", enabledKey: "export.scheduled_markdown_enabled"},
}

// Scheduler enqueues the daily jobs. Start it once at boot; Stop ends the
// tick loop.
type Scheduler struct {
	pool     *pgxpool.Pool
	worker   *Worker // only kinds it can run are enqueued
	settings *setting.Service
	loc      *time.Location

	tick time.Duration
	now  func() time.Time // injectable for tests; nil means time.Now

	cancel  context.CancelFunc
	running sync.WaitGroup
}

// NewScheduler builds the scheduler over the pool for the daily jobs worker
// has a handler for; register the handlers first. TZ comes from the process
// environment (time.Local).
func NewScheduler(pool *pgxpool.Pool, worker *Worker) *Scheduler {
	return &Scheduler{
		pool:     pool,
		worker:   worker,
		settings: setting.New(db.New(pool)),
		loc:      time.Local,
		tick:     defaultTick,
	}
}

// Start launches the tick loop.
func (s *Scheduler) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.running.Go(func() { s.loop(ctx) })
}

// Stop ends the tick loop and waits for a running tick.
func (s *Scheduler) Stop() {
	if s.cancel != nil {
		s.cancel()
	}
	s.running.Wait()
}

func (s *Scheduler) loop(ctx context.Context) {
	ticker := time.NewTicker(s.tick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.Tick(ctx)
		}
	}
}

// Tick runs one scheduler pass: every due daily job with no job yet for
// today gets enqueued. RunAt is the configured time, so a job enqueued late
// (server was down) becomes due immediately.
func (s *Scheduler) Tick(ctx context.Context) {
	log := slog.With("component", "job-scheduler")
	q := db.New(s.pool)
	for _, sc := range dailySchedules {
		if _, ok := s.worker.handlers[sc.kind]; !ok {
			continue
		}
		if err := s.tickOne(ctx, q, sc); err != nil {
			log.Error("schedule job", "kind", sc.kind, "err", err)
		}
	}
}

func (s *Scheduler) tickOne(ctx context.Context, q *db.Queries, sc schedule) error {
	if sc.enabledKey != "" {
		enabled, err := s.settings.GetBool(ctx, sc.enabledKey)
		if err != nil {
			return fmt.Errorf("setting %s: %w", sc.enabledKey, err)
		}
		if !enabled {
			return nil
		}
	}
	hhmm, err := s.settings.GetString(ctx, sc.timeKey)
	if err != nil {
		return fmt.Errorf("setting %s: %w", sc.timeKey, err)
	}
	hour, minute, err := parseTimeOfDay(hhmm)
	if err != nil {
		return fmt.Errorf("setting %s: %w", sc.timeKey, err)
	}

	now := time.Now()
	if s.now != nil {
		now = s.now()
	}
	now = now.In(s.loc)
	fireAt := time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, s.loc)
	if now.Before(fireAt) {
		return nil
	}
	day := now.Format(scheduledForLayout)

	exists, err := q.JobExistsForScheduled(ctx, db.JobExistsForScheduledParams{
		JobKindKey:   sc.kind,
		ScheduledFor: day,
	})
	if err != nil {
		return fmt.Errorf("dedup %s: %w", sc.kind, err)
	}
	if exists {
		return nil
	}
	if _, err := Enqueue(ctx, s.pool, sc.kind, map[string]string{"scheduledFor": day}, fireAt.UTC()); err != nil {
		return err
	}
	slog.Info("scheduled job enqueued", "component", "job-scheduler", "kind", sc.kind, "scheduledFor", day)
	return nil
}

// parseTimeOfDay parses the "HH:MM" (24 h) form used by the settings.
func parseTimeOfDay(v string) (hour, minute int, err error) {
	t, err := time.Parse(timeOfDayLayout, v)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid time %q", v)
	}
	return t.Hour(), t.Minute(), nil
}
