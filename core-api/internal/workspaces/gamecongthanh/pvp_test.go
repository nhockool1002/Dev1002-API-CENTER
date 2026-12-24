package gamecongthanh

import (
	"testing"

	"dev1002-api-center/core-api/internal/workspaces/gamecongthanh/battlesim"
)

// TestSquadPower khoá công thức squadPower (= squadPower của src/game/pvp.ts): 10 lính cấp 1
// (militia, hp 30 attack 4) -> round(10*(30+4*5))/10 = round(500/10) = 50.
func TestSquadPower(t *testing.T) {
	got := squadPower([]battlesim.Squad{{Unit: "militia", Level: 1, Count: 10}})
	if got != 50 {
		t.Errorf("squadPower(10 militia lv1) = %d, want 50", got)
	}
	if squadPower(nil) != 0 {
		t.Errorf("squadPower(nil) phải bằng 0")
	}
}

// TestPvpLootCapsByCarry khoá 2 nhánh của pvpLoot: lấy đủ 1/5 kho khi lính sống sót mang nổi,
// và bị giảm đều khi không mang nổi — đúng 2 test case của pvp.test.ts (repo FE).
func TestPvpLootCapsByCarry(t *testing.T) {
	got := pvpLoot(pvpStores{Gold: 1000, Food: 500, Wood: 0, Stone: 0}, 100)
	want := pvpStores{Gold: 200, Food: 100, Wood: 0, Stone: 0}
	if got != want {
		t.Errorf("pvpLoot (đủ sức mang) = %+v, want %+v", got, want)
	}

	few := pvpLoot(pvpStores{Gold: 1000, Food: 1000, Wood: 1000, Stone: 1000}, 2)
	total := few.Gold + few.Food + few.Wood + few.Stone
	if max := int64(2 * pvpCarryPerSoldier); total > max {
		t.Errorf("pvpLoot (ít lính) tổng %d vượt sức mang %d", total, max)
	}

	if zero := pvpLoot(pvpStores{}, 100); zero != (pvpStores{}) {
		t.Errorf("pvpLoot(kho rỗng) = %+v, want rỗng", zero)
	}
}

// TestTrophyChangeBounds khoá: thắng kẻ hạng cao hơn được nhiều cúp hơn, và luôn trong [5,40].
func TestTrophyChangeBounds(t *testing.T) {
	if low, high := trophyChange(100, 500).Win, trophyChange(500, 100).Win; low <= high {
		t.Errorf("thắng kẻ hạng cao hơn phải được NHIỀU cúp hơn: thắng(100,500).win=%d, thắng(500,100).win=%d", low, high)
	}
	if got := trophyChange(0, 99999).Win; got != pvpTrophyWinMax {
		t.Errorf("trophyChange(0,99999).Win = %d, want winMax=%d", got, int64(pvpTrophyWinMax))
	}
	if got := trophyChange(99999, 0).Win; got != pvpTrophyWinMin {
		t.Errorf("trophyChange(99999,0).Win = %d, want winMin=%d", got, int64(pvpTrophyWinMin))
	}
	if got := trophyChange(100, 100).Loss; got != pvpTrophyLoss {
		t.Errorf("Loss luôn là hằng số: got %d, want %d", got, int64(pvpTrophyLoss))
	}
}

// TestResolvePvpAttackerOverwhelms: 40 giáo binh cấp cao đánh 1 dân binh sau tường yếu -> người
// đánh thắng chắc chắn, cúp đi đúng trophyChange(100,0), có loot (vì thắng).
func TestResolvePvpAttackerOverwhelms(t *testing.T) {
	input := pvpInput(
		[]battlesim.Squad{{Unit: "spearman", Level: 3, Count: 40}},
		2, // barracks level 2 -> ram=true
		pvpDefence{WallLevel: 1, GateHP: 100, Army: []battlesim.Squad{{Unit: "militia", Level: 1, Count: 1}}, Stores: pvpStores{Gold: 1000, Food: 500, Wood: 500, Stone: 500}, ExposedCivilians: 0},
		42,
	)
	outcome := resolvePvp(input, pvpStores{Gold: 1000, Food: 500, Wood: 500, Stone: 500}, 100, 0)
	if !outcome.Won {
		t.Fatalf("40 giáo binh cấp 3 phải thắng 1 dân binh: winner=%s", outcome.Result.Winner)
	}
	wantTrophies := trophyChange(100, 0)
	if outcome.Trophies != wantTrophies {
		t.Errorf("Trophies = %+v, want %+v", outcome.Trophies, wantTrophies)
	}
	if outcome.Loot == (pvpStores{}) {
		t.Errorf("thắng trận phải có chiến lợi phẩm")
	}
	if attackerTrophyDelta(outcome) != wantTrophies.Win {
		t.Errorf("attackerTrophyDelta(thắng) = %d, want %d", attackerTrophyDelta(outcome), wantTrophies.Win)
	}
	if defenderTrophyDelta(outcome) != -wantTrophies.Loss {
		t.Errorf("defenderTrophyDelta(thua) = %d, want %d", defenderTrophyDelta(outcome), -wantTrophies.Loss)
	}
}

// TestResolvePvpDefenderHolds: không mang quân đi (Attackers rỗng) -> người thủ luôn thắng,
// không có loot, người đánh mất trophies.Loss còn người thủ được trophies.Win.
func TestResolvePvpDefenderHolds(t *testing.T) {
	input := pvpInput(nil, 0, pvpDefence{WallLevel: 4, GateHP: 1000, Army: []battlesim.Squad{{Unit: "spearman", Level: 3, Count: 20}}, Stores: pvpStores{Gold: 100}, ExposedCivilians: 0}, 1)
	outcome := resolvePvp(input, pvpStores{Gold: 100}, 0, 0)
	if outcome.Won {
		t.Fatalf("không mang quân nào thì không thể thắng")
	}
	if outcome.Loot != (pvpStores{}) {
		t.Errorf("thua trận không được có chiến lợi phẩm, got %+v", outcome.Loot)
	}
	if attackerTrophyDelta(outcome) != -outcome.Trophies.Loss {
		t.Errorf("attackerTrophyDelta(thua) = %d, want %d", attackerTrophyDelta(outcome), -outcome.Trophies.Loss)
	}
	if defenderTrophyDelta(outcome) != outcome.Trophies.Win {
		t.Errorf("defenderTrophyDelta(thắng) = %d, want %d", defenderTrophyDelta(outcome), outcome.Trophies.Win)
	}
}

// TestAttackBlockerChecks khoá các điều kiện chặn đánh (mirror attackBlocker, pvp.ts).
func TestAttackBlockerChecks(t *testing.T) {
	if !attackerHasExpedition(map[string]interface{}{"expedition": map[string]interface{}{"campId": "x"}}) {
		t.Errorf("expedition khác nil phải coi là đang xuất chinh")
	}
	if attackerHasExpedition(map[string]interface{}{"expedition": nil}) {
		t.Errorf("expedition=nil không phải đang xuất chinh")
	}
	if !attackerUnderRaid(map[string]interface{}{"raid": map[string]interface{}{"active": map[string]interface{}{"level": float64(1)}}}) {
		t.Errorf("raid.active khác nil phải coi là đang bị tấn công")
	}
	if attackerUnderRaid(map[string]interface{}{"raid": map[string]interface{}{"active": nil}}) {
		t.Errorf("raid.active=nil không phải đang bị tấn công")
	}
}

// TestSquadsFromBodyValidation: chỉ nhận mã binh chủng có thật + số nguyên >= 0.
func TestSquadsFromBodyValidation(t *testing.T) {
	if _, ok := squadsFromBody(map[string]interface{}{"militia": float64(5), "archer": float64(0)}); !ok {
		t.Errorf("squads hợp lệ phải được chấp nhận")
	}
	if _, ok := squadsFromBody(map[string]interface{}{"unicorn": float64(1)}); ok {
		t.Errorf("mã binh chủng không tồn tại phải bị từ chối")
	}
	if _, ok := squadsFromBody(map[string]interface{}{"militia": float64(-1)}); ok {
		t.Errorf("số âm phải bị từ chối")
	}
	if _, ok := squadsFromBody(map[string]interface{}{"militia": float64(1.5)}); ok {
		t.Errorf("số không nguyên phải bị từ chối")
	}
}

// TestExceedsScoutAndAttackRateLimit khoá đúng 2 ngưỡng của pvp.json (10 do thám/giờ, 6 trận/giờ).
func TestExceedsScoutAndAttackRateLimit(t *testing.T) {
	if exceedsScoutRateLimit(9) || !exceedsScoutRateLimit(10) {
		t.Errorf("ngưỡng do thám phải đúng 10/giờ")
	}
	if exceedsAttackRateLimit(5) || !exceedsAttackRateLimit(6) {
		t.Errorf("ngưỡng tấn công phải đúng 6/giờ")
	}
}

// TestApplyLootGainNeverDecreasesAndRespectsCap: cộng chiến lợi phẩm không bao giờ làm tài
// nguyên giảm, và không vượt sức chứa — đúng applyAttack (pvp.ts).
func TestApplyLootGainNeverDecreasesAndRespectsCap(t *testing.T) {
	state := map[string]interface{}{
		"treasury":  float64(100),
		"resources": map[string]interface{}{"food": float64(490), "wood": float64(10), "stone": float64(10)},
		"buildings": []interface{}{},
	}
	applyLootGain(state, pvpStores{Gold: 50, Food: 200, Wood: 5, Stone: 5})
	resources := state["resources"].(map[string]interface{})
	if state["treasury"] != float64(150) {
		t.Errorf("treasury = %v, want 150", state["treasury"])
	}
	// food cap mặc định (không storehouse) = 500 -> 490+200 vượt, phải kẹp ở 500.
	if resources["food"] != float64(500) {
		t.Errorf("food phải kẹp ở cap 500, got %v", resources["food"])
	}
	if resources["wood"] != float64(15) {
		t.Errorf("wood = %v, want 15", resources["wood"])
	}
}

// TestAnticheatViolationCatchesDevMenuStyleJump: cú nhảy kiểu DEV_ACTIONS "gold" (+9999 ngay
// lập tức) phải bị bắt khi mục C bật; cùng khoảng thời gian nhưng tăng hợp lý thì không.
func TestAnticheatViolationCatchesDevMenuStyleJump(t *testing.T) {
	oldState := map[string]interface{}{
		"treasury": float64(100), "tutorialStep": float64(1), "stats": map[string]interface{}{},
		"resources": map[string]interface{}{"food": float64(100), "wood": float64(100), "stone": float64(100)},
		"buildings": []interface{}{}, "wall": map[string]interface{}{"level": float64(1)}, "land": float64(0),
		"army": map[string]interface{}{"units": map[string]interface{}{}, "levels": map[string]interface{}{}},
	}
	cheatState := map[string]interface{}{
		"treasury": float64(100 + 9999), "tutorialStep": float64(1), "stats": map[string]interface{}{},
		"resources": map[string]interface{}{"food": float64(100), "wood": float64(100), "stone": float64(100)},
		"buildings": []interface{}{}, "wall": map[string]interface{}{"level": float64(1)}, "land": float64(0),
		"army": map[string]interface{}{"units": map[string]interface{}{}, "levels": map[string]interface{}{}},
	}
	if msg := anticheatViolation(oldState, cheatState, 60000, 0); msg == "" {
		t.Errorf("tăng 9999 vàng trong 1 phút, không trận đánh nào, phải bị coi là không hợp lệ")
	}

	fairState := map[string]interface{}{
		"treasury": float64(105), "tutorialStep": float64(1), "stats": map[string]interface{}{},
		"resources": map[string]interface{}{"food": float64(100), "wood": float64(100), "stone": float64(100)},
		"buildings": []interface{}{}, "wall": map[string]interface{}{"level": float64(1)}, "land": float64(0),
		"army": map[string]interface{}{"units": map[string]interface{}{}, "levels": map[string]interface{}{}},
	}
	if msg := anticheatViolation(oldState, fairState, 60000, 0); msg != "" {
		t.Errorf("tăng 5 vàng trong 1 phút (trong mức thu thuế tối đa) không nên bị chặn: %s", msg)
	}
}

// TestAnticheatViolationCatchesRegressingStats: tutorialStep/stats giảm phải bị chặn.
func TestAnticheatViolationCatchesRegressingStats(t *testing.T) {
	base := func(tutorialStep float64, stats map[string]interface{}) map[string]interface{} {
		return map[string]interface{}{
			"treasury": float64(0), "tutorialStep": tutorialStep, "stats": stats,
			"resources": map[string]interface{}{"food": float64(0), "wood": float64(0), "stone": float64(0)},
			"buildings": []interface{}{}, "wall": map[string]interface{}{"level": float64(1)}, "land": float64(0),
			"army": map[string]interface{}{"units": map[string]interface{}{}, "levels": map[string]interface{}{}},
		}
	}
	old := base(5, map[string]interface{}{"train": float64(10)})
	if msg := anticheatViolation(old, base(4, map[string]interface{}{"train": float64(10)}), 0, 0); msg == "" {
		t.Errorf("tutorialStep giảm phải bị chặn")
	}
	if msg := anticheatViolation(old, base(5, map[string]interface{}{"train": float64(9)}), 0, 0); msg == "" {
		t.Errorf("stats giảm phải bị chặn")
	}
	if msg := anticheatViolation(old, base(6, map[string]interface{}{"train": float64(11)}), 0, 0); msg != "" {
		t.Errorf("tăng hợp lệ không nên bị chặn: %s", msg)
	}
}
