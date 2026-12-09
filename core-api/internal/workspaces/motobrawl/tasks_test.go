package motobrawl

import (
	"reflect"
	"testing"
)

func TestParseRewardJSON(t *testing.T) {
	raw := []byte(`{"coins": 200, "items": [{"item_code": "sayain", "qty": 1}]}`)
	got := parseRewardJSON(raw)
	want := rewardSpec{Coins: 200, Items: []rewardItemSpec{{ItemCode: "sayain", Qty: 1}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseRewardJSON() = %+v, want %+v", got, want)
	}
}

func TestParseRewardJSONNoItems(t *testing.T) {
	got := parseRewardJSON([]byte(`{"coins": 100}`))
	if got.Coins != 100 || len(got.Items) != 0 {
		t.Fatalf("parseRewardJSON() = %+v, want coins=100 and no items", got)
	}
}

func TestRewardItemsToJSON(t *testing.T) {
	items := []rewardItemSpec{{ItemCode: "sayain", Qty: 2}, {ItemCode: "m_moped", Qty: 1}}
	got := rewardItemsToJSON(items)
	want := []map[string]interface{}{
		{"item_code": "sayain", "qty": 2},
		{"item_code": "m_moped", "qty": 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("rewardItemsToJSON() = %+v, want %+v", got, want)
	}
}

func TestRewardItemsToJSONEmpty(t *testing.T) {
	got := rewardItemsToJSON(nil)
	if len(got) != 0 {
		t.Fatalf("rewardItemsToJSON(nil) = %+v, want empty slice", got)
	}
}
