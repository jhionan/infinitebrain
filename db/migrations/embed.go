// Package migrations exposes the embedded Goose SQL migration files.
package migrations

import "embed"

// FS contains all versioned PostgreSQL migrations.
//
//go:embed *.sql
var FS embed.FS
