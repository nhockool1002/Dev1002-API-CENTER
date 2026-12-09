package motobrawl

import (
	"testing"
	"time"
)

func TestPeriodForTaskType(t *testing.T) {
	// 2026-12-08 is a Tuesday in ISO week 50 of 2026.
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)

	if got := periodForTaskType("daily", now); got != "2026-12-08" {
		t.Errorf("periodForTaskType(daily) = %q, want 2026-12-08", got)
	}
	if got := periodForTaskType("weekly", now); got != "2026-W50" {
		t.Errorf("periodForTaskType(weekly) = %q, want 2026-W50", got)
	}
	if got := periodForTaskType("achievement", now); got != "all" {
		t.Errorf("periodForTaskType(achievement) = %q, want all", got)
	}
	if got := periodForTaskType("anything_else", now); got != "all" {
		t.Errorf("periodForTaskType(unknown type) = %q, want all (default)", got)
	}
}
