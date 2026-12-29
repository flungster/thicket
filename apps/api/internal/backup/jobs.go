package backup

// The BACKUP job handler (M7-T01d, API§2.11): one handler serves the
// daily schedule (an empty payload, or one carrying only scheduledFor, is
// a SCHEDULED backup) and the manual POST /backups run (payload
// {"kind":"MANUAL"}). After a scheduled run the SCHEDULED kind is pruned
// to backup.keep; MANUAL is never pruned.

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/job"
	"github.com/flungster/thicket/apps/api/internal/setting"
)

// defaultKeep is backup.keep's default when the setting cannot be read
// (CFG§2): the daily schedule keeps a week.
const defaultKeep = 7

// JobService runs BACKUP jobs over the live database and the data directory.
type JobService struct {
	pool        *pgxpool.Pool
	DatabaseURL string
	DataDir     string
	AppVersion  string
	Settings    *setting.Service
	Now         func() time.Time // injectable for tests; nil means time.Now
}

// NewJobService builds the BACKUP job handler's dependencies.
func NewJobService(pool *pgxpool.Pool, databaseURL, dataDir, appVersion string, settings *setting.Service) *JobService {
	return &JobService{
		pool:        pool,
		DatabaseURL: databaseURL,
		DataDir:     dataDir,
		AppVersion:  appVersion,
		Settings:    settings,
	}
}

type backupJobPayload struct {
	Kind         string `json:"kind,omitempty"`
	ScheduledFor string `json:"scheduledFor,omitempty"`
}

type backupJobResult struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"sizeBytes"`
	Kind      string `json:"kind"`
}

// BackupHandler runs one BACKUP job.
func (s *JobService) BackupHandler(ctx context.Context, _ *db.Queries, payload json.RawMessage) (json.RawMessage, error) {
	var p backupJobPayload
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, job.Permanent(fmt.Errorf("backup payload: %w", err))
		}
	}
	kind := KindScheduled
	if p.Kind == KindManual.JSON() {
		kind = KindManual
	}

	now := time.Now().UTC()
	if s.Now != nil {
		now = s.Now()
	}
	schemaVersion, err := LatestSchemaVersion(ctx, s.pool)
	if err != nil {
		return nil, job.WithMessage(err, "The backup could not be completed.")
	}
	info, err := Create(ctx, Params{
		DatabaseURL:   s.DatabaseURL,
		DataDir:       s.DataDir,
		Kind:          kind,
		AppVersion:    s.AppVersion,
		SchemaVersion: schemaVersion,
		Now:           now,
	})
	if err != nil {
		return nil, job.WithMessage(err, "The backup could not be completed.")
	}

	if kind == KindScheduled {
		keep := defaultKeep
		if s.Settings != nil {
			if n, err := s.Settings.GetInt(ctx, "backup.keep"); err == nil && n > 0 {
				keep = n
			}
		}
		if _, err := Prune(Dir(s.DataDir), KindScheduled, keep); err != nil {
			// The backup exists; pruning is housekeeping, not a failure.
			return json.Marshal(backupJobResult{Name: info.Name, SizeBytes: info.SizeBytes, Kind: kind.JSON()})
		}
	}
	return json.Marshal(backupJobResult{Name: info.Name, SizeBytes: info.SizeBytes, Kind: kind.JSON()})
}
