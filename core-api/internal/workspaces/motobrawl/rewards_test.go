package motobrawl

import (
	"reflect"
	"testing"
)

func TestParseRewardItems(t *testing.T) {
	raw := []interface{}{
		map[string]interface{}{"item_code": "sayain", "qty": float64(2)},
		map[string]interface{}{"item_code": "no_qty_defaults_to_1"},
		map[string]interface{}{"item_code": "zero_qty_defaults_to_1", "qty": float64(0)},
		map[string]interface{}{"qty": float64(5)}, // missing item_code -> dropped
		"not a map", // wrong shape -> dropped
	}
	got := parseRewardItems(raw)
	want := []rewardItemSpec{
		{ItemCode: "sayain", Qty: 2},
		{ItemCode: "no_qty_defaults_to_1", Qty: 1},
		{ItemCode: "zero_qty_defaults_to_1", Qty: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseRewardItems() = %+v, want %+v", got, want)
	}
}

func TestParseRewardItemsNilOrWrongType(t *testing.T) {
	if got := parseRewardItems(nil); len(got) != 0 {
		t.Errorf("parseRewardItems(nil) = %+v, want empty slice", got)
	}
	if got := parseRewardItems("not an array"); len(got) != 0 {
		t.Errorf("parseRewardItems(string) = %+v, want empty slice", got)
	}
}
