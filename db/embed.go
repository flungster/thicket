// Package db embeds the dbmate migrations so the API binary can run them on
// startup (engineering-standards.md §6: no separate migrate container).
package db

import "embed"

// Migrations contains db/migrations/*.sql, in filename (timestamp) order.
//
//go:embed migrations/*.sql
var Migrations embed.FS
