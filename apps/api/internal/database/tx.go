package database

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/flungster/thicket/apps/api/internal/db"
)

// Beginner starts a transaction: the pool, or a transaction for a savepoint.
type Beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// InTx runs fn in one transaction: it commits when fn returns nil and rolls
// back on an error or a panic. Anything that must only happen after the commit,
// such as deleting a file, belongs after InTx.
func InTx(ctx context.Context, b Beginner, fn func(pgx.Tx, *db.Queries) error) error {
	return pgx.BeginFunc(ctx, b, func(tx pgx.Tx) error { return fn(tx, db.New(tx)) })
}
