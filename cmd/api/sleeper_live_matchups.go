package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Robert-litts/fantasy-football-archive/internal/sleeper"
)

const (
	defaultSleeperLiveMatchupsTTL          = 60 * time.Second
	sleeperLiveMatchupsTimeout             = 4 * time.Second
	sleeperLiveMatchupsErrorCooldown       = 15 * time.Second
	sleeperLiveMatchupsResponseLimit int64 = 256 * 1024
	sleeperLiveMatchupsMaxEntries          = 64
)

// LiveMatchupsSnapshot holds a cached snapshot of Sleeper matchups for a
// single in-progress week.
type LiveMatchupsSnapshot struct {
	Matchups  []sleeper.Matchup
	FetchedAt time.Time
}

// SleeperLiveMatchupsLookup fetches current-week matchup scores and lineups
// from Sleeper's public read-only API. Callers should always fall back to
// PostgreSQL when this returns an error.
type SleeperLiveMatchupsLookup interface {
	GetWeekMatchups(ctx context.Context, sleeperLeagueID string, week int32) (LiveMatchupsSnapshot, error)
}

type liveMatchupsCacheEntry struct {
	snap          LiveMatchupsSnapshot
	expiresAt     time.Time
	cooldownUntil time.Time
	hasSnap       bool
}

type liveMatchupsFlight struct {
	done chan struct{}
	snap LiveMatchupsSnapshot
	err  error
}

type sleeperLiveMatchupsFetcher struct {
	client          *http.Client
	logger          *slog.Logger
	now             func() time.Time
	baseURL         string
	ttl             time.Duration
	timeout         time.Duration
	errorCooldown   time.Duration
	maxCacheEntries int

	mu       sync.Mutex
	entries  map[string]liveMatchupsCacheEntry
	inflight map[string]*liveMatchupsFlight
}

// NewSleeperLiveMatchupsLookup returns a bounded, TTL-cached, single-flight
// SleeperLiveMatchupsLookup backed by the Sleeper public read-only HTTP API.
func NewSleeperLiveMatchupsLookup(baseURL string, ttl time.Duration, logger *slog.Logger) SleeperLiveMatchupsLookup {
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if trimmed == "" {
		trimmed = sleeper.DefaultBaseURL
	}
	if ttl <= 0 {
		ttl = defaultSleeperLiveMatchupsTTL
	}
	return &sleeperLiveMatchupsFetcher{
		client:          &http.Client{Timeout: sleeperLiveMatchupsTimeout},
		logger:          logger,
		now:             time.Now,
		baseURL:         trimmed,
		ttl:             ttl,
		timeout:         sleeperLiveMatchupsTimeout,
		errorCooldown:   sleeperLiveMatchupsErrorCooldown,
		maxCacheEntries: sleeperLiveMatchupsMaxEntries,
		entries:         make(map[string]liveMatchupsCacheEntry),
		inflight:        make(map[string]*liveMatchupsFlight),
	}
}

func cloneLiveMatchupsSnapshot(in LiveMatchupsSnapshot) LiveMatchupsSnapshot {
	out := LiveMatchupsSnapshot{FetchedAt: in.FetchedAt}
	if in.Matchups == nil {
		return out
	}
	out.Matchups = make([]sleeper.Matchup, len(in.Matchups))
	for i, m := range in.Matchups {
		copied := m
		if m.Starters != nil {
			copied.Starters = append([]string(nil), m.Starters...)
		}
		if m.Players != nil {
			copied.Players = append([]string(nil), m.Players...)
		}
		if m.StartersPoints != nil {
			copied.StartersPoints = make([]*float64, len(m.StartersPoints))
			for j, ptr := range m.StartersPoints {
				if ptr != nil {
					v := *ptr
					copied.StartersPoints[j] = &v
				}
			}
		}
		if m.PlayersPoints != nil {
			copied.PlayersPoints = make(map[string]*float64, len(m.PlayersPoints))
			for k, ptr := range m.PlayersPoints {
				if ptr != nil {
					v := *ptr
					copied.PlayersPoints[k] = &v
				} else {
					copied.PlayersPoints[k] = nil
				}
			}
		}
		if m.CustomPoints != nil {
			v := *m.CustomPoints
			copied.CustomPoints = &v
		}
		out.Matchups[i] = copied
	}
	return out
}

func (f *sleeperLiveMatchupsFetcher) GetWeekMatchups(ctx context.Context, sleeperLeagueID string, week int32) (LiveMatchupsSnapshot, error) {
	if f == nil {
		return LiveMatchupsSnapshot{}, errors.New("live matchups lookup is not configured")
	}
	leagueID := strings.TrimSpace(sleeperLeagueID)
	if leagueID == "" {
		return LiveMatchupsSnapshot{}, errors.New("sleeper league id is required")
	}
	if week < 1 {
		return LiveMatchupsSnapshot{}, errors.New("week must be >= 1")
	}

	key := leagueID + ":" + strconv.Itoa(int(week))

	f.mu.Lock()
	nowFn := f.now
	if nowFn == nil {
		nowFn = time.Now
		f.now = nowFn
	}
	if f.entries == nil {
		f.entries = make(map[string]liveMatchupsCacheEntry)
	}
	if f.inflight == nil {
		f.inflight = make(map[string]*liveMatchupsFlight)
	}
	now := nowFn()

	if entry, ok := f.entries[key]; ok {
		if entry.hasSnap && now.Before(entry.expiresAt) {
			snap := cloneLiveMatchupsSnapshot(entry.snap)
			f.mu.Unlock()
			return snap, nil
		}
		if !entry.cooldownUntil.IsZero() && now.Before(entry.cooldownUntil) {
			f.mu.Unlock()
			return LiveMatchupsSnapshot{}, errors.New("sleeper live matchups lookup is in error cooldown")
		}
	}

	if flight, ok := f.inflight[key]; ok {
		f.mu.Unlock()
		select {
		case <-ctx.Done():
			return LiveMatchupsSnapshot{}, ctx.Err()
		case <-flight.done:
			if flight.err != nil {
				return LiveMatchupsSnapshot{}, flight.err
			}
			return cloneLiveMatchupsSnapshot(flight.snap), nil
		}
	}

	flight := &liveMatchupsFlight{done: make(chan struct{})}
	f.inflight[key] = flight
	f.mu.Unlock()

	go func() {
		timeout := f.timeout
		if timeout <= 0 {
			timeout = sleeperLiveMatchupsTimeout
		}
		reqCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
		defer cancel()

		matchups, err := f.fetchWeek(reqCtx, leagueID, week)
		fetchedAt := nowFn()
		snap := LiveMatchupsSnapshot{
			Matchups:  matchups,
			FetchedAt: fetchedAt,
		}
		flight.snap = snap
		flight.err = err

		f.mu.Lock()
		ttl := f.ttl
		if ttl <= 0 {
			ttl = defaultSleeperLiveMatchupsTTL
		}
		cooldown := f.errorCooldown
		if cooldown <= 0 {
			cooldown = sleeperLiveMatchupsErrorCooldown
		}
		maxEntries := f.maxCacheEntries
		if maxEntries <= 0 {
			maxEntries = sleeperLiveMatchupsMaxEntries
		}

		if err == nil {
			if _, exists := f.entries[key]; !exists && len(f.entries) >= maxEntries {
				f.evictOneLocked(fetchedAt)
			}
			f.entries[key] = liveMatchupsCacheEntry{
				snap:      cloneLiveMatchupsSnapshot(snap),
				expiresAt: fetchedAt.Add(ttl),
				hasSnap:   true,
			}
		} else {
			prev := f.entries[key]
			if _, exists := f.entries[key]; !exists && len(f.entries) >= maxEntries {
				f.evictOneLocked(fetchedAt)
			}
			prev.cooldownUntil = fetchedAt.Add(cooldown)
			f.entries[key] = prev
		}
		if f.inflight[key] == flight {
			delete(f.inflight, key)
		}
		f.mu.Unlock()
		close(flight.done)
	}()

	select {
	case <-ctx.Done():
		return LiveMatchupsSnapshot{}, ctx.Err()
	case <-flight.done:
		if flight.err != nil {
			return LiveMatchupsSnapshot{}, flight.err
		}
		return cloneLiveMatchupsSnapshot(flight.snap), nil
	}
}

func (f *sleeperLiveMatchupsFetcher) evictOneLocked(now time.Time) {
	for k, e := range f.entries {
		if (!e.hasSnap || !now.Before(e.expiresAt)) && (e.cooldownUntil.IsZero() || !now.Before(e.cooldownUntil)) {
			delete(f.entries, k)
			return
		}
	}
	for k := range f.entries {
		delete(f.entries, k)
		return
	}
}

func (f *sleeperLiveMatchupsFetcher) fetchWeek(ctx context.Context, leagueID string, week int32) ([]sleeper.Matchup, error) {
	base := strings.TrimRight(strings.TrimSpace(f.baseURL), "/")
	if base == "" {
		base = sleeper.DefaultBaseURL
	}
	client := f.client
	if client == nil {
		client = &http.Client{Timeout: sleeperLiveMatchupsTimeout}
	}

	endpoint := fmt.Sprintf("%s/league/%s/matchups/%d", base, url.PathEscape(leagueID), week)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		f.logWarn(ctx, "failed to build sleeper live matchups request", "error", err, "league_id", leagueID, "week", week)
		return nil, fmt.Errorf("build request: %w", err)
	}

	resp, err := client.Do(req)
	if err != nil {
		f.logWarn(ctx, "sleeper live matchups request failed", "error", err, "league_id", leagueID, "week", week)
		return nil, fmt.Errorf("http request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		f.logWarn(ctx, "sleeper live matchups request returned non-2xx", "status", resp.StatusCode, "league_id", leagueID, "week", week)
		return nil, fmt.Errorf("unexpected status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, sleeperLiveMatchupsResponseLimit+1))
	if err != nil {
		f.logWarn(ctx, "failed to read sleeper live matchups response", "error", err, "league_id", leagueID, "week", week)
		return nil, fmt.Errorf("read body: %w", err)
	}
	if int64(len(body)) > sleeperLiveMatchupsResponseLimit {
		f.logWarn(ctx, "sleeper live matchups response exceeded size limit", "limit_bytes", sleeperLiveMatchupsResponseLimit, "league_id", leagueID, "week", week)
		return nil, fmt.Errorf("response exceeded %d bytes", sleeperLiveMatchupsResponseLimit)
	}

	var matchups []sleeper.Matchup
	if err := json.Unmarshal(body, &matchups); err != nil {
		f.logWarn(ctx, "failed to decode sleeper live matchups response", "error", err, "league_id", leagueID, "week", week)
		return nil, fmt.Errorf("decode matchups: %w", err)
	}
	return matchups, nil
}

func (f *sleeperLiveMatchupsFetcher) logWarn(ctx context.Context, msg string, args ...any) {
	if f.logger == nil {
		return
	}
	allArgs := append([]any{"ctx_err", ctx.Err()}, args...)
	f.logger.Warn(msg, allArgs...)
}
