package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func newESPNPositionTestFetcher(serverURL string, logBuf *bytes.Buffer, nowFn func() time.Time) *espnPositionFetcher {
	var writer io.Writer = io.Discard
	if logBuf != nil {
		writer = logBuf
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	return &espnPositionFetcher{
		client:          &http.Client{Timeout: 2 * time.Second},
		logger:          slog.New(slog.NewTextHandler(writer, &slog.HandlerOptions{Level: slog.LevelDebug})),
		now:             nowFn,
		baseURL:         serverURL + "/athletes/%s",
		timeout:         2 * time.Second,
		missTTL:         10 * time.Minute,
		maxCacheEntries: espnPositionMaxCacheEntries,
		positions:       make(map[string]string),
		misses:          make(map[string]time.Time),
	}
}

func TestESPNPositionLookupSuccessAndCaching(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/100"):
			_, _ = io.WriteString(w, `{"id":"100","position":{"abbreviation":"RB","name":"Running Back"}}`)
		case strings.HasSuffix(r.URL.Path, "/200"):
			_, _ = io.WriteString(w, `{"id":"200","position":"wide receiver"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	fetcher := newESPNPositionTestFetcher(server.URL, nil, nil)
	got, err := fetcher.LookupPositions(context.Background(), []string{"100", "200", "100", "", "0"})
	if err != nil {
		t.Fatalf("LookupPositions returned error: %v", err)
	}
	if got["100"] != "RB" || got["200"] != "WR" {
		t.Fatalf("got positions %#v; want 100=RB, 200=WR", got)
	}
	if hits.Load() != 2 {
		t.Fatalf("HTTP hits = %d; want 2", hits.Load())
	}

	gotAgain, err := fetcher.LookupPositions(context.Background(), []string{"100", "200"})
	if err != nil {
		t.Fatalf("second LookupPositions returned error: %v", err)
	}
	if gotAgain["100"] != "RB" || gotAgain["200"] != "WR" {
		t.Fatalf("got cached positions %#v; want 100=RB, 200=WR", gotAgain)
	}
	if hits.Load() != 2 {
		t.Fatalf("HTTP hits after cache hit = %d; want 2", hits.Load())
	}
}

func TestESPNPositionLookupTransientNon2xxNotCached(t *testing.T) {
	var failFirst atomic.Bool
	failFirst.Store(true)
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if failFirst.Load() {
			http.Error(w, "upstream error", http.StatusInternalServerError)
			return
		}
		_, _ = io.WriteString(w, `{"id":"300","position":{"abbreviation":"TE"}}`)
	}))
	defer server.Close()

	logBuf := &bytes.Buffer{}
	fetcher := newESPNPositionTestFetcher(server.URL, logBuf, nil)

	got, err := fetcher.LookupPositions(context.Background(), []string{"300"})
	if err != nil {
		t.Fatalf("first LookupPositions returned error: %v", err)
	}
	if got["300"] != "" {
		t.Fatalf("got %q on 500; want empty", got["300"])
	}
	if !strings.Contains(logBuf.String(), "non-2xx") {
		t.Fatalf("expected warn log for non-2xx; got %s", logBuf.String())
	}

	failFirst.Store(false)
	got, err = fetcher.LookupPositions(context.Background(), []string{"300"})
	if err != nil {
		t.Fatalf("second LookupPositions returned error: %v", err)
	}
	if got["300"] != "TE" {
		t.Fatalf("got %q on retry; want TE", got["300"])
	}
	if hits.Load() != 2 {
		t.Fatalf("HTTP hits = %d; want 2", hits.Load())
	}
}

func TestESPNPositionLookup404CachedUntilMissTTLExpires(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	var returnOK atomic.Bool
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if !returnOK.Load() {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, `{"id":"404","position":{"abbreviation":"QB"}}`)
	}))
	defer server.Close()

	fetcher := newESPNPositionTestFetcher(server.URL, nil, func() time.Time { return now })

	if got, err := fetcher.LookupPositions(context.Background(), []string{"404"}); err != nil || got["404"] != "" {
		t.Fatalf("initial 404 lookup = (%#v, %v); want empty, nil", got, err)
	}
	if hits.Load() != 1 {
		t.Fatalf("HTTP hits = %d; want 1", hits.Load())
	}

	// Within miss TTL: should skip HTTP.
	now = now.Add(5 * time.Minute)
	returnOK.Store(true)
	if got, err := fetcher.LookupPositions(context.Background(), []string{"404"}); err != nil || got["404"] != "" {
		t.Fatalf("cached miss lookup = (%#v, %v); want empty, nil", got, err)
	}
	if hits.Load() != 1 {
		t.Fatalf("HTTP hits within miss TTL = %d; want 1", hits.Load())
	}

	// Past miss TTL: should retry and succeed.
	now = now.Add(6 * time.Minute)
	got, err := fetcher.LookupPositions(context.Background(), []string{"404"})
	if err != nil {
		t.Fatalf("post-TTL lookup returned error: %v", err)
	}
	if got["404"] != "QB" {
		t.Fatalf("got %q after TTL expiry; want QB", got["404"])
	}
	if hits.Load() != 2 {
		t.Fatalf("HTTP hits after TTL expiry = %d; want 2", hits.Load())
	}
}

func TestESPNPositionLookupMalformedJSONLogsWarnAndDoesNotCacheMiss(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if hits.Load() == 1 {
			_, _ = io.WriteString(w, `{not valid json`)
			return
		}
		_, _ = io.WriteString(w, `{"id":"500","position":"K"}`)
	}))
	defer server.Close()

	logBuf := &bytes.Buffer{}
	fetcher := newESPNPositionTestFetcher(server.URL, logBuf, nil)

	got, err := fetcher.LookupPositions(context.Background(), []string{"500"})
	if err != nil || got["500"] != "" {
		t.Fatalf("malformed lookup = (%#v, %v); want empty, nil", got, err)
	}
	if !strings.Contains(logBuf.String(), "failed to parse") {
		t.Fatalf("expected parse warning; got %s", logBuf.String())
	}

	got, err = fetcher.LookupPositions(context.Background(), []string{"500"})
	if err != nil || got["500"] != "K" {
		t.Fatalf("retry lookup = (%#v, %v); want K, nil", got, err)
	}
}

func TestESPNPositionLookupOversizedBodyIsCapped(t *testing.T) {
	huge := `{"id":"600","position":"` + strings.Repeat("A", int(espnPositionResponseLimit)+512) + `"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, huge)
	}))
	defer server.Close()

	logBuf := &bytes.Buffer{}
	fetcher := newESPNPositionTestFetcher(server.URL, logBuf, nil)

	got, err := fetcher.LookupPositions(context.Background(), []string{"600"})
	if err != nil {
		t.Fatalf("LookupPositions returned error: %v", err)
	}
	if got["600"] != "" {
		t.Fatalf("got %q for oversized body; want empty", got["600"])
	}
	if !strings.Contains(logBuf.String(), "exceeded size limit") {
		t.Fatalf("expected size limit warning; got %s", logBuf.String())
	}
	if len(fetcher.misses) != 0 {
		t.Fatalf("oversized body error should not cache miss, got %v", fetcher.misses)
	}
}

func TestESPNPositionLookupRespectsContextCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()

	fetcher := newESPNPositionTestFetcher(server.URL, nil, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	got, err := fetcher.LookupPositions(ctx, []string{"700"})
	if err == nil {
		t.Fatal("expected context cancellation error")
	}
	if got["700"] != "" {
		t.Fatalf("got %q on cancelled ctx; want empty", got["700"])
	}
	if len(fetcher.misses) != 0 {
		t.Fatalf("cancelled lookup must not cache miss, got %v", fetcher.misses)
	}
}

func TestESPNPositionLookupRespectsMaxCacheEntries(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"id":"x","position":"WR"}`)
	}))
	defer server.Close()

	fetcher := newESPNPositionTestFetcher(server.URL, nil, nil)
	fetcher.maxCacheEntries = 3

	_, err := fetcher.LookupPositions(context.Background(), []string{"1", "2", "3", "4", "5"})
	if err != nil {
		t.Fatalf("LookupPositions returned error: %v", err)
	}

	fetcher.mu.Lock()
	total := len(fetcher.positions) + len(fetcher.misses)
	fetcher.mu.Unlock()
	if total > 3 {
		t.Fatalf("cache size = %d; want <= 3", total)
	}
}
