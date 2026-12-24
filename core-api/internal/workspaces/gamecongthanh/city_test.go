package gamecongthanh

import "testing"

// TestIsSupportedStateVersion khoá đúng PUT_CITY phải từ chối mọi state.version khác 3
// (GameState hiện tại của FE repo, src/game/state.ts) — kể cả thiếu field hoặc sai kiểu.
func TestIsSupportedStateVersion(t *testing.T) {
	cases := []struct {
		name  string
		state map[string]interface{}
		want  bool
	}{
		{"version 3 is supported", map[string]interface{}{"version": float64(3)}, true},
		{"version 2 is rejected", map[string]interface{}{"version": float64(2)}, false},
		{"version 4 is rejected", map[string]interface{}{"version": float64(4)}, false},
		{"missing version is rejected", map[string]interface{}{}, false},
		{"string version is rejected", map[string]interface{}{"version": "3"}, false},
	}
	for _, c := range cases {
		if got := isSupportedStateVersion(c.state); got != c.want {
			t.Errorf("%s: isSupportedStateVersion(%v) = %v, want %v", c.name, c.state, got, c.want)
		}
	}
}

// TestApplyServerTruthOverwritesClientValues khoá đúng quy tắc server-authoritative: kimNgan/
// shieldUntil/createdAt/trophies/grants PHẢI luôn bị ghi đè, bất kể client gửi gì lên trong
// state. shieldUntil/trophies (batch 2, PvP) là cột riêng trên cities — caller (GET_CITY/
// PUT_CITY/ATTACK_PLAYER) tự gán vào truth trước khi gọi applyServerTruth, xem city.go.
func TestApplyServerTruthOverwritesClientValues(t *testing.T) {
	state := map[string]interface{}{
		"kimNgan":        float64(999999), // client cố gắng tự gán kim ngân
		"shieldUntil":    float64(0),
		"createdAt":      float64(0),
		"trophies":       float64(999999), // client cố gắng tự gán cúp
		"grants":         []interface{}{"fake_grant_id"},
		"identityLocked": false,
	}
	truth := &cityTruth{
		kimNgan:         42,
		createdAtMs:     1000,
		claimedGrantIDs: []string{"real-grant-1"},
		trophies:        7,
		shieldUntilMs:   1000 + newbieShieldMs,
	}
	applyServerTruth(state, truth)

	if state["kimNgan"] != int64(42) {
		t.Errorf("kimNgan not overwritten by server truth: got %v, want 42", state["kimNgan"])
	}
	if state["createdAt"] != int64(1000) {
		t.Errorf("createdAt not overwritten: got %v, want 1000", state["createdAt"])
	}
	wantShield := int64(1000 + newbieShieldMs)
	if state["shieldUntil"] != wantShield {
		t.Errorf("shieldUntil not set from truth.shieldUntilMs: got %v, want %v", state["shieldUntil"], wantShield)
	}
	if state["trophies"] != int64(7) {
		t.Errorf("trophies not overwritten by server truth: got %v, want 7", state["trophies"])
	}
	grants, ok := state["grants"].([]string)
	if !ok || len(grants) != 1 || grants[0] != "real-grant-1" {
		t.Errorf("grants not overwritten with server's claimed grant ids: got %v", state["grants"])
	}
}

// TestApplyServerTruthColoursOnlyWhenIdentitySet: colours/identityLocked chỉ bị ghi đè khi đã
// có identities (SET_IDENTITY từng được gọi) — chưa có thì giữ nguyên giá trị client gửi, vì
// chưa có "sự thật" nào từ máy chủ để áp đặt (xem city.go applyServerTruth doc comment).
func TestApplyServerTruthColoursOnlyWhenIdentitySet(t *testing.T) {
	clientColours := map[string]interface{}{"emblem": "sun", "flag": "crimson", "uniform": "crimson"}
	state := map[string]interface{}{"colours": clientColours, "identityLocked": false}
	truth := &cityTruth{hasIdentity: false}
	applyServerTruth(state, truth)
	if state["colours"] == nil || state["colours"].(map[string]interface{})["emblem"] != "sun" {
		t.Errorf("colours should be left untouched when no identities row exists, got %v", state["colours"])
	}

	state2 := map[string]interface{}{"colours": clientColours, "identityLocked": false}
	truth2 := &cityTruth{hasIdentity: true, emblem: "moon", flag: "azure", uniform: "jade", identityLocked: true}
	applyServerTruth(state2, truth2)
	got, ok := state2["colours"].(map[string]interface{})
	if !ok || got["emblem"] != "moon" || got["flag"] != "azure" || got["uniform"] != "jade" {
		t.Errorf("colours should be overwritten with server identity once set, got %v", state2["colours"])
	}
	if state2["identityLocked"] != true {
		t.Errorf("identityLocked should be overwritten with server truth, got %v", state2["identityLocked"])
	}
}
