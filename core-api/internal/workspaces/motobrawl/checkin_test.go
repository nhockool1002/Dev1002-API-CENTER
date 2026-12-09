package motobrawl

import "testing"

func TestCheckinDayIndex(t *testing.T) {
	cases := []struct {
		streak, want int
	}{
		{1, 1}, {2, 2}, {7, 7}, {8, 1}, {9, 2}, {14, 7}, {15, 1},
	}
	for _, c := range cases {
		if got := checkinDayIndex(c.streak); got != c.want {
			t.Errorf("checkinDayIndex(%d) = %d, want %d", c.streak, got, c.want)
		}
	}
}
