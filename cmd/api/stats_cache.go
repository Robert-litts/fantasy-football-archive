package main

import (
	"context"
	"sync"
	"time"

	appstats "github.com/Robert-litts/fantasy-football-archive/internal/stats"
)

const (
	defaultStatsCacheTTL  = 5 * time.Minute
	statsCacheLoadTimeout = 30 * time.Second
)

type statsCacheFlight struct {
	done chan struct{}
	data appstats.PageData
	err  error
}

type statsPageCache struct {
	ttl      time.Duration
	now      func() time.Time
	mu       sync.Mutex
	hasEntry bool
	entry    appstats.PageData
	expires  time.Time
	inflight *statsCacheFlight
}

func newStatsPageCache(ttl time.Duration) *statsPageCache {
	if ttl <= 0 {
		return nil
	}
	return &statsPageCache{
		ttl: ttl,
		now: time.Now,
	}
}

func (c *statsPageCache) GetOrLoad(ctx context.Context, load func(context.Context) (appstats.PageData, error)) (appstats.PageData, error) {
	if c == nil || c.ttl <= 0 {
		return load(ctx)
	}

	c.mu.Lock()
	if c.hasEntry && c.now().Before(c.expires) {
		entry := c.entry
		c.mu.Unlock()
		return entry, nil
	}
	if c.inflight != nil {
		flight := c.inflight
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return appstats.PageData{}, ctx.Err()
		case <-flight.done:
			return flight.data, flight.err
		}
	}

	flight := &statsCacheFlight{done: make(chan struct{})}
	c.inflight = flight
	c.mu.Unlock()

	go func() {
		loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), statsCacheLoadTimeout)
		defer cancel()

		data, err := load(loadCtx)
		flight.data = data
		flight.err = err

		c.mu.Lock()
		if err == nil && len(data.Warnings) == 0 {
			c.entry = data
			c.hasEntry = true
			c.expires = c.now().Add(c.ttl)
		}
		if c.inflight == flight {
			c.inflight = nil
		}
		c.mu.Unlock()
		close(flight.done)
	}()

	select {
	case <-ctx.Done():
		return appstats.PageData{}, ctx.Err()
	case <-flight.done:
		return flight.data, flight.err
	}
}

func (c *statsPageCache) Invalidate() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.hasEntry = false
	c.entry = appstats.PageData{}
	c.expires = time.Time{}
	c.mu.Unlock()
}
