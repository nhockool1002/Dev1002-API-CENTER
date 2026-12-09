package motobrawl

import (
	"testing"
	"time"
)

// TestLoginStreakResetsAt: today (mốc ngày VN, nhãn UTC từ todayVN()) + 17h = 00:00 giờ VN của
// ngày kế tiếp tính bằng UTC thật (VN = UTC+7) — đúng ví dụ trong Order Format #56
// ("2026-12-08T17:00:00Z" cho ngày yêu cầu 08/12/2026).
func TestLoginStreakResetsAt(t *testing.T) {
	today := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	want := time.Date(2026, 12, 8, 17, 0, 0, 0, time.UTC)
	if got := loginStreakResetsAt(today); !got.Equal(want) {
		t.Fatalf("loginStreakResetsAt(%v) = %v, want %v", today, got, want)
	}
}
