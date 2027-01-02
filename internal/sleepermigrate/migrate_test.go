package sleepermigrate

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	dbassets "github.com/Robert-litts/fantasy-football-archive/db"
)

func TestLoadMigrationsFromEmbeddedFS(t *testing.T) {
	migrations, err := LoadMigrations(dbassets.SleeperMigrationsFS, "sleeper_migrations")
	if err != nil {
		t.Fatalf("LoadMigrations(embedded): %v", err)
	}
	wantVersions := []int64{1, 2, 3, 4, 5}
	gotVersions := make([]int64, 0, len(migrations))
	for _, m := range migrations {
		gotVersions = append(gotVersions, m.Version)
		if strings.TrimSpace(m.UpSQL) == "" {
			t.Fatalf("migration %d has empty UpSQL", m.Version)
		}
		if strings.Contains(strings.ToUpper(m.UpSQL), "DROP TABLE IF EXISTS ROSTERS") {
			t.Fatalf("migration %d leaked Down SQL into UpSQL", m.Version)
		}
		if strings.Contains(m.UpSQL, "+goose") {
			t.Fatalf("migration %d kept goose directive in UpSQL: %s", m.Version, m.UpSQL)
		}
	}
	if !slices.Equal(gotVersions, wantVersions) {
		t.Fatalf("versions = %v, want %v", gotVersions, wantVersions)
	}
}

func TestLoadMigrationsValidationAndNoTransaction(t *testing.T) {
	t.Run("parses no-transaction and strips down", func(t *testing.T) {
		fsys := fstest.MapFS{
			"m/00002_idx.sql": {Data: []byte("-- +goose NO TRANSACTION\n-- +goose Up\nCREATE INDEX CONCURRENTLY idx_a ON t(a);\n-- +goose Down\nDROP INDEX idx_a;\n")},
			"m/00001_tbl.sql": {Data: []byte("-- +goose Up\n-- +goose StatementBegin\nCREATE TABLE t (a int);\n-- +goose StatementEnd\n-- +goose Down\nDROP TABLE t;\n")},
		}
		got, err := LoadMigrations(fsys, "m")
		if err != nil {
			t.Fatalf("LoadMigrations: %v", err)
		}
		if len(got) != 2 || got[0].Version != 1 || got[0].NoTransaction || got[1].Version != 2 || !got[1].NoTransaction {
			t.Fatalf("got = %+v", got)
		}
		if strings.Contains(got[1].UpSQL, "DROP INDEX") || strings.Contains(got[0].UpSQL, "DROP TABLE") {
			t.Fatalf("down SQL leaked: %+v", got)
		}
	})

	cases := []struct {
		name string
		fsys fstest.MapFS
	}{
		{
			name: "duplicate version",
			fsys: fstest.MapFS{
				"m/00001_a.sql": {Data: []byte("-- +goose Up\nSELECT 1;")},
				"m/1_b.sql":     {Data: []byte("-- +goose Up\nSELECT 2;")},
			},
		},
		{
			name: "non-positive version",
			fsys: fstest.MapFS{
				"m/00000_zero.sql": {Data: []byte("-- +goose Up\nSELECT 1;")},
			},
		},
		{
			name: "empty up section",
			fsys: fstest.MapFS{
				"m/00001_empty.sql": {Data: []byte("-- +goose Up\n-- +goose StatementBegin\n-- +goose StatementEnd\n-- +goose Down\nSELECT 1;")},
			},
		},
		{
			name: "malformed filename",
			fsys: fstest.MapFS{
				"m/init.sql": {Data: []byte("-- +goose Up\nSELECT 1;")},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := LoadMigrations(tc.fsys, "m"); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestReconstructAppliedVersions(t *testing.T) {
	applied, hasHistory := reconstructAppliedVersions([]ledgerEvent{{version: 0, isApplied: true}})
	if hasHistory || len(applied) != 0 {
		t.Fatalf("seed-only ledger got (%v, hasHistory=%t), want empty/false", applied, hasHistory)
	}

	applied, hasHistory = reconstructAppliedVersions([]ledgerEvent{
		{version: 0, isApplied: true},
		{version: 1, isApplied: true},
		{version: 2, isApplied: true},
		{version: 2, isApplied: false},
		{version: 3, isApplied: true},
		{version: 2, isApplied: true},
	})
	if !hasHistory || !applied[1] || !applied[2] || !applied[3] {
		t.Fatalf("up/down replay got (%v, hasHistory=%t), want 1,2,3 true", applied, hasHistory)
	}

	applied, hasHistory = reconstructAppliedVersions([]ledgerEvent{
		{version: 0, isApplied: true},
		{version: 1, isApplied: true},
		{version: 1, isApplied: false},
	})
	if !hasHistory || len(applied) != 0 {
		t.Fatalf("rolled-back-to-zero got (%v, hasHistory=%t), want empty map with hasHistory=true", applied, hasHistory)
	}
}
