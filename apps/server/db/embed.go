// Package db embeds the SQL migrations so the binary carries its own schema.
package db

import "embed"

//go:embed migrations/*.sql
var Files embed.FS
