package gamecongthanh

import "testing"

// TestExceedsBattleRateLimit khoá đúng ngưỡng 30 trận/giờ/người chơi (Order Format #13).
func TestExceedsBattleRateLimit(t *testing.T) {
	cases := []struct {
		count int
		want  bool
	}{
		{0, false},
		{29, false},
		{30, true},
		{31, true},
	}
	for _, c := range cases {
		if got := exceedsBattleRateLimit(c.count); got != c.want {
			t.Errorf("exceedsBattleRateLimit(%d) = %v, want %v", c.count, got, c.want)
		}
	}
}
