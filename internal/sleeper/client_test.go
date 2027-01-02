package sleeper

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNewClientDefaults(t *testing.T) {
	c := NewClient("  ", 0)
	if c.baseURL != DefaultBaseURL {
		t.Fatalf("baseURL = %q, want %q", c.baseURL, DefaultBaseURL)
	}
	if c.httpClient.Timeout != DefaultTimeout {
		t.Fatalf("timeout = %v, want %v", c.httpClient.Timeout, DefaultTimeout)
	}

	c2 := NewClient("https://example.test/v1///", 5*time.Second)
	if c2.baseURL != "https://example.test/v1" {
		t.Fatalf("baseURL = %q, want %q", c2.baseURL, "https://example.test/v1")
	}
	if c2.httpClient.Timeout != 5*time.Second {
		t.Fatalf("timeout = %v, want 5s", c2.httpClient.Timeout)
	}
}

func TestFlexibleStringUnmarshal(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  FlexibleString
	}{
		{"null", `null`, FlexibleString{}},
		{"empty string", `""`, FlexibleString{}},
		{"string", `"12345"`, FlexibleString{Value: "12345", Valid: true}},
		{"number", `9876`, FlexibleString{Value: "9876", Valid: true}},
		{"unexpected object", `{}`, FlexibleString{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got FlexibleString
			if err := json.Unmarshal([]byte(tc.input), &got); err != nil {
				t.Fatalf("unmarshal %s: %v", tc.input, err)
			}
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestFlexibleIntUnmarshal(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  FlexibleInt
	}{
		{"null", `null`, FlexibleInt{}},
		{"empty string", `""`, FlexibleInt{}},
		{"int", `27`, FlexibleInt{Value: 27, Valid: true}},
		{"float", `12.0`, FlexibleInt{Value: 12, Valid: true}},
		{"numeric string", `"42"`, FlexibleInt{Value: 42, Valid: true}},
		{"non-numeric string", `"abc"`, FlexibleInt{}},
		{"unexpected bool", `true`, FlexibleInt{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got FlexibleInt
			if err := json.Unmarshal([]byte(tc.input), &got); err != nil {
				t.Fatalf("unmarshal %s: %v", tc.input, err)
			}
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestBracketTeamRefRoundTrip(t *testing.T) {
	t.Run("roster id", func(t *testing.T) {
		var ref BracketTeamRef
		if err := json.Unmarshal([]byte(`3`), &ref); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if ref.RosterID == nil || *ref.RosterID != 3 {
			t.Fatalf("RosterID = %v, want 3", ref.RosterID)
		}
		out, err := json.Marshal(ref)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		if string(out) != "3" {
			t.Fatalf("marshal = %s, want 3", out)
		}
	})

	t.Run("winner source", func(t *testing.T) {
		var ref BracketTeamRef
		if err := json.Unmarshal([]byte(`{"w":2}`), &ref); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if ref.RosterID != nil || ref.Source.WinnerOf == nil || *ref.Source.WinnerOf != 2 {
			t.Fatalf("got %+v, want winner of 2", ref)
		}
		out, err := json.Marshal(ref)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		if string(out) != `{"w":2,"l":null}` {
			t.Fatalf("marshal = %s, want {\"w\":2,\"l\":null}", out)
		}
	})

	t.Run("loser source", func(t *testing.T) {
		var ref BracketTeamRef
		if err := json.Unmarshal([]byte(`{"l":1}`), &ref); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if ref.RosterID != nil || ref.Source.LoserOf == nil || *ref.Source.LoserOf != 1 {
			t.Fatalf("got %+v, want loser of 1", ref)
		}
		out, err := json.Marshal(ref)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		if string(out) != `{"w":null,"l":1}` {
			t.Fatalf("marshal = %s, want {\"w\":null,\"l\":1}", out)
		}
	})

	t.Run("null", func(t *testing.T) {
		var ref BracketTeamRef
		if err := json.Unmarshal([]byte(`null`), &ref); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		out, err := json.Marshal(ref)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		if string(out) != "null" {
			t.Fatalf("marshal = %s, want null", out)
		}
	})
}

func TestClientEndpoints(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/user/u1/leagues/nfl/2025":
			_, _ = w.Write([]byte(`[{"league_id":"l1","season":"2025","name":"Main","total_rosters":4}]`))
		case "/league/l1":
			_, _ = w.Write([]byte(`{"league_id":"l1","season":"2025","name":"Main"}`))
		case "/league/l1/users":
			_, _ = w.Write([]byte(`[{"user_id":"u1","username":"alice","display_name":"Alice"}]`))
		case "/league/l1/rosters":
			_, _ = w.Write([]byte(`[{"roster_id":1,"owner_id":"u1","settings":{"wins":10,"losses":4,"fpts":1234,"fpts_decimal":56}}]`))
		case "/league/l1/drafts":
			_, _ = w.Write([]byte(`[{"draft_id":"d1","league_id":"l1","status":"complete"}]`))
		case "/draft/d1/picks":
			_, _ = w.Write([]byte(`[{"player_id":"p1","roster_id":1,"picked_by":"u1","round":1,"draft_slot":1,"pick_no":1,"is_keeper":true}]`))
		case "/league/l1/matchups/1":
			_, _ = w.Write([]byte(`[{"roster_id":1,"matchup_id":1,"points":101.25,"starters":["p1"],"starters_points":[24.5],"players":["p1","p2","p3","p4"],"players_points":{"p1":24.5,"p2":0.0,"p3":-1.5,"p4":null}}]`))
		case "/league/l1/winners_bracket":
			_, _ = w.Write([]byte(`[{"r":1,"m":1,"t1":1,"t2":{"w":2},"w":1,"l":2,"p":1}]`))
		case "/league/l1/losers_bracket":
			_, _ = w.Write([]byte(`[{"r":1,"m":1,"t1":3,"t2":4,"w":3,"l":4,"p":3}]`))
		case "/players/nfl":
			_, _ = w.Write([]byte(`{"p1":{"player_id":"p1","espn_id":4040715,"first_name":"Test","last_name":"Player","age":"26"}}`))
		case "/state/nfl":
			_, _ = w.Write([]byte(`{"season":"2026","season_type":"regular","week":12,"display_week":"12"}`))
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := NewClient(srv.URL, 5*time.Second)
	ctx := context.Background()

	leagues, err := client.GetUserLeagues(ctx, "u1", "nfl", 2025)
	if err != nil || len(leagues) != 1 || leagues[0].LeagueID != "l1" {
		t.Fatalf("GetUserLeagues = (%+v, %v)", leagues, err)
	}
	league, err := client.GetLeague(ctx, "l1")
	if err != nil || league.Name != "Main" {
		t.Fatalf("GetLeague = (%+v, %v)", league, err)
	}
	users, err := client.GetLeagueUsers(ctx, "l1")
	if err != nil || len(users) != 1 || users[0].Username != "alice" {
		t.Fatalf("GetLeagueUsers = (%+v, %v)", users, err)
	}
	rosters, err := client.GetLeagueRosters(ctx, "l1")
	if err != nil || len(rosters) != 1 || rosters[0].Settings.Wins != 10 {
		t.Fatalf("GetLeagueRosters = (%+v, %v)", rosters, err)
	}
	drafts, err := client.GetLeagueDrafts(ctx, "l1")
	if err != nil || len(drafts) != 1 || drafts[0].DraftID != "d1" {
		t.Fatalf("GetLeagueDrafts = (%+v, %v)", drafts, err)
	}
	picks, err := client.GetDraftPicks(ctx, "d1")
	if err != nil || len(picks) != 1 || picks[0].RosterID.Value != "1" {
		t.Fatalf("GetDraftPicks = (%+v, %v)", picks, err)
	}
	matchups, err := client.GetLeagueMatchups(ctx, "l1", 1)
	if err != nil || len(matchups) != 1 || matchups[0].MatchupID.Value != 1 {
		t.Fatalf("GetLeagueMatchups = (%+v, %v)", matchups, err)
	}
	if len(matchups[0].StartersPoints) != 1 || matchups[0].StartersPoints[0] == nil || *matchups[0].StartersPoints[0] != 24.5 {
		t.Fatalf("StartersPoints = %+v, want [24.5]", matchups[0].StartersPoints)
	}
	pp := matchups[0].PlayersPoints
	if len(pp) != 4 || pp["p1"] == nil || *pp["p1"] != 24.5 || pp["p2"] == nil || *pp["p2"] != 0.0 || pp["p3"] == nil || *pp["p3"] != -1.5 {
		t.Fatalf("PlayersPoints = %+v, want p1=24.5 p2=0.0 p3=-1.5 p4=nil", pp)
	}
	if val, ok := pp["p4"]; !ok || val != nil {
		t.Fatalf("PlayersPoints[p4] = (%v, ok=%t), want (nil, true)", val, ok)
	}
	winners, err := client.GetLeagueWinnersBracket(ctx, "l1")
	if err != nil || len(winners) != 1 || winners[0].Team2.Source.WinnerOf == nil || *winners[0].Team2.Source.WinnerOf != 2 {
		t.Fatalf("GetLeagueWinnersBracket = (%+v, %v)", winners, err)
	}
	losers, err := client.GetLeagueLosersBracket(ctx, "l1")
	if err != nil || len(losers) != 1 || losers[0].Placement == nil || *losers[0].Placement != 3 {
		t.Fatalf("GetLeagueLosersBracket = (%+v, %v)", losers, err)
	}
	players, err := client.GetPlayers(ctx, "nfl")
	if err != nil || players["p1"].ESPNID.Value != "4040715" || players["p1"].Age.Value != 26 {
		t.Fatalf("GetPlayers = (%+v, %v)", players, err)
	}
	state, err := client.GetState(ctx, "nfl")
	if err != nil || state["season"] != "2026" {
		t.Fatalf("GetState = (%+v, %v)", state, err)
	}
	sportState, err := client.GetSportState(ctx, "nfl")
	if err != nil || sportState.Season != "2026" || sportState.SeasonType != "regular" || !sportState.Week.Valid || sportState.Week.Value != 12 || !sportState.DisplayWeek.Valid || sportState.DisplayWeek.Value != 12 {
		t.Fatalf("GetSportState = (%+v, %v)", sportState, err)
	}

	if _, err := client.GetLeague(ctx, "missing"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("expected 404 error for missing league, got %v", err)
	}
}
