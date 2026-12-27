package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	defaultESPNPositionBaseURL       = "https://sports.core.api.espn.com/v2/sports/football/leagues/nfl/athletes/%s?lang=en&region=us"
	espnPositionResponseLimit  int64 = 64 * 1024
	espnPositionRequestTimeout       = 5 * time.Second
	espnPositionMaxConcurrency       = 8
	espnPositionMaxCacheEntries      = 2048
	espnPositionMissTTL              = 10 * time.Minute
)

// ESPNAthletePositionLookup resolves NFL player positions by ESPN athlete ID
// as a fallback for legacy draft picks missing a position in both databases.
// It is injectable so tests can avoid live HTTP calls and failures never block
// page rendering.
type ESPNAthletePositionLookup interface {
	LookupPositions(ctx context.Context, espnIDs []string) (map[string]string, error)
}

type espnPositionFetcher struct {
	client          *http.Client
	logger          *slog.Logger
	now             func() time.Time
	baseURL         string
	timeout         time.Duration
	missTTL         time.Duration
	maxCacheEntries int

	mu        sync.Mutex
	positions map[string]string
	misses    map[string]time.Time
}

// NewESPNAthletePositionLookup returns a bounded, cached
// ESPNAthletePositionLookup backed by the ESPN public athlete API.
func NewESPNAthletePositionLookup(logger *slog.Logger) ESPNAthletePositionLookup {
	return &espnPositionFetcher{
		client:          &http.Client{Timeout: espnPositionRequestTimeout},
		logger:          logger,
		now:             time.Now,
		baseURL:         defaultESPNPositionBaseURL,
		timeout:         espnPositionRequestTimeout,
		missTTL:         espnPositionMissTTL,
		maxCacheEntries: espnPositionMaxCacheEntries,
		positions:       make(map[string]string),
		misses:          make(map[string]time.Time),
	}
}

type espnAthlete struct {
	ID       json.RawMessage `json:"id"`
	Position json.RawMessage `json:"position"`
}

func (f *espnPositionFetcher) LookupPositions(ctx context.Context, espnIDs []string) (map[string]string, error) {
	if f == nil {
		return map[string]string{}, nil
	}

	nowFn := f.now
	if nowFn == nil {
		nowFn = time.Now
	}
	now := nowFn()

	missTTL := f.missTTL
	if missTTL <= 0 {
		missTTL = espnPositionMissTTL
	}

	positions := make(map[string]string, len(espnIDs))
	missingIDs := make([]string, 0)
	seen := make(map[string]bool, len(espnIDs))

	f.mu.Lock()
	if f.positions == nil {
		f.positions = make(map[string]string)
	}
	if f.misses == nil {
		f.misses = make(map[string]time.Time)
	}
	f.pruneExpiredMissesLocked(now, missTTL)

	for _, rawID := range espnIDs {
		id := strings.TrimSpace(rawID)
		if id == "" || id == "0" || seen[id] {
			continue
		}
		seen[id] = true

		if position := f.positions[id]; position != "" {
			positions[id] = position
			continue
		}
		if recordedAt, missed := f.misses[id]; missed && now.Sub(recordedAt) < missTTL {
			continue
		}
		missingIDs = append(missingIDs, id)
	}
	f.mu.Unlock()

	if len(missingIDs) == 0 {
		return positions, nil
	}
	if err := ctx.Err(); err != nil {
		return positions, err
	}

	fetched, misses := f.fetchMany(ctx, missingIDs)

	f.mu.Lock()
	now = nowFn()
	f.pruneExpiredMissesLocked(now, missTTL)
	maxEntries := f.maxCacheEntries
	if maxEntries <= 0 {
		maxEntries = espnPositionMaxCacheEntries
	}
	for id, position := range fetched {
		positions[id] = position
		delete(f.misses, id)
		if _, exists := f.positions[id]; !exists && len(f.positions)+len(f.misses) >= maxEntries {
			f.evictOneLocked()
		}
		f.positions[id] = position
	}
	for _, id := range misses {
		if _, exists := f.positions[id]; exists {
			continue
		}
		if _, exists := f.misses[id]; !exists && len(f.positions)+len(f.misses) >= maxEntries {
			f.evictOneLocked()
		}
		f.misses[id] = now
	}
	f.mu.Unlock()

	return positions, ctx.Err()
}

func (f *espnPositionFetcher) pruneExpiredMissesLocked(now time.Time, missTTL time.Duration) {
	for id, recordedAt := range f.misses {
		if now.Sub(recordedAt) >= missTTL {
			delete(f.misses, id)
		}
	}
}

func (f *espnPositionFetcher) evictOneLocked() {
	for id := range f.misses {
		delete(f.misses, id)
		return
	}
	for id := range f.positions {
		delete(f.positions, id)
		return
	}
}

func (f *espnPositionFetcher) fetchMany(ctx context.Context, espnIDs []string) (map[string]string, []string) {
	timeout := f.timeout
	if timeout <= 0 {
		timeout = espnPositionRequestTimeout
	}
	requestCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	type athletePositionResult struct {
		id        string
		position  string
		cacheMiss bool
	}

	positions := make(map[string]string, len(espnIDs))
	misses := make([]string, 0)
	results := make(chan athletePositionResult, len(espnIDs))
	var wg sync.WaitGroup
	sem := make(chan struct{}, espnPositionMaxConcurrency)

	for _, espnID := range espnIDs {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-requestCtx.Done():
				results <- athletePositionResult{id: id}
				return
			}

			position, cacheMiss := f.fetchOne(requestCtx, id)
			results <- athletePositionResult{id: id, position: position, cacheMiss: cacheMiss}
		}(espnID)
	}

	wg.Wait()
	close(results)

	for result := range results {
		if result.position != "" {
			positions[result.id] = result.position
		} else if result.cacheMiss {
			misses = append(misses, result.id)
		}
	}
	return positions, misses
}

func (f *espnPositionFetcher) fetchOne(ctx context.Context, espnID string) (string, bool) {
	base := f.baseURL
	if base == "" {
		base = defaultESPNPositionBaseURL
	}
	client := f.client
	if client == nil {
		client = &http.Client{Timeout: espnPositionRequestTimeout}
	}

	endpoint := fmt.Sprintf(base, url.PathEscape(espnID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		f.logWarn(ctx, "failed to build ESPN athlete position request", "error", err, "espn_id", espnID)
		return "", false
	}

	resp, err := client.Do(req)
	if err != nil {
		f.logWarn(ctx, "ESPN athlete position request failed", "error", err, "espn_id", espnID)
		return "", false
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		f.logWarn(ctx, "ESPN athlete position not found", "status", resp.StatusCode, "espn_id", espnID)
		return "", true
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		f.logWarn(ctx, "ESPN athlete position request returned non-2xx", "status", resp.StatusCode, "espn_id", espnID)
		return "", false
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, espnPositionResponseLimit+1))
	if err != nil {
		f.logWarn(ctx, "failed to read ESPN athlete position response", "error", err, "espn_id", espnID)
		return "", false
	}
	if int64(len(body)) > espnPositionResponseLimit {
		f.logWarn(ctx, "ESPN athlete position response exceeded size limit", "limit_bytes", espnPositionResponseLimit, "espn_id", espnID)
		return "", false
	}

	var athlete espnAthlete
	if err := json.Unmarshal(body, &athlete); err != nil {
		f.logWarn(ctx, "failed to parse ESPN athlete position response", "error", err, "espn_id", espnID)
		return "", false
	}

	position := espnAthletePosition(athlete.Position)
	if position == "" {
		return "", true
	}
	return position, false
}

func (f *espnPositionFetcher) logWarn(ctx context.Context, msg string, args ...any) {
	if f.logger == nil {
		return
	}
	allArgs := append([]any{"ctx_err", ctx.Err()}, args...)
	f.logger.Warn(msg, allArgs...)
}

func espnAthletePosition(value json.RawMessage) string {
	var position string
	if err := json.Unmarshal(value, &position); err == nil {
		return normalizeDraftPosition(position)
	}

	var object struct {
		Abbreviation string `json:"abbreviation"`
		Name         string `json:"name"`
		DisplayName  string `json:"displayName"`
	}
	if err := json.Unmarshal(value, &object); err != nil {
		return ""
	}

	if position := normalizeDraftPosition(object.Abbreviation); position != "" {
		return position
	}
	if position := normalizeDraftPosition(object.Name); position != "" {
		return position
	}
	return normalizeDraftPosition(object.DisplayName)
}
