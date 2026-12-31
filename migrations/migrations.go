// Package migrations embeds the schema changes that the server applies at startup.
package migrations

import "embed"

// Files holds one SQL file per version, applied in the order of their names.
//
//go:embed *.sql
var Files embed.FS
