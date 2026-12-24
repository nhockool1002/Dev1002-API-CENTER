package gamecongthanh

import (
	"encoding/json"
	"testing"

	"dev1002-api-center/core-api/internal/workspaces/gamecongthanh/battlesim"
)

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

// TestJudgeBattle: máy chủ chấp nhận đúng kết quả mô phỏng, bác kết quả bịa và input hỏng.
func TestJudgeBattle(t *testing.T) {
	in := battlesim.Input{Seed: 7, Defenders: []battlesim.Squad{{Unit: "militia", Level: 1, Count: 4}}, Attackers: []battlesim.Squad{{Unit: "militia", Level: 1, Count: 5}}, GateHP: 300, Cover: 0.5, Ladders: 1}
	raw, _ := json.Marshal(in)
	truth := battlesim.Simulate(in)

	v, err := judgeBattle(raw, truth.Winner, truth.Ticks)
	if err != nil || !v.accepted || v.serverWinner != truth.Winner || v.serverTicks != truth.Ticks {
		t.Fatalf("kết quả thật phải được chấp nhận: %+v, err=%v", v, err)
	}
	liar := "attacker"
	if truth.Winner == "attacker" {
		liar = "defender"
	}
	if v, _ := judgeBattle(raw, liar, truth.Ticks); v.accepted {
		t.Fatal("khai sai người thắng phải bị bác")
	}
	if v, _ := judgeBattle(raw, truth.Winner, truth.Ticks+1); v.accepted {
		t.Fatal("khai sai số nhịp phải bị bác")
	}
	if _, err := judgeBattle([]byte(`{"seed":1,"attackers":[{"unit":"dragon","level":1,"count":1}]}`), "attacker", 5); err == nil {
		t.Fatal("binh chủng lạ phải bị từ chối")
	}
	if _, err := judgeBattle([]byte(`{"seed":1,"attackers":[{"unit":"militia","level":1,"count":100000}]}`), "attacker", 5); err == nil {
		t.Fatal("input quá lớn phải bị từ chối")
	}
}
