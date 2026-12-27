package playersview

import (
	"testing"

	"github.com/Robert-litts/fantasy-football-archive/internal/archive"
)

func TestBuildIndexBridgesESPNAndSleeperAndExcludesNonCanonical(t *testing.T) {
	idx := BuildIndex(BuildInput{
		CanonicalLeague: map[string]bool{
			"espn:1":    true,
			"sleeper:2": true,
		},
		Drafts: []DraftEntry{
			{Provider: archive.ProviderESPN, LeagueID: 1, Season: 2021, TeamID: 10, TeamName: "ESPN Champs", Owner: "Robert Litts", ESPNID: "4362628", PlayerName: "Ja'Marr Chase", Position: "WR", OverallPick: 5, RoundNum: 1, RoundPick: 5},
			{Provider: archive.ProviderSleeper, LeagueID: 2, Season: 2025, TeamID: 1, TeamName: "Sleeper Champs", Owner: "Robert Litts", ESPNID: "4362628", PlayerName: "Ja'Marr Chase", Position: "WR", NFLTeam: "CIN", OverallPick: 3, RoundNum: 1, RoundPick: 3},
			// Duplicate espn_id row on same overall pick must deduplicate.
			{Provider: archive.ProviderSleeper, LeagueID: 2, Season: 2025, TeamID: 1, TeamName: "Sleeper Champs", Owner: "Robert Litts", ESPNID: "4362628", PlayerName: "Ja'Marr Chase", Position: "WR", NFLTeam: "CIN", OverallPick: 3, RoundNum: 1, RoundPick: 3},
			// Non-canonical side league must be excluded.
			{Provider: archive.ProviderSleeper, LeagueID: 99, Season: 2025, TeamID: 1, TeamName: "Side Team", Owner: "Side Guy", ESPNID: "4362628", PlayerName: "Ja'Marr Chase", Position: "WR", OverallPick: 1, RoundNum: 1, RoundPick: 1},
			// Name fallback bridge when one side lacks ESPN ID.
			{Provider: archive.ProviderESPN, LeagueID: 1, Season: 2021, TeamID: 11, TeamName: "Team B", Owner: "Alice", PlayerName: "D.J. Moore", Position: "", OverallPick: 20, RoundNum: 2, RoundPick: 8},
			{Provider: archive.ProviderSleeper, LeagueID: 2, Season: 2025, TeamID: 2, TeamName: "Team B2", Owner: "Alice", ESPNID: "3915416", PlayerName: "DJ Moore", Position: "WR", NFLTeam: "CHI", OverallPick: 18, RoundNum: 2, RoundPick: 6},
			// Same name with conflicting positions must NOT merge.
			{Provider: archive.ProviderESPN, LeagueID: 1, Season: 2021, TeamID: 12, TeamName: "Team C", Owner: "Bob", PlayerName: "Alex Smith", Position: "QB", OverallPick: 50, RoundNum: 5, RoundPick: 2},
			{Provider: archive.ProviderSleeper, LeagueID: 2, Season: 2025, TeamID: 3, TeamName: "Team C2", Owner: "Bob", PlayerName: "Alex Smith", Position: "TE", OverallPick: 60, RoundNum: 6, RoundPick: 4},
		},
		Rosters: []RosterEntry{
			{Provider: archive.ProviderESPN, LeagueID: 1, Season: 2021, TeamID: 10, TeamName: "ESPN Champs", Owner: "Robert Litts", ESPNID: "4362628", PlayerName: "Ja'Marr Chase", Position: "WR", RosterSlot: "WR"},
			{Provider: archive.ProviderSleeper, LeagueID: 2, Season: 2025, TeamID: 1, TeamName: "Sleeper Champs", Owner: "Robert Litts", ESPNID: "4362628", PlayerName: "Ja'Marr Chase", Position: "WR", RosterSlot: "starter"},
		},
		SleeperAvail: true,
	})

	if idx.TotalDraftPicks != 6 {
		t.Fatalf("TotalDraftPicks = %d; want 6 (deduped + excluding non-canonical)", idx.TotalDraftPicks)
	}

	chasePage := idx.Search(FilterOptions{Query: "chase", Position: "WR", SelectedKey: "espn:4362628"})
	if chasePage.TotalMatches != 1 || chasePage.SelectedPlayer == nil {
		t.Fatalf("expected 1 Chase match with selected player, got total=%d sel=%v", chasePage.TotalMatches, chasePage.SelectedPlayer)
	}
	chase := chasePage.SelectedPlayer
	if chase.TimesDrafted != 2 || chase.SeasonsActive != 2 || chase.HighestPick != 3 || chase.AveragePick != 4 {
		t.Fatalf("unexpected Chase stats: %+v", chase)
	}
	if chase.MostFrequentOwner != "Robert Litts" || chase.MostFrequentOwnerCount != 2 {
		t.Fatalf("unexpected Chase owner stats: %s (%d)", chase.MostFrequentOwner, chase.MostFrequentOwnerCount)
	}
	if len(chase.Providers) != 2 || len(chase.Rosters) != 2 {
		t.Fatalf("expected 2 providers and 2 rosters for Chase, got %+v / %+v", chase.Providers, chase.Rosters)
	}

	moorePage := idx.Search(FilterOptions{Query: "dj moore"})
	if moorePage.TotalMatches != 1 || moorePage.Results[0].TimesDrafted != 2 || moorePage.Results[0].ESPNID != "3915416" {
		t.Fatalf("expected D.J. Moore + DJ Moore to bridge cleanly, got %+v", moorePage.Results)
	}

	smithPage := idx.Search(FilterOptions{Query: "alex smith"})
	if smithPage.TotalMatches != 2 {
		t.Fatalf("conflicting-position Alex Smith rows must remain separate; got %d", smithPage.TotalMatches)
	}

	ownerSearch := idx.Search(FilterOptions{Query: "alice", Limit: 10})
	if ownerSearch.TotalMatches != 1 || ownerSearch.Results[0].Name != "DJ Moore" {
		t.Fatalf("expected owner search 'alice' to match DJ Moore, got %+v", ownerSearch.Results)
	}
}
