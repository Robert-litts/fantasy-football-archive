package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/Robert-litts/fantasy-football-archive/internal/sleepermigrate"
	"github.com/joho/godotenv"
	_ "github.com/lib/pq"
)

type migrateConfig struct {
	dsn     string
	timeout time.Duration
}

func loadMigrateConfig(flagDSN string, timeout time.Duration, getenv func(string) string) (migrateConfig, error) {
	if timeout <= 0 {
		return migrateConfig{}, errors.New("timeout must be positive")
	}
	dsn := strings.TrimSpace(flagDSN)
	if dsn == "" {
		dsn = strings.TrimSpace(getenv("SLEEPER_MIGRATE_DATABASE_URL"))
	}
	if dsn == "" {
		return migrateConfig{}, errors.New("SLEEPER_MIGRATE_DATABASE_URL must be set (or pass -dsn)")
	}
	return migrateConfig{
		dsn:     dsn,
		timeout: timeout,
	}, nil
}

func main() {
	dsnFlag := flag.String("dsn", "", "PostgreSQL migration DSN override (defaults to SLEEPER_MIGRATE_DATABASE_URL)")
	timeoutFlag := flag.Duration("timeout", 60*time.Second, "Timeout for connecting and running migrations")
	statusFlag := flag.Bool("status", false, "Inspect migration status without applying changes")
	flag.Parse()

	if err := godotenv.Load(); err != nil && !os.IsNotExist(err) {
		log.Printf("warning: could not load .env: %v", err)
	}

	cfg, err := loadMigrateConfig(*dsnFlag, *timeoutFlag, os.Getenv)
	if err != nil {
		log.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), cfg.timeout)
	defer cancel()

	db, err := sql.Open("postgres", cfg.dsn)
	if err != nil {
		log.Fatalf("open postgres connection: %v", err)
	}
	defer db.Close()

	if err := db.PingContext(ctx); err != nil {
		log.Fatalf("ping postgres: %v", err)
	}

	if *statusFlag {
		status, err := sleepermigrate.InspectEmbedded(ctx, db)
		if err != nil {
			log.Fatalf("inspect sleeper migrations: %v", err)
		}
		fmt.Printf("sleeper migrations status: current=%d applied=%v pending=%v\n",
			status.CurrentVersion, status.AppliedVersions, status.PendingVersions)
		return
	}

	res, err := sleepermigrate.UpEmbedded(ctx, db)
	if err != nil {
		log.Fatalf("apply sleeper migrations: %v", err)
	}
	fmt.Printf("sleeper migrations up: current=%d baseline=%v applied=%v already_applied=%d\n",
		res.CurrentVersion, res.BaselineVersions, res.AppliedVersions, res.AlreadyAppliedCount)
}
