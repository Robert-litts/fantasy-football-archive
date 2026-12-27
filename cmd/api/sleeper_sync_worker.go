package main

import (
	"context"
	"errors"
	"time"

	"github.com/Robert-litts/fantasy-football-archive/internal/sleepersync"
)

var sleeperSyncRunTimeout = 10 * time.Minute

type sleeperSyncRunner interface {
	RunTracked(ctx context.Context, mode string) (sleepersync.Summary, error)
}

func (app *application) invalidateArchiveCaches() {
	if app.archive != nil {
		app.archive.InvalidateCache()
	}
	if app.statsCache != nil {
		app.statsCache.Invalidate()
	}
	if app.playersCache != nil {
		app.playersCache.Invalidate()
	}
}

func (app *application) startSleeperSyncWorker(ctx context.Context, runner sleeperSyncRunner) {
	if runner == nil || app.config.sleeperSync.interval <= 0 {
		return
	}

	app.wg.Add(1)
	go func() {
		defer app.wg.Done()

		app.logger.Info(
			"starting sleeper background sync worker",
			"interval", app.config.sleeperSync.interval.String(),
			"run_on_startup", app.config.sleeperSync.runOnStartup,
			"start_season", app.config.sleeperSync.startSeason,
			"end_season", app.config.sleeperSync.endSeason,
		)

		if app.config.sleeperSync.runOnStartup {
			app.runSleeperSyncOnce(ctx, runner)
		}

		ticker := time.NewTicker(app.config.sleeperSync.interval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				app.logger.Info("stopped sleeper background sync worker")
				return
			case <-ticker.C:
				app.runSleeperSyncOnce(ctx, runner)
			}
		}
	}()
}

func (app *application) runSleeperSyncOnce(ctx context.Context, runner sleeperSyncRunner) {
	if ctx.Err() != nil {
		return
	}

	runCtx, cancel := context.WithTimeout(ctx, sleeperSyncRunTimeout)
	defer cancel()

	summary, err := runner.RunTracked(runCtx, "incremental")
	if errors.Is(err, sleepersync.ErrSyncLocked) {
		app.logger.Info("sleeper background sync skipped; lock held")
		return
	}
	if errors.Is(err, context.Canceled) && ctx.Err() != nil {
		app.logger.Info("sleeper background sync cancelled during shutdown")
		return
	}
	if err != nil {
		app.logger.Error("sleeper background sync failed", "error", err)
		return
	}

	app.logger.Info(
		"sleeper background sync succeeded",
		"players", summary.Players,
		"players_refreshed", summary.PlayersRefreshed,
		"leagues", summary.Leagues,
		"skipped_complete_leagues", summary.SkippedCompleteLeagues,
		"teams", summary.Teams,
		"current_roster_entries", summary.CurrentRosterEntries,
		"draft_picks", summary.DraftPicks,
		"matchup_entries", summary.MatchupEntries,
		"weekly_roster_entries", summary.WeeklyRosterEntries,
		"playoff_bracket_matchups", summary.PlayoffBracketMatchups,
	)
	app.invalidateArchiveCaches()
}
