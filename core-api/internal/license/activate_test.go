package license

import (
	"strings"
	"testing"
	"time"
)

func TestCanActivateKeyStatus(t *testing.T) {
	cases := map[string]bool{
		KeyStatusUnused:  true,
		KeyStatusActive:  true,
		KeyStatusRevoked: false,
		KeyStatusExpired: false,
		"bogus":          false,
	}
	for status, want := range cases {
		if got := canActivateKeyStatus(status); got != want {
			t.Errorf("canActivateKeyStatus(%q) = %v, want %v", status, got, want)
		}
	}
}

func TestIsKeyExpired(t *testing.T) {
	now := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)

	if isKeyExpired(nil, now) {
		t.Error("nil expiresAt (no expiry) must never be expired")
	}

	past := now.Add(-time.Minute)
	if !isKeyExpired(&past, now) {
		t.Error("expiresAt in the past must be expired")
	}

	future := now.Add(time.Minute)
	if isKeyExpired(&future, now) {
		t.Error("expiresAt in the future must not be expired")
	}

	// Boundary: expires_at exactly == now is NOT yet expired (After is strict).
	if isKeyExpired(&now, now) {
		t.Error("expiresAt == now must not be considered expired yet")
	}
}

func TestComputeKeyExpiry(t *testing.T) {
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	if got := computeKeyExpiry(nil, from); got != nil {
		t.Errorf("computeKeyExpiry(nil, ...) = %v, want nil (unlimited)", got)
	}

	days := 30
	got := computeKeyExpiry(&days, from)
	if got == nil {
		t.Fatal("computeKeyExpiry(30, ...) = nil, want a time")
	}
	want := from.AddDate(0, 0, 30)
	if !got.Equal(want) {
		t.Errorf("computeKeyExpiry(30, %v) = %v, want %v", from, got, want)
	}
}

func TestGenerateKeyCode(t *testing.T) {
	code, err := GenerateKeyCode()
	if err != nil {
		t.Fatalf("GenerateKeyCode() error = %v", err)
	}
	groups := strings.Split(code, "-")
	if len(groups) != 4 {
		t.Fatalf("GenerateKeyCode() = %q, want 4 groups separated by '-'", code)
	}
	for _, g := range groups {
		if len(g) != 4 {
			t.Errorf("GenerateKeyCode() group %q has length %d, want 4", g, len(g))
		}
	}

	code2, err := GenerateKeyCode()
	if err != nil {
		t.Fatalf("GenerateKeyCode() error = %v", err)
	}
	if code == code2 {
		t.Error("GenerateKeyCode() produced the same code twice in a row (expected random)")
	}
}
