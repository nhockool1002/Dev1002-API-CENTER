package motobrawl

import "testing"

func TestCalcCoinsEarned(t *testing.T) {
	cases := []struct {
		rank, racers, kos, missionsDone, want int
	}{
		// positionBonus = max(0, racers-rank+1)*50; koBonus = kos*10; missionBonus = missionsDone*100
		{1, 8, 0, 0, 400}, // (8-1+1)*50 = 400
		{8, 8, 0, 0, 50},  // (8-8+1)*50 = 50
		{1, 8, 3, 2, 630}, // 400 + 30 + 200
		{1, 1, 0, 0, 50},  // single racer, still gets the rank-1 bonus
	}
	for _, c := range cases {
		if got := calcCoinsEarned(c.rank, c.racers, c.kos, c.missionsDone); got != c.want {
			t.Errorf("calcCoinsEarned(rank=%d,racers=%d,kos=%d,missions=%d) = %d, want %d",
				c.rank, c.racers, c.kos, c.missionsDone, got, c.want)
		}
	}
}
