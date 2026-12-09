package motobrawl

import (
	"testing"
	"time"
)

func TestPointsForTournamentRank(t *testing.T) {
	cases := []struct{ rank, want int }{
		{1, 15}, {2, 12}, {3, 10}, {4, 8}, {5, 6}, {6, 5}, {7, 4}, {8, 3}, {9, 2}, {10, 1}, {50, 1},
	}
	for _, c := range cases {
		if got := pointsForTournamentRank(c.rank); got != c.want {
			t.Errorf("pointsForTournamentRank(%d) = %d, want %d", c.rank, got, c.want)
		}
	}
}

func TestTournamentStatus(t *testing.T) {
	starts := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	ends := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		now  time.Time
		want string
	}{
		{"before start", starts.Add(-time.Hour), "upcoming"},
		{"middle", starts.Add(24 * time.Hour), "active"},
		{"after end", ends.Add(time.Hour), "finished"},
	}
	for _, c := range cases {
		if got := tournamentStatus(c.now, starts, ends); got != c.want {
			t.Errorf("tournamentStatus(%s) = %q, want %q", c.name, got, c.want)
		}
	}
}
