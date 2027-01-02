package sleepermigrate

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	dbassets "github.com/Robert-litts/fantasy-football-archive/db"
)

const (
	embeddedDir     = "sleeper_migrations"
	advisoryLockKey = int64(0x534c50524d494752) // "SLPRMIGR"
)

var migrationFilePattern = regexp.MustCompile(`^(\d+)_(.+)\.sql$`)

// Migration represents a single goose-compatible SQL up migration.
type Migration struct {
	Version       int64
	Name          string
	UpSQL         string
	NoTransaction bool
}

// Result summarizes the outcome of running Up.
type Result struct {
	BaselineVersions    []int64
	AppliedVersions     []int64
	AlreadyAppliedCount int
	CurrentVersion      int64
}

// Status summarizes the current goose ledger state relative to available migrations.
type Status struct {
	CurrentVersion  int64
	AppliedVersions []int64
	PendingVersions []int64
}

// LoadMigrations reads and validates goose-formatted SQL migrations from fsys/dir,
// returning them sorted ascending by Version.
func LoadMigrations(fsys fs.FS, dir string) ([]Migration, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, fmt.Errorf("read migrations directory %q: %w", dir, err)
	}

	seen := make(map[int64]string)
	migrations := make([]Migration, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		match := migrationFilePattern.FindStringSubmatch(entry.Name())
		if match == nil {
			return nil, fmt.Errorf("invalid migration filename %q: expected <version>_<name>.sql", entry.Name())
		}
		version, err := strconv.ParseInt(match[1], 10, 64)
		if err != nil || version <= 0 {
			return nil, fmt.Errorf("invalid migration version in %q: must be a positive integer", entry.Name())
		}
		if prev, dup := seen[version]; dup {
			return nil, fmt.Errorf("duplicate migration version %d in %q and %q", version, prev, entry.Name())
		}
		seen[version] = entry.Name()

		raw, err := fs.ReadFile(fsys, path.Join(dir, entry.Name()))
		if err != nil {
			return nil, fmt.Errorf("read migration %q: %w", entry.Name(), err)
		}
		upSQL, noTx, err := parseGooseUp(string(raw), entry.Name())
		if err != nil {
			return nil, err
		}
		migrations = append(migrations, Migration{
			Version:       version,
			Name:          match[2],
			UpSQL:         upSQL,
			NoTransaction: noTx,
		})
	}

	sort.Slice(migrations, func(i, j int) bool {
		return migrations[i].Version < migrations[j].Version
	})
	return migrations, nil
}

func parseGooseUp(content, name string) (string, bool, error) {
	var (
		b    strings.Builder
		inUp bool
		noTx bool
	)
	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSuffix(rawLine, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "-- +goose NO TRANSACTION" {
			noTx = true
			continue
		}
		if trimmed == "-- +goose Up" {
			inUp = true
			continue
		}
		if trimmed == "-- +goose Down" {
			break
		}
		if !inUp {
			continue
		}
		if trimmed == "-- +goose StatementBegin" || trimmed == "-- +goose StatementEnd" {
			continue
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	upSQL := strings.TrimSpace(b.String())
	if upSQL == "" {
		return "", false, fmt.Errorf("migration %q has empty -- +goose Up section", name)
	}
	return upSQL, noTx, nil
}

// UpEmbedded applies all pending embedded Sleeper migrations.
func UpEmbedded(ctx context.Context, db *sql.DB) (Result, error) {
	return Up(ctx, db, dbassets.SleeperMigrationsFS, embeddedDir)
}

// InspectEmbedded inspects the goose ledger against embedded Sleeper migrations without modifying the DB.
func InspectEmbedded(ctx context.Context, db *sql.DB) (Status, error) {
	return Inspect(ctx, db, dbassets.SleeperMigrationsFS, embeddedDir)
}

// Inspect reads goose_db_version (if present) and reports applied vs pending migrations.
func Inspect(ctx context.Context, db *sql.DB, fsys fs.FS, dir string) (Status, error) {
	if db == nil {
		return Status{}, errors.New("database is not configured")
	}
	migrations, err := LoadMigrations(fsys, dir)
	if err != nil {
		return Status{}, err
	}

	var exists bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('goose_db_version') IS NOT NULL`).Scan(&exists); err != nil {
		return Status{}, fmt.Errorf("check goose_db_version table: %w", err)
	}

	applied := make(map[int64]bool)
	if exists {
		applied, _, err = loadAppliedVersions(ctx, db)
		if err != nil {
			return Status{}, err
		}
	}

	return buildStatus(migrations, applied), nil
}

// Up applies all pending goose-compatible migrations under a session-pinned advisory lock.
// If goose_db_version has no version history yet, it adopts any already-present historical
// Sleeper schema versions (1..5) so pre-goose databases never re-run non-idempotent DDL.
func Up(ctx context.Context, db *sql.DB, fsys fs.FS, dir string) (Result, error) {
	if db == nil {
		return Result{}, errors.New("database is not configured")
	}
	migrations, err := LoadMigrations(fsys, dir)
	if err != nil {
		return Result{}, err
	}

	conn, err := db.Conn(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("acquire migration connection: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock($1)`, advisoryLockKey); err != nil {
		return Result{}, fmt.Errorf("acquire migration advisory lock: %w", err)
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = conn.ExecContext(unlockCtx, `SELECT pg_advisory_unlock($1)`, advisoryLockKey)
	}()

	if err := ensureVersionTable(ctx, conn); err != nil {
		return Result{}, err
	}

	applied, hasHistory, err := loadAppliedVersions(ctx, conn)
	if err != nil {
		return Result{}, err
	}

	var res Result
	if !hasHistory {
		baselines, err := detectBaselineVersions(ctx, conn, migrations)
		if err != nil {
			return Result{}, err
		}
		if len(baselines) > 0 {
			if err := recordBaselineVersions(ctx, conn, baselines); err != nil {
				return Result{}, err
			}
			res.BaselineVersions = baselines
			for _, v := range baselines {
				applied[v] = true
			}
		}
	}

	for _, m := range migrations {
		if applied[m.Version] {
			res.AlreadyAppliedCount++
			continue
		}
		if err := applyMigration(ctx, conn, m); err != nil {
			return res, err
		}
		applied[m.Version] = true
		res.AppliedVersions = append(res.AppliedVersions, m.Version)
	}

	res.CurrentVersion = maxAppliedVersion(applied)
	return res, nil
}

type queryRower interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func ensureVersionTable(ctx context.Context, conn *sql.Conn) error {
	const ddl = `
CREATE TABLE IF NOT EXISTS goose_db_version (
    id serial PRIMARY KEY,
    version_id bigint NOT NULL,
    is_applied boolean NOT NULL,
    tstamp timestamp NULL DEFAULT now()
)`
	if _, err := conn.ExecContext(ctx, ddl); err != nil {
		return fmt.Errorf("ensure goose_db_version table: %w", err)
	}
	var count int64
	if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM goose_db_version`).Scan(&count); err != nil {
		return fmt.Errorf("count goose_db_version rows: %w", err)
	}
	if count == 0 {
		if _, err := conn.ExecContext(ctx, `INSERT INTO goose_db_version (version_id, is_applied) VALUES (0, true)`); err != nil {
			return fmt.Errorf("seed goose_db_version: %w", err)
		}
	}
	return nil
}

type ledgerEvent struct {
	version   int64
	isApplied bool
}

func reconstructAppliedVersions(events []ledgerEvent) (map[int64]bool, bool) {
	applied := make(map[int64]bool)
	hasHistory := false
	for _, ev := range events {
		if ev.version <= 0 {
			continue
		}
		hasHistory = true
		if ev.isApplied {
			applied[ev.version] = true
		} else {
			delete(applied, ev.version)
		}
	}
	return applied, hasHistory
}

func loadAppliedVersions(ctx context.Context, q queryRower) (map[int64]bool, bool, error) {
	rows, err := q.QueryContext(ctx, `SELECT version_id, is_applied FROM goose_db_version ORDER BY id ASC`)
	if err != nil {
		return nil, false, fmt.Errorf("query goose_db_version: %w", err)
	}
	defer rows.Close()

	var events []ledgerEvent
	for rows.Next() {
		var ev ledgerEvent
		if err := rows.Scan(&ev.version, &ev.isApplied); err != nil {
			return nil, false, fmt.Errorf("scan goose_db_version row: %w", err)
		}
		events = append(events, ev)
	}
	if err := rows.Close(); err != nil {
		return nil, false, fmt.Errorf("close goose_db_version rows: %w", err)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("iterate goose_db_version rows: %w", err)
	}

	applied, hasHistory := reconstructAppliedVersions(events)
	return applied, hasHistory, nil
}

func detectBaselineVersions(ctx context.Context, conn *sql.Conn, migrations []Migration) ([]int64, error) {
	available := make(map[int64]bool, len(migrations))
	for _, m := range migrations {
		available[m.Version] = true
	}

	checks := []struct {
		version int64
		fn      func(context.Context, *sql.Conn) (bool, error)
	}{
		{1, hasBaselineV1},
		{2, hasBaselineV2},
		{3, hasBaselineV3},
		{4, hasBaselineV4},
		{5, hasBaselineV5},
	}

	var baselines []int64
	for _, check := range checks {
		if !available[check.version] {
			continue
		}
		present, err := check.fn(ctx, conn)
		if err != nil {
			return nil, fmt.Errorf("detect baseline version %d: %w", check.version, err)
		}
		if present {
			baselines = append(baselines, check.version)
		}
	}
	return baselines, nil
}

func hasRelations(ctx context.Context, conn *sql.Conn, names ...string) (bool, error) {
	for _, name := range names {
		var exists bool
		if err := conn.QueryRowContext(ctx, `SELECT to_regclass($1) IS NOT NULL`, name).Scan(&exists); err != nil {
			return false, err
		}
		if !exists {
			return false, nil
		}
	}
	return true, nil
}

func hasBaselineV1(ctx context.Context, conn *sql.Conn) (bool, error) {
	return hasRelations(ctx, conn, "leagues", "teams", "players", "drafts", "matchups", "rosters")
}

func hasBaselineV2(ctx context.Context, conn *sql.Conn) (bool, error) {
	return hasRelations(ctx, conn, "playoff_bracket_matchups")
}

func hasBaselineV3(ctx context.Context, conn *sql.Conn) (bool, error) {
	var count int
	err := conn.QueryRowContext(ctx, `
SELECT count(*)
FROM pg_catalog.pg_attribute a
WHERE a.attnum > 0
  AND NOT a.attisdropped
  AND a.attrelid = to_regclass('leagues')
  AND a.attname IN ('previous_league_id', 'canonical_league_id')
`).Scan(&count)
	return count == 2, err
}

func hasBaselineV4(ctx context.Context, conn *sql.Conn) (bool, error) {
	return hasRelations(ctx, conn,
		"sleeper_sync_runs",
		"idx_sleeper_sync_runs_started_at",
		"idx_sleeper_sync_runs_players_refreshed",
	)
}

func hasBaselineV5(ctx context.Context, conn *sql.Conn) (bool, error) {
	var count int
	err := conn.QueryRowContext(ctx, `
SELECT count(*)
FROM pg_catalog.pg_attribute a
WHERE a.attnum > 0
  AND NOT a.attisdropped
  AND (
      (a.attrelid = to_regclass('matchups') AND a.attname IN ('starters_points', 'players_points'))
      OR (a.attrelid = to_regclass('rosters') AND a.attname = 'points')
  )
`).Scan(&count)
	return count == 3, err
}

func recordBaselineVersions(ctx context.Context, conn *sql.Conn, versions []int64) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin baseline transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, version := range versions {
		if _, err := tx.ExecContext(ctx, `INSERT INTO goose_db_version (version_id, is_applied) VALUES ($1, true)`, version); err != nil {
			return fmt.Errorf("record baseline version %d: %w", version, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit baseline transaction: %w", err)
	}
	return nil
}

func applyMigration(ctx context.Context, conn *sql.Conn, m Migration) error {
	if m.NoTransaction {
		if _, err := conn.ExecContext(ctx, m.UpSQL); err != nil {
			return fmt.Errorf("apply migration %05d_%s (no tx): %w", m.Version, m.Name, err)
		}
		if _, err := conn.ExecContext(ctx, `INSERT INTO goose_db_version (version_id, is_applied) VALUES ($1, true)`, m.Version); err != nil {
			return fmt.Errorf("record migration %05d_%s: %w", m.Version, m.Name, err)
		}
		return nil
	}

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration %05d_%s: %w", m.Version, m.Name, err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, m.UpSQL); err != nil {
		return fmt.Errorf("apply migration %05d_%s: %w", m.Version, m.Name, err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO goose_db_version (version_id, is_applied) VALUES ($1, true)`, m.Version); err != nil {
		return fmt.Errorf("record migration %05d_%s: %w", m.Version, m.Name, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migration %05d_%s: %w", m.Version, m.Name, err)
	}
	return nil
}

func buildStatus(migrations []Migration, applied map[int64]bool) Status {
	status := Status{
		CurrentVersion: maxAppliedVersion(applied),
	}
	for _, m := range migrations {
		if applied[m.Version] {
			status.AppliedVersions = append(status.AppliedVersions, m.Version)
		} else {
			status.PendingVersions = append(status.PendingVersions, m.Version)
		}
	}
	return status
}

func maxAppliedVersion(applied map[int64]bool) int64 {
	var maxVer int64
	for v, ok := range applied {
		if ok && v > maxVer {
			maxVer = v
		}
	}
	return maxVer
}
