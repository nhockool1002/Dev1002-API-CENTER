package cryptoutil

import "testing"

// TestRFC3986QueryEscape locks in the fix for a critical bug: signature verification was
// rejecting any query value containing a space because the server encoded space as '+'
// (Go's url.QueryEscape, application/x-www-form-urlencoded convention) while real clients
// sign canonical strings with RFC 3986 / encodeURIComponent encoding (space -> %20).
func TestRFC3986QueryEscape(t *testing.T) {
	cases := []struct{ in, want string }{
		{"THPT", "THPT"},
		{"Tiểu học", "Ti%E1%BB%83u%20h%E1%BB%8Dc"},
		{"a b", "a%20b"},
		{"a+b", "a%2Bb"},
		{"!*'()", "!*'()"},
		{"", ""},
	}
	for _, c := range cases {
		if got := RFC3986QueryEscape(c.in); got != c.want {
			t.Errorf("RFC3986QueryEscape(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
