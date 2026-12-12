package license

import (
	"testing"
	"time"
)

func TestDeriveSigningKeyIsDeterministicAndDomainSeparated(t *testing.T) {
	k1 := deriveSigningKey("same-secret")
	k2 := deriveSigningKey("same-secret")
	if string(k1) != string(k2) {
		t.Error("deriveSigningKey must be deterministic for the same secret")
	}

	k3 := deriveSigningKey("different-secret")
	if string(k1) == string(k3) {
		t.Error("deriveSigningKey must differ for different secrets")
	}
}

func TestSignAndVerifyTokenRoundTrip(t *testing.T) {
	key := deriveSigningKey("test-secret")
	payload := EntitlementToken{
		AppCode:      "kapinotes",
		Identifier:   "user_123",
		DeviceID:     "device_abc",
		PlanCode:     "pro_monthly",
		FeatureFlags: map[string]interface{}{"pro": true},
		IssuedAt:     time.Now().Unix(),
		ExpiresAt:    time.Now().Add(30 * time.Minute).Unix(),
		Nonce:        "deadbeef",
	}

	token, err := signToken(key, payload)
	if err != nil {
		t.Fatalf("signToken() error = %v", err)
	}

	got, err := verifyToken(key, token)
	if err != nil {
		t.Fatalf("verifyToken() error = %v, want valid token", err)
	}
	if got.AppCode != payload.AppCode || got.Identifier != payload.Identifier || got.PlanCode != payload.PlanCode {
		t.Errorf("verifyToken() round-trip mismatch: got %+v, want %+v", got, payload)
	}
}

func TestVerifyTokenRejectsTamperedSignature(t *testing.T) {
	key := deriveSigningKey("test-secret")
	payload := EntitlementToken{AppCode: "kapinotes", Identifier: "user_123", ExpiresAt: time.Now().Add(time.Hour).Unix()}
	token, err := signToken(key, payload)
	if err != nil {
		t.Fatalf("signToken() error = %v", err)
	}

	tampered := token[:len(token)-1] + "0"
	if tampered == token {
		tampered = token[:len(token)-1] + "1"
	}
	if _, err := verifyToken(key, tampered); err != ErrTokenInvalid {
		t.Errorf("verifyToken(tampered) error = %v, want ErrTokenInvalid", err)
	}
}

func TestVerifyTokenRejectsWrongKey(t *testing.T) {
	key := deriveSigningKey("test-secret")
	otherKey := deriveSigningKey("other-secret")
	payload := EntitlementToken{AppCode: "kapinotes", Identifier: "user_123", ExpiresAt: time.Now().Add(time.Hour).Unix()}
	token, err := signToken(key, payload)
	if err != nil {
		t.Fatalf("signToken() error = %v", err)
	}

	if _, err := verifyToken(otherKey, token); err != ErrTokenInvalid {
		t.Errorf("verifyToken() with wrong key error = %v, want ErrTokenInvalid", err)
	}
}

func TestVerifyTokenRejectsExpired(t *testing.T) {
	key := deriveSigningKey("test-secret")
	payload := EntitlementToken{
		AppCode:    "kapinotes",
		Identifier: "user_123",
		IssuedAt:   time.Now().Add(-time.Hour).Unix(),
		ExpiresAt:  time.Now().Add(-time.Minute).Unix(), // already expired
	}
	token, err := signToken(key, payload)
	if err != nil {
		t.Fatalf("signToken() error = %v", err)
	}

	if _, err := verifyToken(key, token); err != ErrTokenInvalid {
		t.Errorf("verifyToken(expired) error = %v, want ErrTokenInvalid", err)
	}
}

func TestVerifyTokenRejectsMalformedInput(t *testing.T) {
	key := deriveSigningKey("test-secret")
	for _, bad := range []string{"", "no-dot-here", "a.b.c", "."} {
		if _, err := verifyToken(key, bad); err != ErrTokenInvalid {
			t.Errorf("verifyToken(%q) error = %v, want ErrTokenInvalid", bad, err)
		}
	}
}

func TestVerifyCacheKeyFormat(t *testing.T) {
	got := verifyCacheKey("kapinotes", "A1B2-C3D4")
	want := "license:verify:kapinotes:A1B2-C3D4"
	if got != want {
		t.Errorf("verifyCacheKey() = %q, want %q", got, want)
	}
}
