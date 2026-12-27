package main

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	appstats "github.com/Robert-litts/fantasy-football-archive/internal/stats"
)

func TestStatsPageCacheHitExpiryAndInvalidate(t *testing.T) {
	now := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	cache := newStatsPageCache(5 * time.Minute)
	cache.now = func() time.Time { return now }

	var calls int32
	load := func(context.Context) (appstats.PageData, error) {
		n := atomic.AddInt32(&calls, 1)
		return appstats.PageData{SeasonCount: int(n)}, nil
	}

	got1, err := cache.GetOrLoad(context.Background(), load)
	if err != nil || got1.SeasonCount != 1 {
		t.Fatalf("call 1 = (%+v, %v); want SeasonCount=1", got1, err)
	}

	now = now.Add(4 * time.Minute)
	got2, err := cache.GetOrLoad(context.Background(), load)
	if err != nil || got2.SeasonCount != 1 || atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("call 2 = (%+v, %v, calls=%d); want cached SeasonCount=1", got2, err, calls)
	}

	now = now.Add(2 * time.Minute)
	got3, err := cache.GetOrLoad(context.Background(), load)
	if err != nil || got3.SeasonCount != 2 || atomic.LoadInt32(&calls) != 2 {
		t.Fatalf("call 3 = (%+v, %v, calls=%d); want reloaded SeasonCount=2", got3, err, calls)
	}

	cache.Invalidate()
	got4, err := cache.GetOrLoad(context.Background(), load)
	if err != nil || got4.SeasonCount != 3 || atomic.LoadInt32(&calls) != 3 {
		t.Fatalf("call 4 = (%+v, %v, calls=%d); want invalidated reload SeasonCount=3", got4, err, calls)
	}
}

func TestStatsPageCacheSingleFlightAndCancelledCallerIsolation(t *testing.T) {
	cache := newStatsPageCache(5 * time.Minute)
	started := make(chan struct{})
	release := make(chan struct{})
	var calls int32

	load := func(ctx context.Context) (appstats.PageData, error) {
		if atomic.AddInt32(&calls, 1) == 1 {
			close(started)
		}
		select {
		case <-release:
			return appstats.PageData{SeasonCount: 13}, nil
		case <-ctx.Done():
			return appstats.PageData{}, ctx.Err()
		}
	}

	ctxCancelled, cancel := context.WithCancel(context.Background())
	cancelledErrCh := make(chan error, 1)
	go func() {
		_, err := cache.GetOrLoad(ctxCancelled, load)
		cancelledErrCh <- err
	}()

	<-started

	const peers = 5
	results := make(chan appstats.PageData, peers)
	errs := make(chan error, peers)
	var wg sync.WaitGroup
	for i := 0; i < peers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			data, err := cache.GetOrLoad(context.Background(), load)
			if err != nil {
				errs <- err
				return
			}
			results <- data
		}()
	}

	// Cancelling the initiating caller must NOT abort coalesced peers.
	cancel()
	if err := <-cancelledErrCh; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled caller err = %v; want context.Canceled", err)
	}

	close(release)
	wg.Wait()
	close(results)
	close(errs)

	for err := range errs {
		t.Fatalf("peer returned error: %v", err)
	}
	count := 0
	for data := range results {
		count++
		if data.SeasonCount != 13 {
			t.Fatalf("peer SeasonCount = %d; want 13", data.SeasonCount)
		}
	}
	if count != peers {
		t.Fatalf("got %d peer results; want %d", count, peers)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("load called %d times; want 1 coalesced flight", got)
	}
}

func TestStatsPageCacheSkipsErrorsAndWarningsAndDisabledTTL(t *testing.T) {
	t.Run("errors not cached", func(t *testing.T) {
		cache := newStatsPageCache(5 * time.Minute)
		var calls int32
		load := func(context.Context) (appstats.PageData, error) {
			if atomic.AddInt32(&calls, 1) == 1 {
				return appstats.PageData{}, errors.New("boom")
			}
			return appstats.PageData{SeasonCount: 7}, nil
		}
		if _, err := cache.GetOrLoad(context.Background(), load); err == nil {
			t.Fatal("expected error on call 1")
		}
		got, err := cache.GetOrLoad(context.Background(), load)
		if err != nil || got.SeasonCount != 7 || atomic.LoadInt32(&calls) != 2 {
			t.Fatalf("call 2 = (%+v, %v, calls=%d); want retry SeasonCount=7", got, err, calls)
		}
	})

	t.Run("warnings not cached", func(t *testing.T) {
		cache := newStatsPageCache(5 * time.Minute)
		var calls int32
		load := func(context.Context) (appstats.PageData, error) {
			if atomic.AddInt32(&calls, 1) == 1 {
				return appstats.PageData{SeasonCount: 5, Warnings: []error{errors.New("partial outage")}}, nil
			}
			return appstats.PageData{SeasonCount: 6}, nil
		}
		got1, err := cache.GetOrLoad(context.Background(), load)
		if err != nil || len(got1.Warnings) != 1 {
			t.Fatalf("call 1 = (%+v, %v); want warning", got1, err)
		}
		got2, err := cache.GetOrLoad(context.Background(), load)
		if err != nil || got2.SeasonCount != 6 || atomic.LoadInt32(&calls) != 2 {
			t.Fatalf("call 2 = (%+v, %v, calls=%d); want retry SeasonCount=6", got2, err, calls)
		}
	})

	t.Run("disabled cache returns nil and bypasses", func(t *testing.T) {
		if c := newStatsPageCache(0); c != nil {
			t.Fatalf("expected nil cache for ttl=0, got %+v", c)
		}
		var calls int32
		var nilCache *statsPageCache
		load := func(context.Context) (appstats.PageData, error) {
			n := atomic.AddInt32(&calls, 1)
			return appstats.PageData{SeasonCount: int(n)}, nil
		}
		if _, err := nilCache.GetOrLoad(context.Background(), load); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if _, err := nilCache.GetOrLoad(context.Background(), load); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if atomic.LoadInt32(&calls) != 2 {
			t.Fatalf("calls = %d; want 2", calls)
		}
	})
}
