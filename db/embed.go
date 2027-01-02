package dbassets

import "embed"

// SleeperMigrationsFS embeds all SQL migrations under db/sleeper_migrations.
//
//go:embed sleeper_migrations/*.sql
var SleeperMigrationsFS embed.FS
