package motobrawl

import "testing"

func TestGenerateRandomHex(t *testing.T) {
	s, err := generateRandomHex(16)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(s) != 32 {
		t.Fatalf("expected 32 hex chars for 16 bytes, got %d (%q)", len(s), s)
	}
	s2, _ := generateRandomHex(16)
	if s == s2 {
		t.Fatalf("two calls returned the same value, expected randomness: %q", s)
	}
}

func TestSha256Hex(t *testing.T) {
	got := sha256Hex("hello")
	want := "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
	if got != want {
		t.Fatalf("sha256Hex(hello) = %q, want %q", got, want)
	}
	if sha256Hex("") == want {
		t.Fatalf("different inputs must not collide")
	}
}

func TestMinInt(t *testing.T) {
	cases := []struct{ a, b, want int }{
		{1, 2, 1}, {2, 1, 1}, {-5, 3, -5}, {4, 4, 4},
	}
	for _, c := range cases {
		if got := minInt(c.a, c.b); got != c.want {
			t.Errorf("minInt(%d,%d) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestMaxInt(t *testing.T) {
	cases := []struct{ a, b, want int }{
		{1, 2, 2}, {2, 1, 2}, {-5, 3, 3}, {4, 4, 4},
	}
	for _, c := range cases {
		if got := maxInt(c.a, c.b); got != c.want {
			t.Errorf("maxInt(%d,%d) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}
