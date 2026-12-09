package motobrawl

import (
	"testing"
	"time"
)

func TestEventStatus(t *testing.T) {
	starts := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	ends := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)

	cases := []struct {
		name string
		now  time.Time
		want string
	}{
		{"before start", time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), "upcoming"},
		{"on start", starts, "active"},
		{"middle", time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC), "active"},
		{"on end", ends, "active"},
		{"after end", time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC), "finished"},
	}
	for _, c := range cases {
		if got := eventStatus(c.now, starts, ends); got != c.want {
			t.Errorf("eventStatus(%s) = %q, want %q", c.name, got, c.want)
		}
	}
}
