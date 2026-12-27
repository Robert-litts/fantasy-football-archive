package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/Robert-litts/fantasy-football-archive/internal/archive"
	"github.com/Robert-litts/fantasy-football-archive/internal/db"
	"github.com/Robert-litts/fantasy-football-archive/internal/playersview"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeperdb"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleepersync"
	appstats "github.com/Robert-litts/fantasy-football-archive/internal/stats"
)

type stubSyncRunner struct {
	calls atomic.Int32
	fn    func(ctx context.Context, mode string) (sleepersync.Summary, error)
}

func (s *stubSyncRunner) RunTracked(ctx context.Context, mode string) (sleepersync.Summary, error) {
	s.calls.Add(1)
	if s.fn != nil {
		return s.fn(ctx, mode)
	}
	return sleepersync.Summary{Leagues: 1}, nil
}

type countingArchiveESPNStub struct {
	calls atomic.Int32
}

func (s *countingArchiveESPNStub) GetLeaguesAsc(context.Context, db.GetLeaguesAscParams) ([]db.League, error) {
	s.calls.Add(1)
	return []db.League{{ID: 1, LeagueId: 1, Year: 2020, TeamCount: 12}}, nil
}

func (s *countingArchiveESPNStub) GetMatchupsByLeagueId(context.Context, int32) ([]db.GetMatchupsByLeagueIdRow, error) {
	return nil, nil
}

func newWorkerTestApp() (*application, *countingArchiveESPNStub) {
	espn := &countingArchiveESPNStub{}
	archiveSvc := archive.New(espn, espn, nil, nil, nil, "")
	archiveSvc.SetCacheTTL(5 * time.Minute)
	app := &application{
		logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		archive:      archiveSvc,
		statsCache:   newStatsPageCache(5 * time.Minute),
		playersCache: newPlayersIndexCache(5 * time.Minute),
	}
	return app, espn
}

func TestRunSleeperSyncOnceInvalidatesCachesOnSuccessAndKeepsOnError(t *testing.T) {
	app, espn := newWorkerTestApp()
	ctx := context.Background()

	// Seed all three caches.
	if _, err := app.archive.ListCanonicalLeagueSummaries(ctx); err != nil {
		t.Fatalf("seed archive cache: %v", err)
	}
	var statsLoads, playersLoads atomic.Int32
	loadStats := func(context.Context) (appstats.PageData, error) {
		statsLoads.Add(1)
		return appstats.PageData{}, nil
	}
	loadPlayers := func(context.Context) (playersview.Index, error) {
		playersLoads.Add(1)
		return playersview.Index{}, nil
	}
	if _, err := app.statsCache.GetOrLoad(ctx, loadStats); err != nil {
		t.Fatalf("seed stats cache: %v", err)
	}
	if _, err := app.playersCache.GetOrLoad(ctx, loadPlayers); err != nil {
		t.Fatalf("seed players cache: %v", err)
	}

	// Error and ErrSyncLocked must NOT invalidate caches or panic.
	app.runSleeperSyncOnce(ctx, &stubSyncRunner{
		fn: func(context.Context, string) (sleepersync.Summary, error) {
			return sleepersync.Summary{}, sleepersync.ErrSyncLocked
		},
	})
	app.runSleeperSyncOnce(ctx, &stubSyncRunner{
		fn: func(context.Context, string) (sleepersync.Summary, error) {
			return sleepersync.Summary{}, errors.New("sleeper 503")
		},
	})

	_, _ = app.archive.ListCanonicalLeagueSummaries(ctx)
	_, _ = app.statsCache.GetOrLoad(ctx, loadStats)
	_, _ = app.playersCache.GetOrLoad(ctx, loadPlayers)
	if espn.calls.Load() != 1 || statsLoads.Load() != 1 || playersLoads.Load() != 1 {
		t.Fatalf("expected cache hits after failed/locked syncs; archive=%d stats=%d players=%d",
			espn.calls.Load(), statsLoads.Load(), playersLoads.Load())
	}

	// Successful sync MUST invalidate all three caches.
	app.runSleeperSyncOnce(ctx, &stubSyncRunner{
		fn: func(context.Context, string) (sleepersync.Summary, error) {
			return sleepersync.Summary{Leagues: 1, MatchupEntries: 8}, nil
		},
	})

	_, _ = app.archive.ListCanonicalLeagueSummaries(ctx)
	_, _ = app.statsCache.GetOrLoad(ctx, loadStats)
	_, _ = app.playersCache.GetOrLoad(ctx, loadPlayers)
	if espn.calls.Load() != 2 || statsLoads.Load() != 2 || playersLoads.Load() != 2 {
		t.Fatalf("expected cache reloads after successful sync; archive=%d stats=%d players=%d",
			espn.calls.Load(), statsLoads.Load(), playersLoads.Load())
	}
}

func TestStartSleeperSyncWorkerRunsOnStartupTicksAndCancels(t *testing.T) {
	app, _ := newWorkerTestApp()
	app.config.sleeperSync.interval = 20 * time.Millisecond
	app.config.sleeperSync.runOnStartup = true

	runner := &stubSyncRunner{}
	ctx, cancel := context.WithCancel(context.Background())
	app.startSleeperSyncWorker(ctx, runner)

	deadline := time.Now().Add(2 * time.Second)
	for runner.calls.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if runner.calls.Load() < 2 {
		cancel()
		app.wg.Wait()
		t.Fatalf("expected startup + tick runs (>=2), got %d", runner.calls.Load())
	}

	cancel()
	done := make(chan struct{})
	go func() {
		app.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not stop after context cancellation")
	}
}

func TestServeServerCancelsBackgroundWorkerOnSIGTERM(t *testing.T) {
	app, _ := newWorkerTestApp()
	app.config.env = "test"
	app.config.sleeperSync.interval = time.Hour
	app.config.sleeperSync.runOnStartup = true

	started := make(chan struct{}, 1)
	runner := &stubSyncRunner{
		fn: func(ctx context.Context, _ string) (sleepersync.Summary, error) {
			started <- struct{}{}
			<-ctx.Done()
			return sleepersync.Summary{}, ctx.Err()
		},
	}

	bgCtx, bgCancel := context.WithCancel(context.Background())
	app.bgCancel = bgCancel
	defer bgCancel()
	app.startSleeperSyncWorker(bgCtx, runner)

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("background sync did not start")
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	srv := &http.Server{Handler: http.NewServeMux()}
	quit := make(chan os.Signal, 1)

	errCh := make(chan error, 1)
	go func() {
		errCh <- app.serveServer(srv, ln, quit)
	}()

	time.Sleep(25 * time.Millisecond)
	quit <- syscall.SIGTERM

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("serveServer returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("serveServer hung waiting for background sync worker")
	}
}

var _ sleeperSyncRunLister = (*sleeperdb.Queries)(nil)
