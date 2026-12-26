package templates

import (
	"bytes"
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Robert-litts/fantasy-football-archive/internal/archive"
	matchupsview "github.com/Robert-litts/fantasy-football-archive/internal/matchupsview"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeperdb"
	appstats "github.com/Robert-litts/fantasy-football-archive/internal/stats"
)

func TestAppShellNavigationAndFooter(t *testing.T) {
	var out bytes.Buffer
	err := AppShell("/app/stats", Rules()).Render(context.Background(), &out)
	if err != nil {
		t.Fatalf("render AppShell: %v", err)
	}

	html := out.String()
	expectedPaths := []string{
		"/app/home",
		"/app/leagues",
		"/app/teams",
		"/app/matchups",
		"/app/drafts",
		"/app/stats",
		"/app/rules",
	}

	for _, path := range expectedPaths {
		assertContains(t, html, `href="`+path+`"`)
		assertContains(t, html, `hx-get="`+path+`"`)
	}
	assertContains(t, html, `hx-target="#app-main"`)
	assertContains(t, html, `hx-push-url="true"`)
	assertContains(t, html, `aria-current="page"`)
	assertContains(t, html, `href="/auth/auth0/logout"`)
	if strings.Contains(html, `href="/app/dashboard"`) {
		t.Fatalf("nav should not include /app/dashboard")
	}
	if strings.Contains(html, `href="/app/diagnostics/sleeper"`) {
		t.Fatalf("nav should not include /app/diagnostics/sleeper")
	}
	currentYear := strconv.Itoa(time.Now().Year())
	assertContains(t, html, "© "+currentYear+" Fantasy Football Archive")
}

func TestHomeAndRulesRenderCleanFragments(t *testing.T) {
	t.Run("Home", func(t *testing.T) {
		var out bytes.Buffer
		err := Home(13, time.Time{}, archive.SeasonResultList{}).Render(context.Background(), &out)
		if err != nil {
			t.Fatalf("render Home: %v", err)
		}
		html := out.String()
		if strings.Contains(strings.ToLower(html), "<!doctype html>") {
			t.Fatalf("Home should render a fragment, not a full document")
		}
		assertContains(t, html, "Dem Boys Fantasy Football League")
		assertContains(t, html, "Draft time unavailable")
	})

	t.Run("Rules", func(t *testing.T) {
		var out bytes.Buffer
		err := Rules().Render(context.Background(), &out)
		if err != nil {
			t.Fatalf("render Rules: %v", err)
		}
		html := out.String()
		if strings.Contains(strings.ToLower(html), "<!doctype html>") {
			t.Fatalf("Rules should render a fragment, not a full document")
		}
		for _, badClass := range []string{"text-white-900", "text-whitey-900", "text-white-800", "text-white-700", "text-white-600", "bg-black-50", "bg-gray-100"} {
			if strings.Contains(html, badClass) {
				t.Fatalf("Rules contains invalid or light-mode class %q", badClass)
			}
		}
		assertContains(t, html, "League Constitution")
		assertContains(t, html, "Men's 10km Olympic swimmer")
	})
}

func TestLeaguesTemplateUsesColspan6WithoutRedundantPolling(t *testing.T) {
	var out bytes.Buffer
	err := Leagues(archive.LeagueList{}).Render(context.Background(), &out)
	if err != nil {
		t.Fatalf("render Leagues: %v", err)
	}
	html := out.String()
	assertContains(t, html, `colspan="6"`)
	if strings.Contains(html, `colspan="7"`) {
		t.Fatalf("Leagues should use colspan=6, not colspan=7")
	}
	if strings.Contains(html, `hx-trigger="load, every 30s"`) {
		t.Fatalf("Leagues should not double-fetch and poll static archive data")
	}
}

func TestSleeperDiagnosticsTemplateRendersReportsAndEmptyState(t *testing.T) {
	t.Run("populated", func(t *testing.T) {
		var out bytes.Buffer
		reports := []sleeperdb.ListLeagueReportsRow{
			{
				Season:                     2024,
				Name:                       "Dynasty Main",
				TeamCount:                  12,
				TotalRosters:               12,
				DraftPickCount:             192,
				MatchupMinWeek:             1,
				MatchupMaxWeek:             17,
				MatchupEntryCount:          204,
				WeeklyRosterEntryCount:     1000,
				PlayoffBracketMatchupCount: 6,
				ChampionTeamName:           "Alpha",
				RunnerUpTeamName:           "",
			},
			{
				Season:         2025,
				Name:           "Pre-draft",
				MatchupMinWeek: 0,
			},
		}
		if err := SleeperDiagnostics(reports).Render(context.Background(), &out); err != nil {
			t.Fatalf("render SleeperDiagnostics: %v", err)
		}
		html := out.String()
		assertContains(t, html, "Dynasty Main")
		assertContains(t, html, "12/12")
		assertContains(t, html, "1-17")
		assertContains(t, html, "Alpha")
		assertContains(t, html, "missing")
		assertContains(t, html, "Pre-draft")
		assertContains(t, html, "none")
	})

	t.Run("empty", func(t *testing.T) {
		var out bytes.Buffer
		if err := SleeperDiagnostics(nil).Render(context.Background(), &out); err != nil {
			t.Fatalf("render SleeperDiagnostics empty: %v", err)
		}
		assertContains(t, out.String(), "No Sleeper archive leagues found.")
	})
}

func TestTemplatesHaveNoInlineScriptsAndLoginHasNoInlineStyle(t *testing.T) {
	assertOnlyExternalScripts := func(name, html string) {
		t.Helper()
		rest := html
		for {
			idx := strings.Index(strings.ToLower(rest), "<script")
			if idx == -1 {
				break
			}
			end := strings.Index(rest[idx:], ">")
			if end == -1 {
				t.Fatalf("%s has unclosed <script tag", name)
			}
			tag := rest[idx : idx+end+1]
			if !strings.Contains(tag, `src="/static/`) {
				t.Fatalf("%s contains inline or non-local script tag: %s", name, tag)
			}
			rest = rest[idx+end+1:]
		}
	}

	var shellOut bytes.Buffer
	if err := AppShell("/app/home", Rules()).Render(context.Background(), &shellOut); err != nil {
		t.Fatalf("render AppShell: %v", err)
	}
	assertOnlyExternalScripts("AppShell", shellOut.String())
	assertContains(t, shellOut.String(), `src="/static/js/app.js"`)

	var matchupsOut bytes.Buffer
	if err := Matchups(matchupsview.PageData{}).Render(context.Background(), &matchupsOut); err != nil {
		t.Fatalf("render Matchups: %v", err)
	}
	assertOnlyExternalScripts("Matchups", matchupsOut.String())

	var statsOut bytes.Buffer
	if err := Stats(appstats.PageData{}).Render(context.Background(), &statsOut); err != nil {
		t.Fatalf("render Stats: %v", err)
	}
	assertOnlyExternalScripts("Stats", statsOut.String())

	var loginOut bytes.Buffer
	if err := Login().Render(context.Background(), &loginOut); err != nil {
		t.Fatalf("render Login: %v", err)
	}
	assertOnlyExternalScripts("Login", loginOut.String())
	if strings.Contains(strings.ToLower(loginOut.String()), "<style") {
		t.Fatalf("Login should not contain inline <style> tag")
	}
}
