package templates

import (
	"bytes"
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Robert-litts/fantasy-football-archive/internal/archive"
	"github.com/Robert-litts/fantasy-football-archive/internal/diagnosticsview"
	draftsview "github.com/Robert-litts/fantasy-football-archive/internal/draftsview"
	matchupsview "github.com/Robert-litts/fantasy-football-archive/internal/matchupsview"
	playersview "github.com/Robert-litts/fantasy-football-archive/internal/playersview"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeperdb"
	appstats "github.com/Robert-litts/fantasy-football-archive/internal/stats"
	teamsview "github.com/Robert-litts/fantasy-football-archive/internal/teamsview"
)

func TestAppShellNavigationAndFooter(t *testing.T) {
	var out bytes.Buffer
	err := AppShell("/app/stats", false, Rules()).Render(context.Background(), &out)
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
		"/app/players",
		"/app/stats",
		"/app/rules",
	}

	for _, path := range expectedPaths {
		assertContains(t, html, `href="`+path+`"`)
		assertContains(t, html, `hx-get="`+path+`"`)
	}
	assertContains(t, html, `class="skip-link" href="#app-main"`)
	assertContains(t, html, `hx-target="#app-main"`)
	assertContains(t, html, `hx-push-url="true"`)
	assertContains(t, html, `aria-current="page"`)
	assertContains(t, html, `data-has-current="false"`)
	assertContains(t, html, `>Seasons<`)
	assertContains(t, html, `>Records<`)
	assertContains(t, html, `action="/logout"`)
	assertContains(t, html, `>Logout<`)
	if strings.Contains(html, "Demo Mode") {
		t.Fatalf("private shell should not show Demo Mode banner")
	}
	if strings.Contains(html, `href="/app/dashboard"`) {
		t.Fatalf("nav should not include /app/dashboard")
	}
	if strings.Contains(html, `href="/app/diagnostics/sleeper"`) {
		t.Fatalf("nav should not include /app/diagnostics/sleeper")
	}
	currentYear := strconv.Itoa(time.Now().Year())
	assertContains(t, html, "© "+currentYear+" Fantasy Football Archive")

	var moreOut bytes.Buffer
	if err := AppShell("/app/teams", false, Rules()).Render(context.Background(), &moreOut); err != nil {
		t.Fatalf("render More-active AppShell: %v", err)
	}
	assertContains(t, moreOut.String(), `data-has-current="true"`)

	var demoOut bytes.Buffer
	if err := AppShell("/app/stats", true, Rules()).Render(context.Background(), &demoOut); err != nil {
		t.Fatalf("render demo AppShell: %v", err)
	}
	demoHTML := demoOut.String()
	assertContains(t, demoHTML, "Demo Mode")
	if strings.Contains(demoHTML, `action="/logout"`) {
		t.Fatalf("demo shell should omit Logout form")
	}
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
		assertContains(t, html, "No seasons archived yet.")
		if strings.Contains(html, "Draft time unavailable") {
			t.Fatalf("Home should not render boxed Draft time unavailable badge")
		}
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
		assertContains(t, html, "0–99 yards")
		assertContains(t, html, "350–399 yards")
		if strings.Contains(html, "300–349 yards") {
			t.Fatalf("Rules should not contain unconfigured 300–349 yards row")
		}
		if strings.Contains(html, "0-100 yards") {
			t.Fatalf("Rules should not contain overlapping 0-100 yards range")
		}
		if strings.Contains(html, "border-l-4") {
			t.Fatalf("Rules should not contain border-l-4 side-tab box")
		}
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
		if err := SleeperDiagnostics(diagnosticsview.SleeperDiagnosticsPage{Reports: reports}).Render(context.Background(), &out); err != nil {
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

	t.Run("identities file shows basename only", func(t *testing.T) {
		var out bytes.Buffer
		err := SleeperDiagnostics(diagnosticsview.SleeperDiagnosticsPage{
			OwnerIdentities: diagnosticsview.OwnerIdentityReport{
				IdentitiesFile: "/var/lib/deep/host/path/owner-identities.json",
				AliasCount:     4,
			},
		}).Render(context.Background(), &out)
		if err != nil {
			t.Fatalf("render SleeperDiagnostics identities: %v", err)
		}
		html := out.String()
		assertContains(t, html, "owner-identities.json")
		if strings.Contains(html, "/var/lib/deep/host/path") {
			t.Fatalf("SleeperDiagnostics must not expose full host filesystem path: %s", html)
		}
	})

	t.Run("empty", func(t *testing.T) {
		var out bytes.Buffer
		if err := SleeperDiagnostics(diagnosticsview.SleeperDiagnosticsPage{}).Render(context.Background(), &out); err != nil {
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
	if err := AppShell("/app/home", false, Rules()).Render(context.Background(), &shellOut); err != nil {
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
	if err := Login("Incorrect league passcode.", "/app/drafts").Render(context.Background(), &loginOut); err != nil {
		t.Fatalf("render Login: %v", err)
	}
	assertOnlyExternalScripts("Login", loginOut.String())
	if strings.Contains(strings.ToLower(loginOut.String()), "<style") {
		t.Fatalf("Login should not contain inline <style> tag")
	}
	assertContains(t, loginOut.String(), `action="/login"`)
	assertContains(t, loginOut.String(), `name="passcode"`)
	assertContains(t, loginOut.String(), `value="/app/drafts"`)
	assertContains(t, loginOut.String(), "Incorrect league passcode.")

	var draftsOut bytes.Buffer
	if err := Drafts(draftsview.PageData{
		SelectedLeague: archive.LeagueSummary{Provider: archive.ProviderESPN, ID: 1, Season: 2021, Name: "ESPN 2021", TeamCount: 2},
		TeamCount:      2,
		MaxRounds:      1,
		MaxPicks:       1,
		Picks: []draftsview.PickRow{
			{OverallPick: 1, RoundNum: 1, RoundPick: 1, TeamName: "Alpha", PlayerName: "Drake Maye", PlayerESPNID: "123", Position: "QB"},
		},
	}).Render(context.Background(), &draftsOut); err != nil {
		t.Fatalf("render Drafts: %v", err)
	}
	assertOnlyExternalScripts("Drafts", draftsOut.String())

	var playersOut bytes.Buffer
	if err := Players(playersview.PageData{
		TotalPlayers:    1,
		TotalDraftPicks: 2,
		FirstSeason:     2021,
		LastSeason:      2025,
		Results: []playersview.PlayerCareer{
			{Key: "espn:4040715", Name: "Drake Maye", ESPNID: "4040715", Position: "QB", NFLTeam: "NE", TimesDrafted: 2, FirstSeason: 2021, LastSeason: 2025, HighestPick: 1, AveragePick: 1.5, MostFrequentOwner: "Alice", MostFrequentOwnerCount: 2},
		},
	}).Render(context.Background(), &playersOut); err != nil {
		t.Fatalf("render Players: %v", err)
	}
	assertOnlyExternalScripts("Players", playersOut.String())

	sampleSeasons := archive.SeasonResultList{
		Seasons: []archive.SeasonResult{
			{
				Provider: archive.ProviderSleeper, LeagueID: 3, Season: 2025, LeagueName: "Dem Boys", TeamCount: 10,
				Champion: "Montauk Monsters", ChampionOwner: "Mike", RunnerUp: "Sunrise Hwy", RunnerUpOwner: "Rob",
				FinalWeek: 17, HasChampionshipScore: true, ChampionScore: "158.14", RunnerUpScore: "154.62", Margin: "3.52",
				HasChampionRecord: true, ChampionWins: 11, ChampionLosses: 3, ChampionPointsFor: "1,710.1",
				HasLastPlace: true, LastPlaceTeam: "Gray Ghosts", LastPlaceOwner: "Gray", LastPlaceWins: 2, LastPlaceLosses: 12,
			},
			{Provider: archive.ProviderESPN, LeagueID: 7, Season: 2021, LeagueName: "ESPN 2021", TeamCount: 10, Champion: "Southern State", ChampionOwner: "Chris", RunnerUp: "LIRR Delayed", RunnerUpOwner: "Mike"},
		},
	}
	var homeOut bytes.Buffer
	if err := Home(13, time.Time{}, sampleSeasons).Render(context.Background(), &homeOut); err != nil {
		t.Fatalf("render Home: %v", err)
	}
	homeHTML := homeOut.String()
	assertOnlyExternalScripts("Home", homeHTML)
	for _, want := range []string{
		`data-home-subway-map="true"`,
		`role="radiogroup"`,
		`Championship Final`,
		`All-Time Championships`,
		`data-season-stop="2021"`,
		`data-season-panel="2021"`,
		`158.14`,
		`3.52 pts`,
		`Gray Ghosts`,
		`No bracket archived from ESPN`,
		`Est. 2013 · Long Island, NY`,
	} {
		assertContains(t, homeHTML, want)
	}
	for _, banned := range []string{
		`ESPN DELETED`,
		`Draft time unavailable`,
		`JAMAICA TRANSFER`,
		`Station Stop`,
		`ESPN Branch`,
		`Sleeper Express`,
		` stops`,
	} {
		if strings.Contains(homeHTML, banned) {
			t.Fatalf("Home should not contain removed copy %q", banned)
		}
	}

	var resultsOut bytes.Buffer
	if err := SeasonResults(sampleSeasons).Render(context.Background(), &resultsOut); err != nil {
		t.Fatalf("render SeasonResults: %v", err)
	}
	resultsHTML := resultsOut.String()
	assertOnlyExternalScripts("SeasonResults", resultsHTML)
	assertContains(t, resultsHTML, `>Mike</a>`)
	for _, banned := range []string{
		`ESPN DELETED`,
		`JAMAICA TRANSFER`,
		`Station Stop`,
		`ESPN Branch`,
		`Sleeper Express`,
		` stops`,
	} {
		if strings.Contains(resultsHTML, banned) {
			t.Fatalf("SeasonResults should not contain removed copy %q", banned)
		}
	}

	var bracketsOut bytes.Buffer
	if err := PlayoffBrackets(matchupsview.PlayoffBracketsData{
		Available: true,
		Winners: []matchupsview.BracketRound{
			{RoundNum: 1, Label: "Finals", Matchups: []matchupsview.BracketMatchupCard{{MatchupID: 1, Slot1TeamName: "Alpha", Slot2TeamName: "Beta", IsChampionship: true}}},
		},
	}).Render(context.Background(), &bracketsOut); err != nil {
		t.Fatalf("render PlayoffBrackets: %v", err)
	}
	assertOnlyExternalScripts("PlayoffBrackets", bracketsOut.String())

	var leaguesOut bytes.Buffer
	if err := Leagues(archive.LeagueList{}).Render(context.Background(), &leaguesOut); err != nil {
		t.Fatalf("render Leagues: %v", err)
	}
	var teamsOut bytes.Buffer
	if err := Teams(teamsview.PageData{}).Render(context.Background(), &teamsOut); err != nil {
		t.Fatalf("render Teams: %v", err)
	}
	var ownerOut bytes.Buffer
	if err := OwnerProfile(appstats.OwnerProfile{Owner: "Alice"}, appstats.PageData{}).Render(context.Background(), &ownerOut); err != nil {
		t.Fatalf("render OwnerProfile: %v", err)
	}
	var rulesOut bytes.Buffer
	if err := Rules().Render(context.Background(), &rulesOut); err != nil {
		t.Fatalf("render Rules: %v", err)
	}
	var errPageOut bytes.Buffer
	if err := ErrorPage(404, "Not Found", "the requested resource could not be found").Render(context.Background(), &errPageOut); err != nil {
		t.Fatalf("render ErrorPage: %v", err)
	}
	assertContains(t, errPageOut.String(), "The requested resource could not be found.")
	if strings.Contains(errPageOut.String(), ">Sign In<") {
		t.Fatalf("404 ErrorPage should not show Sign In button")
	}
	var errFragOut bytes.Buffer
	if err := ErrorFragment(400, "Bad Request", "invalid id").Render(context.Background(), &errFragOut); err != nil {
		t.Fatalf("render ErrorFragment: %v", err)
	}
	var diagOut bytes.Buffer
	if err := SleeperDiagnostics(diagnosticsview.SleeperDiagnosticsPage{}).Render(context.Background(), &diagOut); err != nil {
		t.Fatalf("render SleeperDiagnostics: %v", err)
	}

	for _, tc := range []struct {
		name string
		html string
	}{
		{name: "AppShell", html: shellOut.String()},
		{name: "Leagues", html: leaguesOut.String()},
		{name: "Matchups", html: matchupsOut.String()},
		{name: "PlayoffBrackets", html: bracketsOut.String()},
		{name: "Teams", html: teamsOut.String()},
		{name: "Stats", html: statsOut.String()},
		{name: "OwnerProfile", html: ownerOut.String()},
		{name: "Login", html: loginOut.String()},
		{name: "Drafts", html: draftsOut.String()},
		{name: "Players", html: playersOut.String()},
		{name: "Rules", html: rulesOut.String()},
		{name: "ErrorPage", html: errPageOut.String()},
		{name: "ErrorFragment", html: errFragOut.String()},
		{name: "SleeperDiagnostics", html: diagOut.String()},
		{name: "Home", html: homeHTML},
		{name: "SeasonResults", html: resultsHTML},
	} {
		lower := strings.ToLower(tc.html)
		for _, attr := range []string{"onerror=", "onclick=", "onchange=", "oninput=", "onload=", "onsubmit="} {
			if strings.Contains(lower, attr) {
				t.Fatalf("%s contains inline event handler %s", tc.name, attr)
			}
		}
		if strings.Contains(lower, "<style") {
			t.Fatalf("%s should not contain inline <style> tag", tc.name)
		}
		if strings.Contains(lower, `style="`) {
			t.Fatalf("%s should not contain inline style attribute", tc.name)
		}
	}
}

func TestDraftBoardRendersFilterControlsAndCardAttributes(t *testing.T) {
	t.Run("without keepers", func(t *testing.T) {
		var out bytes.Buffer
		err := DraftBoard(draftsview.PageData{
			TeamCount: 2,
			MaxRounds: 1,
			MaxPicks:  2,
			Picks: []draftsview.PickRow{
				{OverallPick: 1, RoundNum: 1, RoundPick: 1, TeamName: "Alpha Squad", PlayerName: "Drake Maye", PlayerESPNID: "4040715", Position: "QB"},
				{OverallPick: 2, RoundNum: 1, RoundPick: 2, TeamName: "Beta Force", PlayerName: "Saints D/ST", Position: "DEF"},
			},
		}).Render(context.Background(), &out)
		if err != nil {
			t.Fatalf("render DraftBoard: %v", err)
		}
		html := out.String()
		for _, want := range []string{
			`data-draft-filter-root="true"`,
			`data-draft-search="true"`,
			`data-draft-hide-toggle="true"`,
			`data-draft-match-count="true"`,
			`All 2 picks`,
			`data-draft-reset="true"`,
			`data-draft-pos-pill="ALL"`,
			`data-draft-pos-pill="QB"`,
			`data-draft-pos-pill="RB"`,
			`data-draft-pos-pill="WR"`,
			`data-draft-pos-pill="TE"`,
			`data-draft-pos-pill="K"`,
			`data-draft-pos-pill="D/ST"`,
			`data-position="QB"`,
			`data-position="D/ST"`,
			`data-search="drake maye alpha squad"`,
			`data-fallback-hide="true"`,
			`href="/app/players?player=espn%3A4040715"`,
			`href="/app/players?q=Saints+D%2FST"`,
		} {
			assertContains(t, html, want)
		}
		if strings.Contains(html, `data-draft-keeper-pill="true"`) {
			t.Fatalf("keeper pill should be hidden when no picks are keepers")
		}
		if strings.Contains(strings.ToLower(html), "onerror=") {
			t.Fatalf("draftboard must not use inline onerror handler")
		}
	})

	t.Run("with keepers", func(t *testing.T) {
		var out bytes.Buffer
		err := DraftBoard(draftsview.PageData{
			TeamCount: 2,
			MaxRounds: 1,
			MaxPicks:  1,
			Picks: []draftsview.PickRow{
				{OverallPick: 1, RoundNum: 1, RoundPick: 1, TeamName: "Alpha Squad", PlayerName: "Chase Brown", Position: "RB", KeeperStatus: true},
			},
		}).Render(context.Background(), &out)
		if err != nil {
			t.Fatalf("render DraftBoard with keepers: %v", err)
		}
		assertContains(t, out.String(), `data-draft-keeper-pill="true"`)
		assertContains(t, out.String(), `data-keeper="true"`)
		assertContains(t, out.String(), `data-draft-empty-slot="true"`)
	})
}

func TestArchiveCrossLinksAcrossTemplates(t *testing.T) {
	t.Run("Leagues keeps colspan 6 and links seasons and owners", func(t *testing.T) {
		var out bytes.Buffer
		err := Leagues(archive.LeagueList{
			Leagues: []archive.LeagueSummary{
				{Provider: archive.ProviderSleeper, ID: 42, Season: 2024, Name: "Dynasty", Champion: "Champs", ChampionOwner: "Alice", RunnerUp: "Runners", RunnerUpOwner: "Bob"},
			},
		}).Render(context.Background(), &out)
		if err != nil {
			t.Fatalf("render Leagues: %v", err)
		}
		html := out.String()
		for _, want := range []string{
			`/app/teams?id=sleeper%3A42`,
			`/app/matchups?id=sleeper%3A42`,
			`/app/drafts?id=sleeper%3A42`,
			`/app/matchups?id=sleeper%3A42&amp;view=bracket`,
			`href="/app/stats/owners/Alice"`,
			`href="/app/stats/owners/Bob"`,
			`hx-target="#app-main"`,
			`hx-push-url="true"`,
		} {
			assertContains(t, html, want)
		}
	})

	t.Run("SeasonResults links seasons and owners", func(t *testing.T) {
		var out bytes.Buffer
		err := SeasonResults(archive.SeasonResultList{
			Seasons: []archive.SeasonResult{
				{Provider: archive.ProviderESPN, LeagueID: 7, Season: 2021, LeagueName: "ESPN 2021", Champion: "Team A", ChampionOwner: "Alice Smith", RunnerUp: "Team B", RunnerUpOwner: "Bob"},
			},
		}).Render(context.Background(), &out)
		if err != nil {
			t.Fatalf("render SeasonResults: %v", err)
		}
		html := out.String()
		for _, want := range []string{`/app/teams?id=espn%3A7`, `/app/matchups?id=espn%3A7`, `/app/drafts?id=espn%3A7`, `href="/app/stats/owners/Alice%20Smith"`, `href="/app/stats/owners/Bob"`} {
			assertContains(t, html, want)
		}
	})

	t.Run("Teams and Drafts cross-link seasons and owners", func(t *testing.T) {
		var teamsOut bytes.Buffer
		err := TeamsTable(teamsview.PageData{
			SelectedLeague: archive.LeagueSummary{Provider: archive.ProviderSleeper, ID: 9, Season: 2025, Name: "Dem boys"},
			Teams:          []teamsview.TeamRow{{OwnerLabel: "WLee", TeamLabel: "Chasing Wins", FinalStanding: 1}},
		}).Render(context.Background(), &teamsOut)
		if err != nil {
			t.Fatalf("render TeamsTable: %v", err)
		}
		for _, want := range []string{`/app/matchups?id=sleeper%3A9`, `/app/drafts?id=sleeper%3A9`, `/app/matchups?id=sleeper%3A9&amp;view=bracket`, `href="/app/stats/owners/WLee"`} {
			assertContains(t, teamsOut.String(), want)
		}

		var rosterOut bytes.Buffer
		err = TeamRosterPanel(teamsview.TeamRosterData{
			LeagueKey:  "sleeper:9",
			LeagueName: "Dem boys",
			Season:     2025,
			Provider:   archive.ProviderSleeper,
			TeamName:   "Chasing Wins",
			OwnerLabel: "WLee",
			Starters: []teamsview.RosterPlayer{
				{Name: "Drake Maye", Position: "QB", Slot: "STARTER", NFLTeam: "NE", ESPNID: "4040715", IsStarter: true},
			},
		}).Render(context.Background(), &rosterOut)
		if err != nil {
			t.Fatalf("render TeamRosterPanel: %v", err)
		}
		assertContains(t, rosterOut.String(), `href="/app/players?player=espn%3A4040715"`)

		var draftsOut bytes.Buffer
		err = DraftContent(draftsview.PageData{
			SelectedLeague: archive.LeagueSummary{Provider: archive.ProviderESPN, ID: 9, Season: 2021, Name: "ESPN 2021"},
		}).Render(context.Background(), &draftsOut)
		if err != nil {
			t.Fatalf("render DraftContent: %v", err)
		}
		for _, want := range []string{`/app/teams?id=espn%3A9`, `/app/matchups?id=espn%3A9`} {
			assertContains(t, draftsOut.String(), want)
		}
	})
}

func TestCritiqueP1TemplateFixes(t *testing.T) {
	t.Run("AppShell includes route live region", func(t *testing.T) {
		var out bytes.Buffer
		if err := AppShell("/app/home", false, Rules()).Render(context.Background(), &out); err != nil {
			t.Fatalf("render AppShell: %v", err)
		}
		assertContains(t, out.String(), `id="route-live-region"`)
		assertContains(t, out.String(), `aria-live="polite"`)
	})

	t.Run("OwnerProfile renders explicit platform label in season history", func(t *testing.T) {
		var out bytes.Buffer
		profile := appstats.OwnerProfile{
			Owner: "Alice",
			Seasons: []appstats.SeasonRecord{
				{Year: 2025, Wins: 10, Losses: 4, FinalStanding: 1, PointsFor: 150000, PointsAgainst: 130000},
				{Year: 2021, Wins: 8, Losses: 6, FinalStanding: 3, PointsFor: 140000, PointsAgainst: 135000},
			},
		}
		page := appstats.PageData{
			SeasonLeagueKeys: map[int]string{
				2025: "sleeper:3",
				2021: "espn:7",
			},
		}
		if err := OwnerProfile(profile, page).Render(context.Background(), &out); err != nil {
			t.Fatalf("render OwnerProfile: %v", err)
		}
		html := out.String()
		assertContains(t, html, "owner-seasons-table")
		assertContains(t, html, `>Sleeper</span>`)
		assertContains(t, html, `>ESPN</span>`)
	})

	t.Run("Players renders reactive clear link and preserves selected player input", func(t *testing.T) {
		var emptyOut bytes.Buffer
		if err := Players(playersview.PageData{}).Render(context.Background(), &emptyOut); err != nil {
			t.Fatalf("render Players empty: %v", err)
		}
		emptyHTML := emptyOut.String()
		assertContains(t, emptyHTML, `id="players-clear-link"`)
		assertContains(t, emptyHTML, `class="enamel-btn self-end hidden"`)
		if strings.Contains(emptyHTML, `name="player"`) {
			t.Fatalf("empty Players should not emit hidden player input")
		}

		var selectedOut bytes.Buffer
		if err := Players(playersview.PageData{
			Query:       "Chase",
			SelectedKey: "espn:4362628",
		}).Render(context.Background(), &selectedOut); err != nil {
			t.Fatalf("render Players selected: %v", err)
		}
		selectedHTML := selectedOut.String()
		assertContains(t, selectedHTML, `id="players-clear-link"`)
		if strings.Contains(selectedHTML, `class="enamel-btn self-end hidden"`) {
			t.Fatalf("filtered Players clear link should not start hidden")
		}
		assertContains(t, selectedHTML, `<input type="hidden" name="player" value="espn:4362628" data-players-filter="true"`)
	})

	t.Run("SleeperDiagnostics keeps empty notices outside table and unwraps errors", func(t *testing.T) {
		var emptyRunsOut bytes.Buffer
		if err := SleeperDiagnostics(diagnosticsview.SleeperDiagnosticsPage{
			SyncStatus: diagnosticsview.SleeperSyncStatus{HistoryAvailable: true},
		}).Render(context.Background(), &emptyRunsOut); err != nil {
			t.Fatalf("render SleeperDiagnostics empty runs: %v", err)
		}
		emptyHTML := emptyRunsOut.String()
		assertContains(t, emptyHTML, `<div class="enamel-notice mt-4">No Sleeper archive leagues found.</div>`)
		assertContains(t, emptyHTML, `<div class="enamel-notice mt-4">`)
		assertContains(t, emptyHTML, "No background sync runs recorded yet.")
		if strings.Contains(emptyHTML, `colspan="10"`) || strings.Contains(emptyHTML, `colspan="8"`) {
			t.Fatalf("empty SleeperDiagnostics reports and sync runs should render outside tables")
		}
		if strings.Contains(strings.ToLower(emptyHTML), "<form") || strings.Contains(strings.ToLower(emptyHTML), "<button") {
			t.Fatalf("SleeperDiagnostics must stay strictly read-only without forms or buttons")
		}

		var errRunOut bytes.Buffer
		if err := SleeperDiagnostics(diagnosticsview.SleeperDiagnosticsPage{
			SyncStatus: diagnosticsview.SleeperSyncStatus{
				HistoryAvailable: true,
				RecentRuns: []sleeperdb.SleeperSyncRun{
					{Mode: "scheduled", Status: "failed", ErrorMessage: "upstream timeout reading matchups week 17 for league 123456"},
				},
			},
		}).Render(context.Background(), &errRunOut); err != nil {
			t.Fatalf("render SleeperDiagnostics error run: %v", err)
		}
		errHTML := errRunOut.String()
		assertContains(t, errHTML, "upstream timeout reading matchups week 17 for league 123456")
		assertContains(t, errHTML, "whitespace-normal break-words")
		if strings.Contains(errHTML, "max-w-xs truncate") {
			t.Fatalf("SleeperDiagnostics error message cell must not truncate")
		}
	})

	t.Run("Teams includes mobile PA label", func(t *testing.T) {
		var out bytes.Buffer
		if err := TeamsTable(teamsview.PageData{
			Teams: []teamsview.TeamRow{{OwnerLabel: "Alice", TeamLabel: "Alpha", FinalStanding: 1, PointsFor: "1500.00", PointsAgainst: "1300.00"}},
		}).Render(context.Background(), &out); err != nil {
			t.Fatalf("render TeamsTable: %v", err)
		}
		assertContains(t, out.String(), `<span class="standings-mobile-label">PA</span>`)
	})

	t.Run("MatchupWeekTabs configures hx-sync and mobile scroll cue", func(t *testing.T) {
		var out bytes.Buffer
		if err := MatchupWeekTabs(matchupsview.PageData{
			SelectedLeagueKey: "sleeper:3",
			SelectedLeague:    archive.LeagueSummary{Provider: archive.ProviderSleeper, ID: 3, Season: 2025},
			ActiveWeek:        1,
			Weeks:             []matchupsview.WeekTab{{Week: 1}},
		}).Render(context.Background(), &out); err != nil {
			t.Fatalf("render MatchupWeekTabs: %v", err)
		}
		html := out.String()
		assertContains(t, html, `hx-sync="#week-table-container:replace"`)
		assertContains(t, html, `Scroll weeks sideways`)
	})

	t.Run("dual-owner links, profile co-owner label, and stats footnote", func(t *testing.T) {
		var linkOut bytes.Buffer
		if err := OwnerProfileLink("Robert Litts, Nathanael Geraci", "archive-link").Render(context.Background(), &linkOut); err != nil {
			t.Fatalf("render OwnerProfileLink: %v", err)
		}
		linkHTML := linkOut.String()
		assertContains(t, linkHTML, `href="/app/stats/owners/Robert%20Litts"`)
		assertContains(t, linkHTML, `href="/app/stats/owners/Nathanael%20Geraci"`)
		assertContains(t, linkHTML, `<span class="owner-sep"> &amp; </span>`)

		var parenOut bytes.Buffer
		if err := OwnerProfileLinkParen("Alex Carter, Drew Foster", "archive-link-muted").Render(context.Background(), &parenOut); err != nil {
			t.Fatalf("render OwnerProfileLinkParen: %v", err)
		}
		parenHTML := parenOut.String()
		assertContains(t, parenHTML, `href="/app/stats/owners/Alex%20Carter"`)
		assertContains(t, parenHTML, `href="/app/stats/owners/Drew%20Foster"`)
		if strings.Contains(parenHTML, "( ") || strings.Contains(parenHTML, " )") {
			t.Fatalf("OwnerProfileLinkParen should not add stray spaces: %s", parenHTML)
		}

		var profOut bytes.Buffer
		if err := OwnerProfile(appstats.OwnerProfile{
			Owner: "Robert Litts",
			Seasons: []appstats.SeasonRecord{
				{Year: 2019, CoOwners: []string{"Nathanael Geraci"}, Wins: 11, Losses: 2, FinalStanding: 1},
			},
		}, appstats.PageData{}).Render(context.Background(), &profOut); err != nil {
			t.Fatalf("render OwnerProfile co-owner: %v", err)
		}
		profHTML := profOut.String()
		assertContains(t, profHTML, "Co-owned w/")
		assertContains(t, profHTML, `href="/app/stats/owners/Nathanael%20Geraci"`)

		var statsOut bytes.Buffer
		if err := Stats(appstats.PageData{HasCoOwnedSeasons: true}).Render(context.Background(), &statsOut); err != nil {
			t.Fatalf("render Stats co-owned footnote: %v", err)
		}
		assertContains(t, statsOut.String(), "Co-owned seasons credit each co-owner.")
	})
}
