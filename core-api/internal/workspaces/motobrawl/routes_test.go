package motobrawl

import "testing"

func TestStringField(t *testing.T) {
	body := map[string]interface{}{"reason": "fuel", "amount": float64(10)}
	if got := stringField(body, "reason"); got != "fuel" {
		t.Errorf("stringField(reason) = %q, want fuel", got)
	}
	if got := stringField(body, "amount"); got != "" {
		t.Errorf("stringField on a non-string value should return \"\", got %q", got)
	}
	if got := stringField(body, "missing"); got != "" {
		t.Errorf("stringField on a missing key should return \"\", got %q", got)
	}
}

func TestNumberField(t *testing.T) {
	body := map[string]interface{}{"amount": float64(42), "reason": "fuel"}
	if n, ok := numberField(body, "amount"); !ok || n != 42 {
		t.Errorf("numberField(amount) = (%v,%v), want (42,true)", n, ok)
	}
	if _, ok := numberField(body, "reason"); ok {
		t.Errorf("numberField on a non-number value should return ok=false")
	}
	if _, ok := numberField(body, "missing"); ok {
		t.Errorf("numberField on a missing key should return ok=false")
	}
}

func TestIntFieldDefault(t *testing.T) {
	body := map[string]interface{}{"limit": float64(7)}
	if got := intFieldDefault(body, "limit", 30); got != 7 {
		t.Errorf("intFieldDefault(limit, default=30) = %d, want 7", got)
	}
	if got := intFieldDefault(body, "missing", 30); got != 30 {
		t.Errorf("intFieldDefault(missing, default=30) = %d, want 30", got)
	}
}

func TestNullableString(t *testing.T) {
	if got := nullableString(""); got != nil {
		t.Errorf("nullableString(\"\") = %v, want nil", got)
	}
	if got := nullableString("x"); got != "x" {
		t.Errorf("nullableString(x) = %v, want \"x\"", got)
	}
}

func TestUsernameRegex(t *testing.T) {
	valid := []string{"abc", "User_123", "twenty_characters_ok"}
	for _, u := range valid {
		if !usernameRegex.MatchString(u) {
			t.Errorf("usernameRegex should accept %q", u)
		}
	}
	invalid := []string{"ab", "has space", "has-dash", "toolong_toolong_toolong_toolong", "tên_việt"}
	for _, u := range invalid {
		if usernameRegex.MatchString(u) {
			t.Errorf("usernameRegex should reject %q", u)
		}
	}
}

func TestEmailRegex(t *testing.T) {
	valid := []string{"a@b.com", "first.last@example.co"}
	for _, e := range valid {
		if !emailRegex.MatchString(e) {
			t.Errorf("emailRegex should accept %q", e)
		}
	}
	invalid := []string{"not-an-email", "a@b", "@b.com", "a b@c.com"}
	for _, e := range invalid {
		if emailRegex.MatchString(e) {
			t.Errorf("emailRegex should reject %q", e)
		}
	}
}
