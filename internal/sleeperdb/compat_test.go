package sleeperdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/lib/pq"
)

type stubDBTX struct {
	queries []string
	errFn   func(query string, call int) error
}

func (s *stubDBTX) ExecContext(_ context.Context, query string, _ ...interface{}) (sql.Result, error) {
	s.queries = append(s.queries, query)
	return nil, errors.New("unexpected ExecContext")
}

func (s *stubDBTX) PrepareContext(_ context.Context, query string) (*sql.Stmt, error) {
	s.queries = append(s.queries, query)
	return nil, errors.New("unexpected PrepareContext")
}

func (s *stubDBTX) QueryContext(_ context.Context, query string, _ ...interface{}) (*sql.Rows, error) {
	call := len(s.queries)
	s.queries = append(s.queries, query)
	if s.errFn != nil {
		return nil, s.errFn(query, call)
	}
	return nil, errors.New("unexpected QueryContext")
}

func (s *stubDBTX) QueryRowContext(_ context.Context, query string, _ ...interface{}) *sql.Row {
	s.queries = append(s.queries, query)
	return nil
}

func TestIsUndefinedColumnError(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{name: "pq 42703", err: &pq.Error{Code: "42703"}, want: true},
		{name: "wrapped pq 42703", err: fmt.Errorf("wrap: %w", &pq.Error{Code: "42703"}), want: true},
		{name: "pq 42P01 undefined table", err: &pq.Error{Code: "42P01"}, want: false},
		{name: "pq 42501 insufficient privilege", err: &pq.Error{Code: "42501"}, want: false},
		{name: "sql.ErrNoRows", err: sql.ErrNoRows, want: false},
		{name: "nil", err: nil, want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isUndefinedColumnError(tc.err); got != tc.want {
				t.Fatalf("isUndefinedColumnError(%v) = %t, want %t", tc.err, got, tc.want)
			}
		})
	}
}

func TestCompatQueriesFallbackOnlyOnUndefinedColumn(t *testing.T) {
	ctx := context.Background()
	undefinedColErr := &pq.Error{Code: "42703", Message: "column does not exist"}
	sentinelFallbackErr := errors.New("fallback query reached")
	nonCompatErr := &pq.Error{Code: "42501", Message: "permission denied"}

	methods := []struct {
		name string
		call func(*CompatQueries) error
	}{
		{
			name: "ListLeagueReports",
			call: func(q *CompatQueries) error {
				_, err := q.ListLeagueReports(ctx)
				return err
			},
		},
		{
			name: "ListMatchupsByLeague",
			call: func(q *CompatQueries) error {
				_, err := q.ListMatchupsByLeague(ctx, 1)
				return err
			},
		},
		{
			name: "ListRosterEntriesByLeague",
			call: func(q *CompatQueries) error {
				_, err := q.ListRosterEntriesByLeague(ctx, 1)
				return err
			},
		},
		{
			name: "ListRosterEntriesByLeagueAndWeek",
			call: func(q *CompatQueries) error {
				_, err := q.ListRosterEntriesByLeagueAndWeek(ctx, ListRosterEntriesByLeagueAndWeekParams{LeagueID: 1, Week: 1})
				return err
			},
		},
		{
			name: "ListRosterEntriesByLeagueWeekAndRoster",
			call: func(q *CompatQueries) error {
				_, err := q.ListRosterEntriesByLeagueWeekAndRoster(ctx, ListRosterEntriesByLeagueWeekAndRosterParams{LeagueID: 1, Week: 1, RosterID: 1})
				return err
			},
		},
	}

	for _, m := range methods {
		t.Run(m.name+"/fallback on 42703", func(t *testing.T) {
			stub := &stubDBTX{
				errFn: func(_ string, call int) error {
					if call == 0 {
						return undefinedColErr
					}
					return sentinelFallbackErr
				},
			}
			q := NewCompat(stub)
			err := m.call(q)
			if !errors.Is(err, sentinelFallbackErr) {
				t.Fatalf("err = %v, want %v", err, sentinelFallbackErr)
			}
			if len(stub.queries) != 2 {
				t.Fatalf("queries count = %d, want 2", len(stub.queries))
			}
			fallbackSQL := strings.ToLower(stub.queries[1])
			for _, forbidden := range []string{"r.points", "starters_points", "players_points"} {
				if strings.Contains(fallbackSQL, forbidden) {
					t.Fatalf("fallback SQL for %s still references %q:\n%s", m.name, forbidden, stub.queries[1])
				}
			}
			if m.name == "ListRosterEntriesByLeague" && strings.Contains(fallbackSQL, "points") {
				t.Fatalf("fallback SQL for %s still references points:\n%s", m.name, stub.queries[1])
			}
		})

		t.Run(m.name+"/no fallback on non-42703", func(t *testing.T) {
			stub := &stubDBTX{
				errFn: func(_ string, _ int) error {
					return nonCompatErr
				},
			}
			q := NewCompat(stub)
			err := m.call(q)
			if !errors.Is(err, nonCompatErr) {
				t.Fatalf("err = %v, want %v", err, nonCompatErr)
			}
			if len(stub.queries) != 1 {
				t.Fatalf("queries count = %d, want 1", len(stub.queries))
			}
		})
	}
}
