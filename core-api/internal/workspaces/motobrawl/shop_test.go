package motobrawl

import "testing"

func TestStockToJSON(t *testing.T) {
	if got := stockToJSON(nil); got != nil {
		t.Errorf("stockToJSON(nil) = %v, want nil (unlimited stock)", got)
	}
	v := 5
	if got := stockToJSON(&v); got != 5 {
		t.Errorf("stockToJSON(&5) = %v, want 5", got)
	}
}

func TestNextUpgradePrice(t *testing.T) {
	it := &itemRow{itemCode: "m_moped", maxLevel: 3, levelPrices: []int64{1000, 2000, 3000}}

	if got := nextUpgradePrice(it, 0); got != int64(1000) {
		t.Errorf("nextUpgradePrice(level 0) = %v, want 1000 (price to reach level 1)", got)
	}
	if got := nextUpgradePrice(it, 2); got != int64(3000) {
		t.Errorf("nextUpgradePrice(level 2) = %v, want 3000 (price to reach max level)", got)
	}
	if got := nextUpgradePrice(it, 3); got != nil {
		t.Errorf("nextUpgradePrice(level == maxLevel) = %v, want nil (already maxed out)", got)
	}

	short := &itemRow{itemCode: "no_table_entry", maxLevel: 5, levelPrices: []int64{100}}
	if got := nextUpgradePrice(short, 1); got != nil {
		t.Errorf("nextUpgradePrice(level beyond levelPrices) = %v, want nil", got)
	}
}
