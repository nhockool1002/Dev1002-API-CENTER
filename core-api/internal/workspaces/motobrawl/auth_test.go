package motobrawl

import (
	"testing"
	"time"
)

func TestUserRecordToJSON(t *testing.T) {
	createdAt := time.Date(2026, 12, 5, 8, 0, 0, 0, time.UTC)
	u := userRecord{id: "u1", username: "racer99", email: "r@example.com", displayName: "Racer", createdAt: createdAt}
	got := u.toJSON()
	want := map[string]interface{}{
		"id": "u1", "username": "racer99", "email": "r@example.com",
		"display_name": "Racer", "created_at": createdAt,
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("toJSON()[%q] = %v, want %v", k, got[k], v)
		}
	}
}

func TestGenerateNumericCode(t *testing.T) {
	code, err := generateNumericCode(6)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(code) != 6 {
		t.Fatalf("expected 6 digits, got %d (%q)", len(code), code)
	}
	for _, r := range code {
		if r < '0' || r > '9' {
			t.Fatalf("generateNumericCode must be all digits, got %q", code)
		}
	}
}
