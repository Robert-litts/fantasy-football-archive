//go:build live

package sleepermigrate

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	dbassets "github.com/Robert-litts/fantasy-football-archive/db"
	"github.com/lib/pq"
)

func openMigrateTestAdminDB(t *testing.T, ctx context.Context) (*sql.DB, string) {
	t.Helper()
	// SAFETY: Never fall back to SLEEPER_DATABASE_URL or LIVE_SLEEPER_DATABASE_URL.
	// This test creates/drops schemas and applies DDL only against a dedicated ephemeral DB.
	dsn := strings.TrimSpace(os.Getenv("SLEEPER_MIGRATE_TEST_DATABASE_URL"))
	if dsn == "" {
		if os.Getenv("LIVE_DB_REQUIRED") == "true" {
			t.Fatal("LIVE_DB_REQUIRED=true but SLEEPER_MIGRATE_TEST_DATABASE_URL is not set")
		}
		t.Skip("set SLEEPER_MIGRATE_TEST_DATABASE_URL to run Sleeper migrator integration tests")
	}
	conn, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("sql.Open(admin): %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := conn.PingContext(ctx); err != nil {
		t.Fatalf("ping SLEEPER_MIGRATE_TEST_DATABASE_URL: %v", err)
	}
	return conn, dsn
}

func openIsolatedSchemaDB(t *testing.T, ctx context.Context, admin *sql.DB, baseDSN, schema string) *sql.DB {
	t.Helper()
	quoted := pq.QuoteIdentifier(schema)
	if _, err := admin.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+quoted+" CASCADE"); err != nil {
		t.Fatalf("drop schema %s: %v", schema, err)
	}
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatalf("create schema %s: %v", schema, err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = admin.ExecContext(cleanupCtx, "DROP SCHEMA IF EXISTS "+quoted+" CASCADE")
	})

	parsed, err := url.Parse(baseDSN)
	if err != nil {
		t.Fatalf("url.Parse: %v", err)
	}
	q := parsed.Query()
	q.Set("options", "-csearch_path="+schema)
	parsed.RawQuery = q.Encode()

	db, err := sql.Open("postgres", parsed.String())
	if err != nil {
		t.Fatalf("sql.Open(schema %s): %v", schema, err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping schema %s: %v", schema, err)
	}
	return db
}

func applyEmbeddedUpSQL(t *testing.T, ctx context.Context, db *sql.DB, versions ...int64) {
	t.Helper()
	migrations, err := LoadMigrations(dbassets.SleeperMigrationsFS, embeddedDir)
	if err != nil {
		t.Fatalf("LoadMigrations: %v", err)
	}
	byVer := make(map[int64]Migration, len(migrations))
	for _, m := range migrations {
		byVer[m.Version] = m
	}
	for _, v := range versions {
		m, ok := byVer[v]
		if !ok {
			t.Fatalf("migration %d not found", v)
		}
		if _, err := db.ExecContext(ctx, m.UpSQL); err != nil {
			t.Fatalf("apply raw migration %d: %v", v, err)
		}
	}
}

func assertV5ColumnsPresent(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatalf("db.Conn: %v", err)
	}
	defer conn.Close()
	ok, err := hasBaselineV5(ctx, conn)
	if err != nil || !ok {
		t.Fatalf("hasBaselineV5 = (%t, %v), want (true, nil)", ok, err)
	}
}

func TestSleeperMigrateLiveScenarios(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	admin, baseDSN := openMigrateTestAdminDB(t, ctx)

	t.Run("empty database applies all migrations and is idempotent", func(t *testing.T) {
		db := openIsolatedSchemaDB(t, ctx, admin, baseDSN, "mig_test_empty")

		preStatus, err := InspectEmbedded(ctx, db)
		if err != nil {
			t.Fatalf("InspectEmbedded(pre): %v", err)
		}
		if preStatus.CurrentVersion != 0 || !slices.Equal(preStatus.PendingVersions, []int64{1, 2, 3, 4, 5}) {
			t.Fatalf("preStatus = %+v, want current=0 pending=[1 2 3 4 5]", preStatus)
		}

		res1, err := UpEmbedded(ctx, db)
		if err != nil {
			t.Fatalf("UpEmbedded(1): %v", err)
		}
		if len(res1.BaselineVersions) != 0 || !slices.Equal(res1.AppliedVersions, []int64{1, 2, 3, 4, 5}) || res1.CurrentVersion != 5 {
			t.Fatalf("res1 = %+v, want baseline=[] applied=[1 2 3 4 5] current=5", res1)
		}
		assertV5ColumnsPresent(t, ctx, db)

		res2, err := UpEmbedded(ctx, db)
		if err != nil {
			t.Fatalf("UpEmbedded(2): %v", err)
		}
		if len(res2.BaselineVersions) != 0 || len(res2.AppliedVersions) != 0 || res2.AlreadyAppliedCount != 5 || res2.CurrentVersion != 5 {
			t.Fatalf("res2 = %+v, want no-op already_applied=5 current=5", res2)
		}

		postStatus, err := InspectEmbedded(ctx, db)
		if err != nil {
			t.Fatalf("InspectEmbedded(post): %v", err)
		}
		if postStatus.CurrentVersion != 5 || len(postStatus.PendingVersions) != 0 || !slices.Equal(postStatus.AppliedVersions, []int64{1, 2, 3, 4, 5}) {
			t.Fatalf("postStatus = %+v, want current=5 applied=[1 2 3 4 5] pending=[]", postStatus)
		}
	})

	t.Run("pre-00005 database without goose ledger adopts 1..4 and applies 5", func(t *testing.T) {
		db := openIsolatedSchemaDB(t, ctx, admin, baseDSN, "mig_test_pre5")
		applyEmbeddedUpSQL(t, ctx, db, 1, 2, 3, 4)

		res1, err := UpEmbedded(ctx, db)
		if err != nil {
			t.Fatalf("UpEmbedded(1): %v", err)
		}
		if !slices.Equal(res1.BaselineVersions, []int64{1, 2, 3, 4}) || !slices.Equal(res1.AppliedVersions, []int64{5}) || res1.CurrentVersion != 5 {
			t.Fatalf("res1 = %+v, want baseline=[1 2 3 4] applied=[5] current=5", res1)
		}
		assertV5ColumnsPresent(t, ctx, db)

		res2, err := UpEmbedded(ctx, db)
		if err != nil {
			t.Fatalf("UpEmbedded(2): %v", err)
		}
		if len(res2.BaselineVersions) != 0 || len(res2.AppliedVersions) != 0 || res2.AlreadyAppliedCount != 5 || res2.CurrentVersion != 5 {
			t.Fatalf("res2 = %+v, want no-op already_applied=5 current=5", res2)
		}
	})

	t.Run("fully migrated schema.sql without goose ledger adopts 1..5 cleanly", func(t *testing.T) {
		db := openIsolatedSchemaDB(t, ctx, admin, baseDSN, "mig_test_full_schema")
		schemaSQL, err := os.ReadFile(filepath.Join("..", "..", "db", "sleeper_schema", "schema.sql"))
		if err != nil {
			t.Fatalf("read schema.sql: %v", err)
		}
		if _, err := db.ExecContext(ctx, string(schemaSQL)); err != nil {
			t.Fatalf("apply schema.sql: %v", err)
		}

		res, err := UpEmbedded(ctx, db)
		if err != nil {
			t.Fatalf("UpEmbedded: %v", err)
		}
		if !slices.Equal(res.BaselineVersions, []int64{1, 2, 3, 4, 5}) || len(res.AppliedVersions) != 0 || res.CurrentVersion != 5 {
			t.Fatalf("res = %+v, want baseline=[1 2 3 4 5] applied=[] current=5", res)
		}
	})

	t.Run("goose-managed database at v4 applies only v5 without baseline adoption", func(t *testing.T) {
		db := openIsolatedSchemaDB(t, ctx, admin, baseDSN, "mig_test_goose_v4")
		applyEmbeddedUpSQL(t, ctx, db, 1, 2, 3, 4)

		conn, err := db.Conn(ctx)
		if err != nil {
			t.Fatalf("db.Conn: %v", err)
		}
		defer conn.Close()
		if err := ensureVersionTable(ctx, conn); err != nil {
			t.Fatalf("ensureVersionTable: %v", err)
		}
		for _, v := range []int64{1, 2, 3, 4} {
			if _, err := conn.ExecContext(ctx, `INSERT INTO goose_db_version (version_id, is_applied) VALUES ($1, true)`, v); err != nil {
				t.Fatalf("seed version %d: %v", v, err)
			}
		}

		res, err := UpEmbedded(ctx, db)
		if err != nil {
			t.Fatalf("UpEmbedded: %v", err)
		}
		if len(res.BaselineVersions) != 0 || !slices.Equal(res.AppliedVersions, []int64{5}) || res.AlreadyAppliedCount != 4 || res.CurrentVersion != 5 {
			t.Fatalf("res = %+v, want baseline=[] applied=[5] already_applied=4 current=5", res)
		}
		assertV5ColumnsPresent(t, ctx, db)
	})
}
