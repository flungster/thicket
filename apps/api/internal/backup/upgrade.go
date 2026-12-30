package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// upgradeStateFileName records the PRE_UPGRADE backup taken for one app
// version, so a failed migration that restarts repeatedly does not keep
// taking new ones and pruning the pristine copy away (R8-F11).
const upgradeStateFileName = "upgrade-state.json"

// upgradeState is the content of <DataDir>/upgrade-state.json.
type upgradeState struct {
	AppVersion string `json:"appVersion"`
	BackupName string `json:"backupName"`
}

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
		RemoveUpgradeState(dataDir) // nothing applied, so nothing pending (R8-F11)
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
		RemoveUpgradeState(dataDir) // nothing applied, so nothing pending (R8-F11)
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
		RemoveUpgradeState(dataDir) // nothing pending: the state is stale (R8-F11)
		return Info{}, false, nil
	}

	// A backup taken for this same version already covers the current schema:
	// reuse it, so repeated restarts of a failed migration do not prune the
	// pristine copy away (R8-F11).
	if st, err := readUpgradeState(dataDir); err != nil {
		return Info{}, false, err
	} else if st != nil && st.AppVersion == appVersion {
		if _, serr := os.Stat(filepath.Join(Dir(dataDir), st.BackupName)); serr == nil {
			return Info{}, false, nil
		} else if !errors.Is(serr, os.ErrNotExist) {
			return Info{}, false, fmt.Errorf("backup: check for %s: %w", st.BackupName, serr)
		}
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

	// Record the backup so a restart of this version skips another dump. The
	// file is removed after a successful migration or when nothing is pending.
	if err := writeUpgradeState(dataDir, &upgradeState{AppVersion: appVersion, BackupName: info.Name}); err != nil {
		return Info{}, false, fmt.Errorf("backup: record upgrade state: %w", err)
	}

	if _, err := Prune(Dir(dataDir), KindPreUpgrade, 3); err != nil {
		return info, true, fmt.Errorf("backup: prune pre-upgrade backups: %w", err)
	}
	return info, true, nil
}

// readUpgradeState loads <DataDir>/upgrade-state.json; a missing file yields
// nil, not an error (R8-F11).
func readUpgradeState(dataDir string) (*upgradeState, error) {
	data, err := os.ReadFile(filepath.Join(dataDir, upgradeStateFileName))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("backup: read upgrade state: %w", err)
	}
	var st upgradeState
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, fmt.Errorf("backup: parse upgrade state: %w", err)
	}
	return &st, nil
}

// writeUpgradeState saves <DataDir>/upgrade-state.json (R8-F11).
func writeUpgradeState(dataDir string, st *upgradeState) error {
	data, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("backup: encode upgrade state: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, upgradeStateFileName), data, 0o600); err != nil {
		return fmt.Errorf("backup: write upgrade state: %w", err)
	}
	return nil
}

// RemoveUpgradeState deletes <DataDir>/upgrade-state.json; it is a no-op when
// the file is missing. The caller runs it after a successful migration; a
// failed removal must not block startup (R8-F11).
func RemoveUpgradeState(dataDir string) { _ = os.Remove(filepath.Join(dataDir, upgradeStateFileName)) }
