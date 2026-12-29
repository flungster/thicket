package backup

import (
	"context"
	"fmt"
	"io/fs"
	"strings"
)

// BeforeUpgrade implements API§2.11 "Before an upgrade": when migrations
// are pending and the database already has applied migrations, take a
// PRE_UPGRADE backup first, so a failed migration has a way back. It is a
// no-op on a fresh database (nothing applied yet) and when nothing is
// pending. backup.enabled does not turn this off; the caller must not
// migrate when this returns an error.
func BeforeUpgrade(ctx context.Context, databaseURL, dataDir, appVersion string, migrationsFS fs.FS) (Info, bool, error) {
	conn, err := connectNamed(ctx, databaseURL)
	if err != nil {
		return Info{}, false, err
	}
	defer func() { _ = conn.Close(ctx) }()

	// A database without the migrations table is a fresh install.
	var hasTable bool
	if err := conn.QueryRow(ctx, `SELECT to_regclass('public.schema_migrations') IS NOT NULL`).Scan(&hasTable); err != nil {
		return Info{}, false, fmt.Errorf("backup: schema_migrations check: %w", err)
	}
	if !hasTable {
		return Info{}, false, nil
	}

	var appliedVersions []string
	rows, err := conn.Query(ctx, `SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		return Info{}, false, fmt.Errorf("backup: read applied migrations: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return Info{}, false, err
		}
		appliedVersions = append(appliedVersions, v)
	}
	if err := rows.Err(); err != nil {
		return Info{}, false, err
	}
	if len(appliedVersions) == 0 {
		return Info{}, false, nil
	}

	// Pending = embedded versions not yet applied.
	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		return Info{}, false, fmt.Errorf("backup: read migrations: %w", err)
	}
	applied := map[string]bool{}
	for _, v := range appliedVersions {
		applied[v] = true
	}
	var pending bool
	for _, e := range entries {
		v := e.Name()
		if idx := strings.Index(v, "_"); idx > 0 {
			v = v[:idx]
		}
		if !applied[v] {
			pending = true
			break
		}
	}
	if !pending {
		return Info{}, false, nil
	}

	newest := appliedVersions[len(appliedVersions)-1]
	info, err := Create(ctx, Params{
		DatabaseURL:   databaseURL,
		DataDir:       dataDir,
		Kind:          KindPreUpgrade,
		AppVersion:    appVersion,
		SchemaVersion: newest,
	})
	if err != nil {
		return Info{}, false, err
	}
	if _, err := Prune(Dir(dataDir), KindPreUpgrade, 3); err != nil {
		return info, true, fmt.Errorf("backup: prune pre-upgrade backups: %w", err)
	}
	return info, true, nil
}
