package gamecongthanh

import "testing"

// TestCanClaimGrant khoá đúng CLAIM_GRANT idempotency: chỉ grant "pending" mới nhận được —
// gọi lại 1 grant đã "claimed" (kể cả đồng thời) phải bị từ chối, không được cộng xu lần 2.
func TestCanClaimGrant(t *testing.T) {
	cases := []struct {
		status string
		want   bool
	}{
		{"pending", true},
		{"claimed", false},
		{"", false},
		{"unknown", false},
	}
	for _, c := range cases {
		if got := canClaimGrant(c.status); got != c.want {
			t.Errorf("canClaimGrant(%q) = %v, want %v", c.status, got, c.want)
		}
	}
}
