// Package db embeds the SQL migrations so the binaries that apply them need no
// files next to them (the container image holds one static executable).
package db

import "embed"

// Migrations holds migrations/NNNN_name.sql; see internal/migrate for the rules.
//
//go:embed migrations/*.sql
var Migrations embed.FS
