package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSleeperLiveMatchupsCacheExpiryAndCloneIsolation(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/league/L123/matchups/15" {
			http.Error(w, "unexpected path "+r.URL.Path, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"roster_id":1,"matchup_id":1,"points":102.5,"starters":["p1"],"starters_points":[24.5],"players":["p1"],"players_points":{"p1":24.5}}]`))
	}))
	defer srv.Close()

	now := time.Date(2027, 1, 2, 18, 0, 0, 0, time.UTC)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	lookup := NewSleeperLiveMatchupsLookup(srv.URL, 60*time.Second, logger).(*sleeperLiveMatchupsFetcher)
	lookup.now = func() time.Time { return now }

	snap1, err := lookup.GetWeekMatchups(context.Background(), "L123", 15)
	if err != nil {
		t.Fatalf("first call err: %v", err)
	}
	if len(snap1.Matchups) != 1 || snap1.Matchups[0].Points != 102.5 || calls.Load() != 1 {
		t.Fatalf("unexpected first snapshot: %+v calls=%d", snap1, calls.Load())
	}

	// Mutating returned slice/map/pointer must not corrupt cached snapshot.
	snap1.Matchups[0].Points = 999
	*snap1.Matchups[0].StartersPoints[0] = 999
	*snap1.Matchups[0].PlayersPoints["p1"] = 999

	now = now.Add(30 * time.Second)
	snap2, err := lookup.GetWeekMatchups(context.Background(), "L123", 15)
	if err != nil {
		t.Fatalf("cached call err: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected cache hit, got calls=%d", calls.Load())
	}
	if snap2.Matchups[0].Points != 102.5 || *snap2.Matchups[0].StartersPoints[0] != 24.5 || *snap2.Matchups[0].PlayersPoints["p1"] != 24.5 {
		t.Fatalf("cache was mutated by caller: %+v", snap2.Matchups[0])
	}

	// After TTL expiry, reloads from upstream.
	now = now.Add(31 * time.Second)
	if _, err := lookup.GetWeekMatchups(context.Background(), "L123", 15); err != nil {
		t.Fatalf("post-expiry call err: %v", err)
	}
	if calls.Load() != 2 {
		t.Fatalf("expected reload after TTL expiry, got calls=%d", calls.Load())
	}
}

func TestSleeperLiveMatchupsSingleFlightAndCancelIsolation(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			close(started)
		}
		<-release
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"roster_id":1,"matchup_id":1,"points":55.0}]`))
	}))
	defer srv.Close()

	lookup := NewSleeperLiveMatchupsLookup(srv.URL, 60*time.Second, nil)
	ctxCancel, cancel := context.WithCancel(context.Background())
	cancelErr := make(chan error, 1)
	go func() {
		_, err := lookup.GetWeekMatchups(ctxCancel, "L1", 10)
		cancelErr <- err
	}()
	<-started

	var wg sync.WaitGroup
	peerErrs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			snap, err := lookup.GetWeekMatchups(context.Background(), "L1", 10)
			if err != nil {
				peerErrs <- err
				return
			}
			if len(snap.Matchups) != 1 || snap.Matchups[0].Points != 55.0 {
				peerErrs <- errors.New("unexpected peer snapshot")
			}
		}()
	}

	cancel()
	if err := <-cancelErr; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled caller err = %v; want context.Canceled", err)
	}
	close(release)
	wg.Wait()
	close(peerErrs)
	for err := range peerErrs {
		t.Fatalf("peer error: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected 1 coalesced upstream request, got %d", calls.Load())
	}
}

func TestSleeperLiveMatchupsCooldownAndErrors(t *testing.T) {
	var calls atomic.Int32
	mode := atomic.Value{}
	mode.Store("503")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch mode.Load().(string) {
		case "503":
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
		case "badjson":
			_, _ = w.Write([]byte(`{not-json`))
		case "oversized":
			_, _ = w.Write([]byte(strings.Repeat("x", int(sleeperLiveMatchupsResponseLimit)+16)))
		case "ok":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"roster_id":1,"matchup_id":1,"points":88.0}]`))
		}
	}))
	defer srv.Close()

	now := time.Date(2027, 1, 2, 18, 0, 0, 0, time.UTC)
	lookup := NewSleeperLiveMatchupsLookup(srv.URL, 60*time.Second, nil).(*sleeperLiveMatchupsFetcher)
	lookup.now = func() time.Time { return now }

	if _, err := lookup.GetWeekMatchups(context.Background(), "", 1); err == nil {
		t.Fatal("expected error for empty league ID")
	}
	if _, err := lookup.GetWeekMatchups(context.Background(), "L1", 0); err == nil {
		t.Fatal("expected error for week 0")
	}

	if _, err := lookup.GetWeekMatchups(context.Background(), "L1", 1); err == nil {
		t.Fatal("expected 503 error")
	}
	if calls.Load() != 1 {
		t.Fatalf("calls=%d, want 1", calls.Load())
	}

	// Second call inside 15s cooldown skips upstream.
	now = now.Add(5 * time.Second)
	if _, err := lookup.GetWeekMatchups(context.Background(), "L1", 1); err == nil {
		t.Fatal("expected cooldown error")
	}
	if calls.Load() != 1 {
		t.Fatalf("expected cooldown to prevent upstream call, got calls=%d", calls.Load())
	}

	// After cooldown expires, bad JSON fails cleanly.
	now = now.Add(11 * time.Second)
	mode.Store("badjson")
	if _, err := lookup.GetWeekMatchups(context.Background(), "L1", 1); err == nil {
		t.Fatal("expected bad JSON error")
	}

	// Oversized response fails cleanly.
	now = now.Add(16 * time.Second)
	mode.Store("oversized")
	if _, err := lookup.GetWeekMatchups(context.Background(), "L1", 1); err == nil {
		t.Fatal("expected oversized error")
	}

	// Recovers cleanly once upstream returns valid JSON.
	now = now.Add(16 * time.Second)
	mode.Store("ok")
	snap, err := lookup.GetWeekMatchups(context.Background(), "L1", 1)
	if err != nil || len(snap.Matchups) != 1 || snap.Matchups[0].Points != 88.0 {
		t.Fatalf("recovery = (%+v, %v), want 88.0", snap, err)
	}
}
