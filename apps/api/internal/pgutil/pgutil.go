// Package pgutil holds the small pgtype conversions shared by every domain
// service (R1-F14). sqlc maps UUID columns to pgtype.UUID and text to
// pgtype.Text; these wrappers keep the call sites to one word.
package pgutil

import (
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// UUID wraps a google UUID as a valid pgtype.UUID for query parameters.
func UUID(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}

// FromUUID unwraps a pgtype.UUID; invalid becomes uuid.Nil.
func FromUUID(u pgtype.UUID) uuid.UUID {
	if !u.Valid {
		return uuid.Nil
	}
	return uuid.UUID(u.Bytes)
}

// Text wraps a string as a valid pgtype.Text; "" is NULL.
func Text(s string) pgtype.Text {
	if s == "" {
		return pgtype.Text{}
	}
	return pgtype.Text{String: s, Valid: true}
}

// TextPtr unwraps pgtype.Text to *string; NULL is nil.
func TextPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}

// IsUniqueViolation reports whether err is a Postgres unique-violation (23505).
func IsUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
