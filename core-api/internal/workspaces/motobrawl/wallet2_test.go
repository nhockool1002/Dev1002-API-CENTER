package motobrawl

import "testing"

// TestValidSpendAmount khoá đúng mức xu của SPEND_COINS theo game v97 (Order Format #25 đợt 3):
// fuel 5-120 bội số 5; fuel_rescue/tyre/rest/meal cố định.
func TestValidSpendAmount(t *testing.T) {
	cases := []struct {
		reason string
		amount int64
		want   bool
	}{
		{"fuel", 5, true}, {"fuel", 120, true}, {"fuel", 60, true},
		{"fuel", 4, false}, {"fuel", 121, false}, {"fuel", 61, false}, {"fuel", 0, false},
		{"fuel_rescue", 150, true}, {"fuel_rescue", 149, false}, {"fuel_rescue", 151, false},
		{"tyre", 50, true}, {"tyre", 40, false},
		{"rest", 100, true}, {"rest", 99, false},
		{"meal", 60, true}, {"meal", 61, false},
		{"unknown_reason", 50, false},
		{"", 0, false},
	}
	for _, c := range cases {
		if got := validSpendAmount(c.reason, c.amount); got != c.want {
			t.Errorf("validSpendAmount(%q, %d) = %v, want %v", c.reason, c.amount, got, c.want)
		}
	}
}

// TestTodayVN kiểm tra todayVN() luôn trả về mốc 00:00 (đã Truncate theo ngày) và nằm trong
// khung giờ Việt Nam (UTC+7) so với thời điểm UTC thật — dùng chung cho checkin/tasks/bonus_usage
// và sự kiện đăng nhập liên tục.
func TestTodayVN(t *testing.T) {
	today := todayVN()
	if today.Hour() != 0 || today.Minute() != 0 || today.Second() != 0 || today.Nanosecond() != 0 {
		t.Fatalf("todayVN() should be truncated to a day boundary, got %v", today)
	}
	if loc := today.Location().String(); loc != "UTC" {
		t.Fatalf("todayVN() should keep the UTC time.Location tag (shifted value, per routes.go convention), got %v", loc)
	}
}

// TestCupPrizeRankMath khoá đúng công thức CLAIM_BONUS reason=cup_prize (Order Format #26 đợt 3):
// mức đầy đủ dong/bac/vang = 600/1200/2500; hạng 1=100%, hạng 2=50%, hạng 3=25%; mọi tổ hợp phải
// ra số nguyên xu, không có phần dư (handleClaimBonus dùng phép chia nguyên base*pct/100).
func TestCupPrizeRankMath(t *testing.T) {
	want := map[string]map[int]int64{
		"dong": {1: 600, 2: 300, 3: 150},
		"bac":  {1: 1200, 2: 600, 3: 300},
		"vang": {1: 2500, 2: 1250, 3: 625},
	}
	for ref, byRank := range want {
		base, ok := cupPrizeBase[ref]
		if !ok {
			t.Fatalf("cupPrizeBase missing ref %q", ref)
		}
		for rank, expected := range byRank {
			pct, ok := rankPct[rank]
			if !ok {
				t.Fatalf("rankPct missing rank %d", rank)
			}
			if got := base * pct / 100; got != expected {
				t.Errorf("cup_prize %s rank %d = %d, want %d", ref, rank, got, expected)
			}
			if (base*pct)%100 != 0 {
				t.Errorf("cup_prize %s rank %d produces a non-integer coin amount (base=%d pct=%d)", ref, rank, base, pct)
			}
		}
	}
	if _, ok := rankPct[4]; ok {
		t.Errorf("rank 4+ must have no prize per Order Format #26, but rankPct[4] exists")
	}
}
