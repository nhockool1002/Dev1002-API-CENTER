package gamecongthanh

import "testing"

// TestPurchaseTotalAndAfford khoá đúng công thức atomic của BUY_PREMIUM_ITEM: total = price *
// quantity, và canAfford so sánh đúng chiều (balance >= total, không phải total >= balance).
func TestPurchaseTotalAndAfford(t *testing.T) {
	cases := []struct {
		price, quantity, balance int64
		wantTotal                int64
		wantAfford               bool
	}{
		{50, 1, 50, 50, true},
		{50, 2, 99, 100, false},
		{50, 2, 100, 100, true},
		{0, 10, 0, 0, true},
	}
	for _, c := range cases {
		total := purchaseTotal(c.price, int(c.quantity))
		if total != c.wantTotal {
			t.Errorf("purchaseTotal(%d, %d) = %d, want %d", c.price, c.quantity, total, c.wantTotal)
		}
		if got := canAfford(c.balance, total); got != c.wantAfford {
			t.Errorf("canAfford(%d, %d) = %v, want %v", c.balance, total, got, c.wantAfford)
		}
	}
}
