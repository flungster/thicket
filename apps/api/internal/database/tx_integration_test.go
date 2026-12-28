//go:build integration

package database_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/flungster/thicket/apps/api/internal/database"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/testdb"
)

func TestInTx(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := testdb.Setup(ctx, t).NewDB(ctx, t)
	write := func(q *db.Queries, key string) error {
		return q.UpsertSetting(ctx, db.UpsertSettingParams{Key: key, Value: []byte(`1`)})
	}
	stored := func(key string) bool {
		t.Helper()
		var found bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM settings WHERE key = $1)`, key).Scan(&found); err != nil {
			t.Fatal(err)
		}
		return found
	}
	boom := errors.New("boom")

	if err := database.InTx(ctx, pool, func(_ pgx.Tx, q *db.Queries) error { return write(q, "kept") }); err != nil {
		t.Fatal(err)
	}
	if !stored("kept") {
		t.Error("a nil return did not commit")
	}

	err := database.InTx(ctx, pool, func(_ pgx.Tx, q *db.Queries) error {
		return errors.Join(write(q, "failed"), boom)
	})
	if !errors.Is(err, boom) || stored("failed") {
		t.Errorf("err = %v, stored = %v; want boom and a rollback", err, stored("failed"))
	}

	func() {
		defer func() { _ = recover() }()
		_ = database.InTx(ctx, pool, func(_ pgx.Tx, q *db.Queries) error {
			_ = write(q, "panicked")
			panic("boom")
		})
	}()
	if stored("panicked") || pool.Stat().AcquiredConns() != 0 {
		t.Errorf("a panic left the write (%v) or the connection (%d)", stored("panicked"), pool.Stat().AcquiredConns())
	}

	// Inside a transaction it is a savepoint: only the failed part is undone.
	if err := database.InTx(ctx, pool, func(tx pgx.Tx, q *db.Queries) error {
		if err := write(q, "outer"); err != nil {
			return err
		}
		inner := database.InTx(ctx, tx, func(_ pgx.Tx, q *db.Queries) error {
			return errors.Join(write(q, "inner"), boom)
		})
		if !errors.Is(inner, boom) {
			t.Errorf("inner err = %v", inner)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !stored("outer") || stored("inner") {
		t.Errorf("outer = %v, inner = %v; want only outer", stored("outer"), stored("inner"))
	}
}
