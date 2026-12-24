// Package gamecongthanh (pvp.go) — batch 2 (PvP): LIST_RIVALS, SCOUT_PLAYER, ATTACK_PLAYER,
// GET_RANKING. Máy chủ là trọng tài: ATTACK_PLAYER tự dựng BattleInput từ hai thành nó đang giữ
// (không tin input/kết quả từ client như SUBMIT_BATTLE), tự chạy battlesim.Simulate, rồi tự sửa
// CẢ HAI thành trong một transaction. Công thức loot/cúp/kiểm tra điều kiện đánh khớp từng bước
// với src/game/pvp.ts của repo FE (squadPower, defenceOf, attackBlocker, pvpInput, pvpLoot,
// trophyChange, resolvePvp, applyAttack) — số liệu ở src/data/pvp.json.
package gamecongthanh

import (
	cryptorand "crypto/rand"
	"encoding/binary"
	"encoding/json"
	"math"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
	"dev1002-api-center/core-api/internal/workspaces/gamecongthanh/battlesim"
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "LIST_RIVALS", HTTPMethod: "GET", RoutePath: "/world/players",
		Description: "Tối đa 8 người chơi khác có lực lượng (power) gần với người gọi nhất, để do thám/tấn công.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{"players": []interface{}{
			map[string]interface{}{"id": "uuid", "name": "Lý Thường", "cityName": "Thành Thăng Long", "level": 2, "power": 259, "trophies": 320,
				"colours": map[string]interface{}{"emblem": "sun", "flag": "crimson", "uniform": "azure"}, "shieldUntil": 0},
		}},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-24", Note: "Khởi tạo (batch 2 PvP)."}},
		Handler:   handleListRivals,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "SCOUT_PLAYER", HTTPMethod: "POST", RoutePath: "/world/scout",
		Description: "Do thám một thành trước khi đánh: quân giữ thành, tường, cổng và kho — dữ liệu thật máy chủ đang lưu của mục tiêu.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "target_id", In: "body", Type: "string", Required: true},
		},
		SuccessSample: map[string]interface{}{
			"rival": map[string]interface{}{"id": "uuid", "name": "Lý Thường", "cityName": "Thành Thăng Long", "level": 2, "power": 259, "trophies": 320,
				"colours": map[string]interface{}{"emblem": "sun", "flag": "crimson", "uniform": "azure"}, "shieldUntil": 0},
			"wallLevel": 2, "gateHp": 520,
			"army":             []interface{}{map[string]interface{}{"unit": "militia", "level": 1, "count": 8}},
			"stores":           map[string]interface{}{"gold": 900, "food": 300, "wood": 200, "stone": 150},
			"exposedCivilians": 0,
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "CITADEL_PVP_TARGET_NOT_FOUND", HTTPStatus: 404, Message: "Không tìm thấy thành này."},
			{Code: "CITADEL_PVP_SCOUT_RATE_LIMIT", HTTPStatus: 429, Message: "Do thám quá nhiều, vui lòng thử lại sau."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-24", Note: "Khởi tạo (batch 2 PvP)."}},
		Handler:   handleScoutPlayer,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "ATTACK_PLAYER", HTTPMethod: "POST", RoutePath: "/world/attack",
		Description: "Mang quân công thành người khác. Máy chủ TỰ dựng trận từ hai thành nó đang giữ, tự mô phỏng rồi tự sửa cả hai thành.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "target_id", In: "body", Type: "string", Required: true},
			{Name: "squads", In: "body", Type: "object", Required: true},
		},
		SuccessSample: map[string]interface{}{
			"input":       map[string]interface{}{"seed": 123456, "defenders": []interface{}{}, "attackers": []interface{}{}, "gateHp": 520, "cover": 0.42, "ram": true, "ladders": 2, "exposedCivilians": 0},
			"winner":      "attacker",
			"ticks":       87,
			"loot":        map[string]interface{}{"gold": 180, "food": 60, "wood": 40, "stone": 30},
			"trophies":    22,
			"rival_level": 2,
			"report":      map[string]interface{}{"id": "uuid", "at": 1798088400000, "role": "attack", "rivalName": "Lý Thường", "won": true, "lost": map[string]interface{}{"spearman": 3}, "enemyKilled": 12, "enemyTotal": 18, "loot": map[string]interface{}{"gold": 180, "food": 60, "wood": 40, "stone": 30}, "trophies": 22},
			"city":        map[string]interface{}{"version": 3, "revision": 44, "state": map[string]interface{}{}},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "CITADEL_PVP_TARGET_NOT_FOUND", HTTPStatus: 404, Message: "Không tìm thấy thành này."},
			{Code: "CITADEL_PVP_TARGET_SHIELDED", HTTPStatus: 409, Message: "Thành này đang có khiên."},
			{Code: "CITADEL_PVP_COOLDOWN", HTTPStatus: 409, Message: "Vừa đánh thành này, chờ thêm."},
			{Code: "CITADEL_PVP_ATTACKER_EXPEDITION", HTTPStatus: 409, Message: "Quân đang xuất chinh."},
			{Code: "CITADEL_PVP_ATTACKER_UNDER_RAID", HTTPStatus: 409, Message: "Thành đang bị tấn công."},
			{Code: "CITADEL_PVP_NO_TROOPS_SELECTED", HTTPStatus: 422, Message: "Chọn ít nhất một lính."},
			{Code: "CITADEL_PVP_INSUFFICIENT_TROOPS", HTTPStatus: 422, Message: "Không đủ quân."},
			{Code: "CITADEL_PVP_TOO_MANY_TROOPS", HTTPStatus: 422, Message: "Chọn tối đa 600 quân."},
			{Code: "CITADEL_PVP_RATE_LIMIT", HTTPStatus: 429, Message: "Xuất quân quá nhanh, vui lòng thử lại sau."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-24", Note: "Khởi tạo (batch 2 PvP)."}},
		Handler:   handleAttackPlayer,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_RANKING", HTTPMethod: "GET", RoutePath: "/ranking",
		Description: "Bảng xếp hạng theo cúp, hạng của người gọi, và các trận PvP gần đây của người gọi (cả đi đánh lẫn bị đánh).",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{
			"top":     []interface{}{map[string]interface{}{"rank": 1, "id": "uuid", "name": "Quang Trung", "cityName": "Thành Phú Xuân", "level": 3, "trophies": 615, "me": false}},
			"me":      map[string]interface{}{"rank": 9, "id": "uuid", "name": "Kang", "cityName": "Thành mới", "level": 1, "trophies": 0, "me": true},
			"reports": []interface{}{map[string]interface{}{"id": "uuid", "at": 1798088400000, "role": "defence", "rivalName": "Lý Thường", "won": false, "lost": map[string]interface{}{"militia": 4}, "enemyKilled": 6, "enemyTotal": 20, "loot": map[string]interface{}{"gold": 90, "food": 30, "wood": 0, "stone": 0}, "trophies": -10}},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-24", Note: "Khởi tạo (batch 2 PvP)."}},
		Handler:   handleGetRanking,
	})
}

// ------------------------------------------------------------------------------------------
// Đọc state JSONB thuần (không DB) — mirror các hàm thuần của src/game/{state,army,pvp}.ts.
// ------------------------------------------------------------------------------------------

func asFloat(v interface{}) float64 {
	f, _ := v.(float64)
	return f
}

func getMap(v interface{}) map[string]interface{} {
	m, _ := v.(map[string]interface{})
	return m
}

func getSlice(v interface{}) []interface{} {
	s, _ := v.([]interface{})
	return s
}

// armySquads: binh chủng đang ở nhà (army.units > 0), kèm cấp luyện (army.levels, mặc định 1).
func armySquads(state map[string]interface{}) []battlesim.Squad {
	army := getMap(state["army"])
	units := getMap(army["units"])
	levels := getMap(army["levels"])
	var out []battlesim.Squad
	for _, u := range unitIDs {
		count := int(asFloat(units[u]))
		if count <= 0 {
			continue
		}
		level := int(asFloat(levels[u]))
		if level < 1 {
			level = 1
		}
		out = append(out, battlesim.Squad{Unit: u, Level: level, Count: count})
	}
	return out
}

func roundHalfUp(x float64) int64 { return int64(math.Floor(x + 0.5)) }

// squadPower: thước đo sức mạnh thô của một đội quân — đúng công thức squadPower (src/game/pvp.ts).
func squadPower(squads []battlesim.Squad) int64 {
	var sum float64
	for _, q := range squads {
		hp, attack, ok := battlesim.UnitStats(q.Unit, q.Level)
		if !ok {
			continue
		}
		sum += float64(q.Count) * (hp + attack*5)
	}
	return roundHalfUp(sum / 10)
}

func cityPower(state map[string]interface{}) int64 { return squadPower(armySquads(state)) }

func population(state map[string]interface{}) int {
	jobs := getMap(state["jobs"])
	total := 0
	for _, v := range jobs {
		total += int(asFloat(v))
	}
	total += int(asFloat(state["idle"]))
	return total
}

// buildingsOfType: công trình đã xây xong (fresh=false) của một loại — mirror hàm ready() ẩn
// trong state.ts.
func buildingsOfType(state map[string]interface{}, btype string) []map[string]interface{} {
	var out []map[string]interface{}
	for _, item := range getSlice(state["buildings"]) {
		b := getMap(item)
		if b == nil {
			continue
		}
		t, _ := b["type"].(string)
		fresh, _ := b["fresh"].(bool)
		if t == btype && !fresh {
			out = append(out, b)
		}
	}
	return out
}

func buildingLevel(state map[string]interface{}, btype string) int {
	list := buildingsOfType(state, btype)
	if len(list) == 0 {
		return 0
	}
	return int(asFloat(list[0]["level"]))
}

func barracksLevel(state map[string]interface{}) int { return buildingLevel(state, "barracks") }

func housingCapacity(state map[string]interface{}) int {
	total := 0
	for _, b := range buildingsOfType(state, "house") {
		level := int(asFloat(b["level"]))
		if level >= 1 && level <= len(houseCapacityByLevel) {
			total += houseCapacityByLevel[level-1]
		}
	}
	return total
}

func capMultiplier(state map[string]interface{}) int {
	stores := buildingsOfType(state, "storehouse")
	if len(stores) == 0 {
		return 1
	}
	level := int(asFloat(stores[0]["level"]))
	if level >= 1 && level <= len(storehouseCapMultiplierByLevel) {
		return storehouseCapMultiplierByLevel[level-1]
	}
	return 1
}

func resourceCap(state map[string]interface{}, id string) int64 {
	return resourceBaseCap[id] * int64(capMultiplier(state))
}

func exposedCivilians(state map[string]interface{}) int {
	n := population(state) - housingCapacity(state)
	if n < 0 {
		return 0
	}
	return n
}

func wallCover(level int) float64 {
	if level < 1 {
		level = 1
	}
	if level > len(wallCoverByLevel) {
		level = len(wallCoverByLevel)
	}
	return wallCoverByLevel[level-1]
}

type pvpStores struct{ Gold, Food, Wood, Stone int64 }

func storesOf(state map[string]interface{}) pvpStores {
	resources := getMap(state["resources"])
	return pvpStores{
		Gold:  int64(math.Floor(asFloat(state["treasury"]))),
		Food:  int64(math.Floor(asFloat(resources["food"]))),
		Wood:  int64(math.Floor(asFloat(resources["wood"]))),
		Stone: int64(math.Floor(asFloat(resources["stone"]))),
	}
}

// defence: những gì một người do thám thấy được của một thành — mirror defenceOf (pvp.ts).
type pvpDefence struct {
	WallLevel        int
	GateHP           float64
	Army             []battlesim.Squad
	Stores           pvpStores
	ExposedCivilians int
}

func defenceOf(state map[string]interface{}) pvpDefence {
	return pvpDefence{
		WallLevel:        int(asFloat(getMap(state["wall"])["level"])),
		GateHP:           asFloat(state["gateHp"]),
		Army:             armySquads(state),
		Stores:           storesOf(state),
		ExposedCivilians: exposedCivilians(state),
	}
}

// --- Kiểm tra điều kiện đánh (mirror attackBlocker, pvp.ts) ---

func attackerHasExpedition(state map[string]interface{}) bool {
	exp, has := state["expedition"]
	return has && exp != nil
}

func attackerUnderRaid(state map[string]interface{}) bool {
	raid := getMap(state["raid"])
	active, has := raid["active"]
	return has && active != nil
}

// squadsFromBody: chuyển "squads" (map đơn vị -> số lượng) từ body thành map[unit]int, chỉ nhận
// mã binh chủng hợp lệ và số nguyên >= 0; ok=false khi dữ liệu không hợp lệ.
func squadsFromBody(raw map[string]interface{}) (map[string]int, bool) {
	out := map[string]int{}
	for unit, v := range raw {
		if _, known := battlesim.UnitKind(unit); !known {
			return nil, false
		}
		n, isNum := v.(float64)
		if !isNum || n < 0 || n != math.Trunc(n) {
			return nil, false
		}
		out[unit] = int(n)
	}
	return out, true
}

// picksToSquads: gắn cấp luyện hiện tại của người đánh vào từng mã binh chủng được chọn.
func picksToSquads(attackerState map[string]interface{}, picks map[string]int) []battlesim.Squad {
	army := getMap(attackerState["army"])
	levels := getMap(army["levels"])
	var out []battlesim.Squad
	for _, u := range unitIDs {
		n := picks[u]
		if n <= 0 {
			continue
		}
		level := int(asFloat(levels[u]))
		if level < 1 {
			level = 1
		}
		out = append(out, battlesim.Squad{Unit: u, Level: level, Count: n})
	}
	return out
}

func pvpInput(attackers []battlesim.Squad, attackerBarracks int, defence pvpDefence, seed float64) battlesim.Input {
	infantry := 0
	for _, q := range attackers {
		if kind, _ := battlesim.UnitKind(q.Unit); kind == "infantry" {
			infantry += q.Count
		}
	}
	ladders := infantry / 6
	if ladders > 3 {
		ladders = 3
	}
	if ladders < 1 {
		ladders = 1
	}
	return battlesim.Input{
		Seed: seed, Defenders: defence.Army, Attackers: attackers, GateHP: defence.GateHP,
		Cover: wallCover(defence.WallLevel), Ram: attackerBarracks >= 2, Ladders: ladders,
		ExposedCivilians: defence.ExposedCivilians,
	}
}

// pvpLoot: 1/5 kho của người thua, nhưng không quá sức mang của lính sống sót — đúng công thức
// pvpLoot (pvp.ts).
func pvpLoot(stores pvpStores, survivors int) pvpStores {
	want := pvpStores{
		Gold:  int64(math.Floor(float64(stores.Gold) * pvpLootShare)),
		Food:  int64(math.Floor(float64(stores.Food) * pvpLootShare)),
		Wood:  int64(math.Floor(float64(stores.Wood) * pvpLootShare)),
		Stone: int64(math.Floor(float64(stores.Stone) * pvpLootShare)),
	}
	total := want.Gold + want.Food + want.Wood + want.Stone
	carry := int64(survivors) * pvpCarryPerSoldier
	k := 1.0
	if total > carry {
		k = float64(carry) / float64(total)
	}
	return pvpStores{
		Gold:  int64(math.Floor(float64(want.Gold) * k)),
		Food:  int64(math.Floor(float64(want.Food) * k)),
		Wood:  int64(math.Floor(float64(want.Wood) * k)),
		Stone: int64(math.Floor(float64(want.Stone) * k)),
	}
}

type pvpTrophyChange struct{ Win, Loss int64 }

// trophyChange: thắng ai cao hạng hơn được nhiều cúp hơn, trong giới hạn cố định — đúng công
// thức trophyChange (pvp.ts).
func trophyChange(winnerTrophies, loserTrophies int64) pvpTrophyChange {
	raw := float64(pvpTrophyWinBase) + float64(loserTrophies-winnerTrophies)/float64(pvpTrophyGapDivisor)
	win := roundHalfUp(raw)
	if win < pvpTrophyWinMin {
		win = pvpTrophyWinMin
	}
	if win > pvpTrophyWinMax {
		win = pvpTrophyWinMax
	}
	return pvpTrophyChange{Win: win, Loss: pvpTrophyLoss}
}

// pvpOutcome: toàn bộ hệ quả của một trận, chưa áp dụng vào state nào — mirror PvpOutcome/
// resolvePvp (pvp.ts).
type pvpOutcome struct {
	Result          battlesim.Result
	Won             bool
	AttackerLost    map[string]int
	DefenderLost    map[string]int
	DefendersTotal  int
	DefendersKilled int
	Survivors       int
	Loot            pvpStores
	Trophies        pvpTrophyChange
}

func resolvePvp(input battlesim.Input, defenderStores pvpStores, attackerTrophies, defenderTrophies int64) pvpOutcome {
	result := battlesim.Simulate(input)
	won := result.Winner == "attacker"
	attackerLost := map[string]int{}
	defenderLost := map[string]int{}
	survivors, defendersTotal, defendersKilled := 0, 0, 0
	for _, u := range result.Units {
		if u.Side == "attacker" {
			if !u.Alive {
				attackerLost[u.Unit]++
			} else if !battlesim.IsEngine(u.Kind) {
				survivors++
			}
		} else {
			defendersTotal++
			if !u.Alive {
				defendersKilled++
				defenderLost[u.Unit]++
			}
		}
	}
	var trophies pvpTrophyChange
	if won {
		trophies = trophyChange(attackerTrophies, defenderTrophies)
	} else {
		trophies = trophyChange(defenderTrophies, attackerTrophies)
	}
	loot := pvpStores{}
	if won {
		loot = pvpLoot(defenderStores, survivors)
	}
	return pvpOutcome{
		Result: result, Won: won, AttackerLost: attackerLost, DefenderLost: defenderLost,
		DefendersTotal: defendersTotal, DefendersKilled: defendersKilled, Survivors: survivors,
		Loot: loot, Trophies: trophies,
	}
}

// attackerTrophyDelta/defenderTrophyDelta: cúp thay đổi của mỗi bên (âm = mất) — người thắng
// trong outcome.Trophies luôn là bên thắng trận, bất kể đó là người đánh hay người giữ thành.
func attackerTrophyDelta(o pvpOutcome) int64 {
	if o.Won {
		return o.Trophies.Win
	}
	return -o.Trophies.Loss
}

func defenderTrophyDelta(o pvpOutcome) int64 {
	if o.Won {
		return -o.Trophies.Loss
	}
	return o.Trophies.Win
}

func applyUnitLosses(state map[string]interface{}, lost map[string]int) {
	army := getMap(state["army"])
	units := getMap(army["units"])
	if units == nil {
		return
	}
	for unit, n := range lost {
		cur := int(asFloat(units[unit])) - n
		if cur < 0 {
			cur = 0
		}
		units[unit] = float64(cur)
	}
}

func lootAmount(loot pvpStores, id string) int64 {
	switch id {
	case "gold":
		return loot.Gold
	case "food":
		return loot.Food
	case "wood":
		return loot.Wood
	case "stone":
		return loot.Stone
	}
	return 0
}

// applyLootGain: cộng chiến lợi phẩm vào kho người thắng — đúng công thức applyAttack (pvp.ts):
// không bao giờ giảm (max(hiện tại, ...)), không vượt sức chứa.
func applyLootGain(state map[string]interface{}, loot pvpStores) {
	state["treasury"] = asFloat(state["treasury"]) + float64(loot.Gold)
	resources := getMap(state["resources"])
	for _, id := range []string{"food", "wood", "stone"} {
		cur := asFloat(resources[id])
		cap := float64(resourceCap(state, id))
		resources[id] = math.Max(cur, math.Min(cap, cur+float64(lootAmount(loot, id))))
	}
}

// applyLootLoss: trừ đúng phần bị lấy khỏi kho người thua (không âm).
func applyLootLoss(state map[string]interface{}, loot pvpStores) {
	treasury := asFloat(state["treasury"]) - float64(loot.Gold)
	if treasury < 0 {
		treasury = 0
	}
	state["treasury"] = treasury
	resources := getMap(state["resources"])
	for _, id := range []string{"food", "wood", "stone"} {
		cur := asFloat(resources[id]) - float64(lootAmount(loot, id))
		if cur < 0 {
			cur = 0
		}
		resources[id] = cur
	}
}

func bumpCounter(state map[string]interface{}, counter string) {
	daily := getMap(state["daily"])
	if daily != nil {
		counters := getMap(daily["counters"])
		if counters == nil {
			counters = map[string]interface{}{}
			daily["counters"] = counters
		}
		counters[counter] = asFloat(counters[counter]) + 1
	}
	stats := getMap(state["stats"])
	if stats == nil {
		stats = map[string]interface{}{}
		state["stats"] = stats
	}
	stats[counter] = asFloat(stats[counter]) + 1
}

// exceedsScoutRateLimit/exceedsAttackRateLimit: tách hàm thuần để unit test ngưỡng không cần DB
// (bộ đếm thật lấy từ COUNT(*) trong 1 giờ gần nhất — cùng kiểu với exceedsBattleRateLimit).
func exceedsScoutRateLimit(countLastHour int) bool  { return countLastHour >= pvpScoutsPerHour }
func exceedsAttackRateLimit(countLastHour int) bool { return countLastHour >= pvpAttacksPerHour }

func randomBattleSeed() float64 {
	buf := make([]byte, 4)
	if _, err := cryptorand.Read(buf); err != nil {
		return float64(time.Now().UnixNano() % (1 << 31))
	}
	return float64(binary.BigEndian.Uint32(buf) % (1 << 31))
}

// ------------------------------------------------------------------------------------------
// Handlers
// ------------------------------------------------------------------------------------------

// rivalView: hình dạng "Rival" trả về cho LIST_RIVALS/SCOUT_PLAYER — field name giữ nguyên như
// mẫu (name/cityName/level/power/trophies/colours/shieldUntil) vì game đọc thẳng.
func rivalView(userID, name, cityName string, state map[string]interface{}, power, trophies, shieldUntilMs int64, emblem, flag, uniform string) map[string]interface{} {
	return map[string]interface{}{
		"id": userID, "name": name, "cityName": cityName, "level": buildingLevel(state, "leader_hall"),
		"power": power, "trophies": trophies,
		"colours":     map[string]interface{}{"emblem": emblem, "flag": flag, "uniform": uniform},
		"shieldUntil": shieldUntilMs,
	}
}

func handleListRivals(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)

	var myPower int64
	_ = tx.QueryRow(c.Context(), `SELECT power FROM cities WHERE user_id = $1`, userID).Scan(&myPower)

	rows, err := tx.Query(c.Context(), `
		SELECT c.user_id, u.display_name, c.state, c.power, c.trophies, c.shield_until_ms,
		       COALESCE(i.emblem, ''), COALESCE(i.flag, ''), COALESCE(i.uniform, '')
		FROM cities c
		JOIN users u ON u.id = c.user_id
		LEFT JOIN identities i ON i.user_id = c.user_id
		WHERE c.user_id != $1
		ORDER BY ABS(c.power - $2)
		LIMIT $3`, userID, myPower, pvpRivalsShown)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	players := []map[string]interface{}{}
	for rows.Next() {
		var rivalID, displayName, emblem, flag, uniform string
		var stateRaw []byte
		var power, trophies, shieldUntilMs int64
		if err := rows.Scan(&rivalID, &displayName, &stateRaw, &power, &trophies, &shieldUntilMs, &emblem, &flag, &uniform); err != nil {
			return nil, apperrors.ErrInternal
		}
		var state map[string]interface{}
		if err := json.Unmarshal(stateRaw, &state); err != nil {
			return nil, apperrors.ErrInternal
		}
		cityName, _ := state["cityName"].(string)
		players = append(players, rivalView(rivalID, displayName, cityName, state, power, trophies, shieldUntilMs, emblem, flag, uniform))
	}
	return map[string]interface{}{"players": players}, nil
}

func handleScoutPlayer(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	targetID := stringField(body, "target_id")

	var countLastHour int
	if err := tx.QueryRow(c.Context(),
		`SELECT COUNT(*) FROM pvp_scout_log WHERE user_id = $1 AND created_at > NOW() - INTERVAL '1 hour'`,
		userID).Scan(&countLastHour); err != nil {
		return nil, apperrors.ErrInternal
	}
	if exceedsScoutRateLimit(countLastHour) {
		return nil, apperrors.New(429, "CITADEL_PVP_SCOUT_RATE_LIMIT", "Do thám quá nhiều, vui lòng thử lại sau.")
	}

	var displayName string
	var stateRaw []byte
	var power, trophies, shieldUntilMs int64
	var emblem, flag, uniform string
	err := tx.QueryRow(c.Context(), `
		SELECT u.display_name, c.state, c.power, c.trophies, c.shield_until_ms,
		       COALESCE(i.emblem, ''), COALESCE(i.flag, ''), COALESCE(i.uniform, '')
		FROM cities c
		JOIN users u ON u.id = c.user_id
		LEFT JOIN identities i ON i.user_id = c.user_id
		WHERE c.user_id = $1`, targetID).
		Scan(&displayName, &stateRaw, &power, &trophies, &shieldUntilMs, &emblem, &flag, &uniform)
	if err != nil {
		return nil, apperrors.New(404, "CITADEL_PVP_TARGET_NOT_FOUND", "Không tìm thấy thành này.")
	}
	var state map[string]interface{}
	if err := json.Unmarshal(stateRaw, &state); err != nil {
		return nil, apperrors.ErrInternal
	}

	if _, err := tx.Exec(c.Context(),
		`INSERT INTO pvp_scout_log (user_id, target_id) VALUES ($1, $2)`, userID, targetID); err != nil {
		return nil, apperrors.ErrInternal
	}

	cityName, _ := state["cityName"].(string)
	defence := defenceOf(state)
	armyOut := []map[string]interface{}{}
	for _, q := range defence.Army {
		armyOut = append(armyOut, map[string]interface{}{"unit": q.Unit, "level": q.Level, "count": q.Count})
	}
	return map[string]interface{}{
		"rival":            rivalView(targetID, displayName, cityName, state, power, trophies, shieldUntilMs, emblem, flag, uniform),
		"wallLevel":        defence.WallLevel,
		"gateHp":           defence.GateHP,
		"army":             armyOut,
		"stores":           map[string]interface{}{"gold": defence.Stores.Gold, "food": defence.Stores.Food, "wood": defence.Stores.Wood, "stone": defence.Stores.Stone},
		"exposedCivilians": defence.ExposedCivilians,
	}, nil
}

// cityForUpdate: 1 dòng cities + display_name của chủ, khoá FOR UPDATE — dùng trong
// ATTACK_PLAYER để đọc/sửa cả hai thành trong cùng 1 transaction.
type cityForUpdate struct {
	Revision      int
	State         map[string]interface{}
	CreatedAtMs   int64
	Trophies      int64
	ShieldUntilMs int64
	DisplayName   string
}

func loadCityForUpdate(c *fiber.Ctx, tx pgx.Tx, userID string) (*cityForUpdate, *apperrors.AppError) {
	var row cityForUpdate
	var stateRaw []byte
	err := tx.QueryRow(c.Context(), `
		SELECT c.revision, c.state, c.created_at_ms, c.trophies, c.shield_until_ms, u.display_name
		FROM cities c JOIN users u ON u.id = c.user_id
		WHERE c.user_id = $1 FOR UPDATE OF c`, userID).
		Scan(&row.Revision, &stateRaw, &row.CreatedAtMs, &row.Trophies, &row.ShieldUntilMs, &row.DisplayName)
	if err != nil {
		return nil, nil // không tìm thấy hoặc id không hợp lệ -> caller quyết định coi là 404 gì
	}
	if err := json.Unmarshal(stateRaw, &row.State); err != nil {
		return nil, apperrors.ErrInternal
	}
	return &row, nil
}

func handleAttackPlayer(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	targetID := stringField(body, "target_id")
	squadsRaw, _ := objectField(body, "squads")

	if targetID == "" || targetID == userID {
		return nil, apperrors.New(404, "CITADEL_PVP_TARGET_NOT_FOUND", "Không tìm thấy thành này.")
	}
	picks, ok := squadsFromBody(squadsRaw)
	if !ok {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "squads không hợp lệ.")
	}

	// Khoá cả hai thành theo thứ tự user_id để tránh deadlock với 1 cặp đánh ngược chiều cùng lúc.
	firstID, secondID := userID, targetID
	if targetID < userID {
		firstID, secondID = targetID, userID
	}
	firstRow, aerr := loadCityForUpdate(c, tx, firstID)
	if aerr != nil {
		return nil, aerr
	}
	secondRow, aerr := loadCityForUpdate(c, tx, secondID)
	if aerr != nil {
		return nil, aerr
	}
	var attacker, defender *cityForUpdate
	if firstID == userID {
		attacker, defender = firstRow, secondRow
	} else {
		attacker, defender = secondRow, firstRow
	}
	if defender == nil {
		return nil, apperrors.New(404, "CITADEL_PVP_TARGET_NOT_FOUND", "Không tìm thấy thành này.")
	}
	if attacker == nil {
		return nil, apperrors.New(422, "CITADEL_PVP_INSUFFICIENT_TROOPS", "Chưa có thành, chưa thể xuất quân.")
	}

	now := time.Now().UnixMilli()
	if defender.ShieldUntilMs > now {
		return nil, apperrors.New(409, "CITADEL_PVP_TARGET_SHIELDED", "Thành này đang có khiên.")
	}
	if attackerHasExpedition(attacker.State) {
		return nil, apperrors.New(409, "CITADEL_PVP_ATTACKER_EXPEDITION", "Quân đang xuất chinh.")
	}
	if attackerUnderRaid(attacker.State) {
		return nil, apperrors.New(409, "CITADEL_PVP_ATTACKER_UNDER_RAID", "Thành đang bị tấn công.")
	}

	var lastAttackMs int64
	err := tx.QueryRow(c.Context(), `
		SELECT COALESCE(EXTRACT(EPOCH FROM MAX(created_at)) * 1000, 0)::bigint FROM pvp_reports
		WHERE user_id = $1 AND rival_id = $2 AND role = 'attack'`, userID, targetID).Scan(&lastAttackMs)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	if lastAttackMs > 0 && now-lastAttackMs < pvpSameTargetCooldownMs {
		return nil, apperrors.New(409, "CITADEL_PVP_COOLDOWN", "Vừa đánh thành này, chờ thêm.")
	}

	totalPicked := 0
	hasNonSiege := false
	army := getMap(attacker.State["army"])
	homeUnits := getMap(army["units"])
	for unit, n := range picks {
		if n <= 0 {
			continue
		}
		totalPicked += n
		if kind, _ := battlesim.UnitKind(unit); !battlesim.IsEngine(kind) {
			hasNonSiege = true
		}
		if n > int(asFloat(homeUnits[unit])) {
			return nil, apperrors.New(422, "CITADEL_PVP_INSUFFICIENT_TROOPS", "Không đủ quân.")
		}
	}
	if !hasNonSiege {
		return nil, apperrors.New(422, "CITADEL_PVP_NO_TROOPS_SELECTED", "Chọn ít nhất một lính.")
	}
	if totalPicked > pvpMaxSquadUnits {
		return nil, apperrors.New(422, "CITADEL_PVP_TOO_MANY_TROOPS", "Chọn tối đa 600 quân.")
	}

	var attacksLastHour int
	if err := tx.QueryRow(c.Context(), `
		SELECT COUNT(*) FROM pvp_reports WHERE user_id = $1 AND role = 'attack' AND created_at > NOW() - INTERVAL '1 hour'`,
		userID).Scan(&attacksLastHour); err != nil {
		return nil, apperrors.ErrInternal
	}
	if exceedsAttackRateLimit(attacksLastHour) {
		return nil, apperrors.New(429, "CITADEL_PVP_RATE_LIMIT", "Xuất quân quá nhanh, vui lòng thử lại sau.")
	}

	attackerSquads := picksToSquads(attacker.State, picks)
	defence := defenceOf(defender.State)
	input := pvpInput(attackerSquads, barracksLevel(attacker.State), defence, randomBattleSeed())
	if verr := battlesim.Validate(input); verr != nil {
		return nil, apperrors.ErrInternal
	}
	outcome := resolvePvp(input, defence.Stores, attacker.Trophies, defender.Trophies)

	// --- Áp dụng vào thành người đánh ---
	applyUnitLosses(attacker.State, outcome.AttackerLost)
	if outcome.Won {
		applyLootGain(attacker.State, outcome.Loot)
		bumpCounter(attacker.State, "winPvp")
	}
	newAttackerTrophies := attacker.Trophies + attackerTrophyDelta(outcome)
	if newAttackerTrophies < 0 {
		newAttackerTrophies = 0
	}
	newAttackerShield := attacker.ShieldUntilMs
	if now < newAttackerShield {
		newAttackerShield = now
	}
	newAttackerPower := cityPower(attacker.State)

	// --- Áp dụng vào thành bị đánh ---
	applyUnitLosses(defender.State, outcome.DefenderLost)
	defender.State["gateHp"] = float64(outcome.Result.GateHP)
	if outcome.Won {
		applyLootLoss(defender.State, outcome.Loot)
	}
	newDefenderTrophies := defender.Trophies + defenderTrophyDelta(outcome)
	if newDefenderTrophies < 0 {
		newDefenderTrophies = 0
	}
	newDefenderShield := defender.ShieldUntilMs
	if outcome.Won {
		newDefenderShield = now + pvpLoserShieldMs
	}
	newDefenderPower := cityPower(defender.State)

	for _, side := range []struct {
		row      *cityForUpdate
		trophies int64
		shield   int64
	}{
		{attacker, newAttackerTrophies, newAttackerShield},
		{defender, newDefenderTrophies, newDefenderShield},
	} {
		userForTruth := userID
		if side.row == defender {
			userForTruth = targetID
		}
		truth, aerr := loadCityTruth(c, tx, userForTruth, side.row.CreatedAtMs)
		if aerr != nil {
			return nil, aerr
		}
		truth.trophies = side.trophies
		truth.shieldUntilMs = side.shield
		applyServerTruth(side.row.State, truth)
	}

	attackerJSON, err1 := json.Marshal(attacker.State)
	defenderJSON, err2 := json.Marshal(defender.State)
	if err1 != nil || err2 != nil || len(attackerJSON) > maxCityStateBytes || len(defenderJSON) > maxCityStateBytes {
		return nil, apperrors.ErrInternal
	}

	var newAttackerRevision int
	if err := tx.QueryRow(c.Context(), `
		UPDATE cities SET state = $1, revision = revision + 1, trophies = $2, shield_until_ms = $3,
		       power = $4, trophies_updated_at = NOW(), updated_at = NOW()
		WHERE user_id = $5 RETURNING revision`,
		attackerJSON, newAttackerTrophies, newAttackerShield, newAttackerPower, userID).Scan(&newAttackerRevision); err != nil {
		return nil, apperrors.ErrInternal
	}
	if _, err := tx.Exec(c.Context(), `
		UPDATE cities SET state = $1, revision = revision + 1, trophies = $2, shield_until_ms = $3,
		       power = $4, trophies_updated_at = NOW(), updated_at = NOW()
		WHERE user_id = $5`,
		defenderJSON, newDefenderTrophies, newDefenderShield, newDefenderPower, targetID); err != nil {
		return nil, apperrors.ErrInternal
	}

	attackerLostJSON, _ := json.Marshal(outcome.AttackerLost)
	defenderLostJSON, _ := json.Marshal(outcome.DefenderLost)
	lootJSON, _ := json.Marshal(map[string]interface{}{"gold": outcome.Loot.Gold, "food": outcome.Loot.Food, "wood": outcome.Loot.Wood, "stone": outcome.Loot.Stone})
	attackerSentTotal := 0
	for _, q := range attackerSquads {
		attackerSentTotal += q.Count
	}
	attackerKilledTotal := 0
	for _, n := range outcome.AttackerLost {
		attackerKilledTotal += n
	}

	var reportID string
	if err := tx.QueryRow(c.Context(), `
		INSERT INTO pvp_reports (user_id, rival_id, role, rival_name, won, lost, enemy_killed, enemy_total, loot, trophies_delta)
		VALUES ($1,$2,'attack',$3,$4,$5,$6,$7,$8,$9) RETURNING id`,
		userID, targetID, defender.DisplayName, outcome.Won, attackerLostJSON, outcome.DefendersKilled, outcome.DefendersTotal, lootJSON, attackerTrophyDelta(outcome)).
		Scan(&reportID); err != nil {
		return nil, apperrors.ErrInternal
	}
	if _, err := tx.Exec(c.Context(), `
		INSERT INTO pvp_reports (user_id, rival_id, role, rival_name, won, lost, enemy_killed, enemy_total, loot, trophies_delta)
		VALUES ($1,$2,'defence',$3,$4,$5,$6,$7,$8,$9)`,
		targetID, userID, attacker.DisplayName, !outcome.Won, defenderLostJSON, attackerKilledTotal, attackerSentTotal, lootJSON, defenderTrophyDelta(outcome)); err != nil {
		return nil, apperrors.ErrInternal
	}

	return map[string]interface{}{
		"input":       input,
		"winner":      outcome.Result.Winner,
		"ticks":       outcome.Result.Ticks,
		"loot":        map[string]interface{}{"gold": outcome.Loot.Gold, "food": outcome.Loot.Food, "wood": outcome.Loot.Wood, "stone": outcome.Loot.Stone},
		"trophies":    attackerTrophyDelta(outcome),
		"rival_level": buildingLevel(defender.State, "leader_hall"),
		"report": map[string]interface{}{
			"id": reportID, "at": now, "role": "attack", "rivalName": defender.DisplayName, "won": outcome.Won,
			"lost": outcome.AttackerLost, "enemyKilled": outcome.DefendersKilled, "enemyTotal": outcome.DefendersTotal,
			"loot":     map[string]interface{}{"gold": outcome.Loot.Gold, "food": outcome.Loot.Food, "wood": outcome.Loot.Wood, "stone": outcome.Loot.Stone},
			"trophies": attackerTrophyDelta(outcome),
		},
		"city": map[string]interface{}{"version": attacker.State["version"], "revision": newAttackerRevision, "state": attacker.State},
	}, nil
}

func handleGetRanking(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)

	rows, err := tx.Query(c.Context(), `
		WITH ranked AS (
			SELECT c.user_id, c.trophies, c.state, u.display_name,
			       ROW_NUMBER() OVER (ORDER BY c.trophies DESC, c.trophies_updated_at ASC) AS rank
			FROM cities c JOIN users u ON u.id = c.user_id
		)
		SELECT rank, user_id, trophies, state, display_name FROM ranked
		WHERE rank <= $1 OR user_id = $2
		ORDER BY rank`, pvpLeaderboardSize, userID)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	top := []map[string]interface{}{}
	var me map[string]interface{}
	for rows.Next() {
		var rank int
		var rowUserID, displayName string
		var trophies int64
		var stateRaw []byte
		if err := rows.Scan(&rank, &rowUserID, &trophies, &stateRaw, &displayName); err != nil {
			return nil, apperrors.ErrInternal
		}
		var state map[string]interface{}
		_ = json.Unmarshal(stateRaw, &state)
		cityName, _ := state["cityName"].(string)
		entry := map[string]interface{}{
			"rank": rank, "id": rowUserID, "name": displayName, "cityName": cityName,
			"level": buildingLevel(state, "leader_hall"), "trophies": trophies, "me": rowUserID == userID,
		}
		if rank <= pvpLeaderboardSize {
			top = append(top, entry)
		}
		if rowUserID == userID {
			me = entry
		}
	}

	reportRows, err := tx.Query(c.Context(), `
		SELECT id, created_at, role, rival_name, won, lost, enemy_killed, enemy_total, loot, trophies_delta
		FROM pvp_reports WHERE user_id = $1 ORDER BY created_at DESC LIMIT 20`, userID)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer reportRows.Close()
	reports := []map[string]interface{}{}
	for reportRows.Next() {
		var id, role, rivalName string
		var createdAt time.Time
		var won bool
		var lostRaw, lootRaw []byte
		var enemyKilled, enemyTotal int
		var trophiesDelta int64
		if err := reportRows.Scan(&id, &createdAt, &role, &rivalName, &won, &lostRaw, &enemyKilled, &enemyTotal, &lootRaw, &trophiesDelta); err != nil {
			return nil, apperrors.ErrInternal
		}
		var lost, loot interface{}
		_ = json.Unmarshal(lostRaw, &lost)
		_ = json.Unmarshal(lootRaw, &loot)
		reports = append(reports, map[string]interface{}{
			"id": id, "at": createdAt.UnixMilli(), "role": role, "rivalName": rivalName, "won": won,
			"lost": lost, "enemyKilled": enemyKilled, "enemyTotal": enemyTotal, "loot": loot, "trophies": trophiesDelta,
		})
	}

	return map[string]interface{}{"top": top, "me": me, "reports": reports}, nil
}
