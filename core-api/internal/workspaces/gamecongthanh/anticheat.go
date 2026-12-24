// Package gamecongthanh (anticheat.go) — batch 2, mục C (order doc): lớp chặn TẠM trên
// PUT_CITY để một thành tự sửa không thể bịa dữ liệu vượt quá những gì luật chơi cho phép —
// cần thiết để PvP công bằng (không ai tự thêm quân/vàng trước khi đi đánh người khác). TẮT
// MẶC ĐỊNH (app_configs key "put_city_anticheat", {"enabled": true} để admin bật qua Data
// Browser) đúng yêu cầu "làm sau cùng, có công tắc, mặc định tắt" — vì FE đang ở giai đoạn DEV
// và còn menu DEV (VITE_DEV_MENU=1) cộng thẳng vàng/quân/dân, phải tắt menu đó trước khi bật cờ
// này cho người chơi thật.
//
// Đây là lớp chặn chuyển tiếp, KHÔNG phải mô phỏng lại toàn bộ kinh tế: các cận trên (tốc độ
// luyện quân, thu thuế) cố tình RỘNG RÃI để không chặn nhầm người chơi hợp lệ — hướng dứt điểm
// (nêu trong order doc) là thay PUT_CITY bằng các lệnh nhỏ (xây/luyện/xuất quân) để server tự áp
// luật, không còn cần đoán khoảng cho phép như ở đây.
package gamecongthanh

import (
	"encoding/json"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
)

func anticheatEnabled(c *fiber.Ctx, tx pgx.Tx) bool {
	var enabled bool
	_ = tx.QueryRow(c.Context(),
		`SELECT COALESCE((SELECT (value->>'enabled')::boolean FROM app_configs WHERE key = $1), false)`,
		anticheatConfigKey).Scan(&enabled)
	return enabled
}

// anticheatViolation: hàm thuần (không đụng DB) so sánh state cũ/mới + ngân sách vàng-trận-đánh
// đã tính sẵn (maxBattleGoldSince) — trả về thông báo lỗi, hoặc "" nếu không vi phạm gì mà lớp
// chặn này kiểm được.
func anticheatViolation(oldState, newState map[string]interface{}, elapsedMs, maxBattleGoldSince int64) string {
	// 1) Cấp công trình/tường/binh chủng, số công trình mỗi loại, land — mức tối đa cố định.
	counts := map[string]int{}
	for _, item := range getSlice(newState["buildings"]) {
		b := getMap(item)
		if b == nil {
			continue
		}
		btype, _ := b["type"].(string)
		fresh, _ := b["fresh"].(bool)
		level := int(asFloat(b["level"]))
		if level > buildingMaxLevel {
			return "Dữ liệu thành không hợp lệ."
		}
		if !fresh {
			counts[btype]++
		}
	}
	for btype, n := range counts {
		if max, ok := buildingMaxCount[btype]; ok && n > max {
			return "Dữ liệu thành không hợp lệ."
		}
	}
	if int(asFloat(getMap(newState["wall"])["level"])) > wallMaxLevel {
		return "Dữ liệu thành không hợp lệ."
	}
	if int(asFloat(newState["land"])) > landMax {
		return "Dữ liệu thành không hợp lệ."
	}
	levels := getMap(getMap(newState["army"])["levels"])
	for _, u := range unitIDs {
		if int(asFloat(levels[u])) > unitMaxLevel {
			return "Dữ liệu thành không hợp lệ."
		}
	}

	// 2) Tài nguyên không vượt sức chứa theo cấp kho chứa.
	resources := getMap(newState["resources"])
	for _, id := range []string{"food", "wood", "stone"} {
		if asFloat(resources[id]) > float64(resourceCap(newState, id))+1 {
			return "Dữ liệu thành không hợp lệ."
		}
	}

	// 3) tutorialStep/stats không được giảm.
	if asFloat(newState["tutorialStep"]) < asFloat(oldState["tutorialStep"]) {
		return "Dữ liệu thành không hợp lệ."
	}
	oldStats := getMap(oldState["stats"])
	newStats := getMap(newState["stats"])
	for k, v := range oldStats {
		if asFloat(newStats[k]) < asFloat(v) {
			return "Dữ liệu thành không hợp lệ."
		}
	}

	// 4) Tổng quân tăng không quá số lính luyện được trong khoảng thời gian giữa 2 lần lưu,
	// tính theo đơn vị nhanh nhất (militia, 20s) — cận trên RỘNG, có dung sai 2 lính.
	oldUnits := getMap(getMap(oldState["army"])["units"])
	newUnits := getMap(getMap(newState["army"])["units"])
	grew := 0
	for _, u := range unitIDs {
		delta := int(asFloat(newUnits[u])) - int(asFloat(oldUnits[u]))
		if delta > 0 {
			grew += delta
		}
	}
	maxTrainable := int(elapsedMs/(anticheatFastestTrainSec*1000)) + 2
	if grew > maxTrainable {
		return "Dữ liệu thành không hợp lệ."
	}

	// 5) Vàng tăng không quá mức thu thuế tối đa trong khoảng đó cộng chiến lợi phẩm lớn nhất
	// có thể từ các trận SUBMIT_BATTLE đã được chấp nhận — cận trên RỘNG (taxCap 1 lần, không
	// nhân theo thời gian, vì chưa tái hiện taxPerMinute phụ thuộc phân công lao động ở đây).
	goldGrew := asFloat(newState["treasury"]) - asFloat(oldState["treasury"])
	taxCeiling := float64(TAX_STORE_CAP*int64(capMultiplier(newState))) + float64(maxBattleGoldSince)
	if goldGrew > taxCeiling {
		return "Dữ liệu thành không hợp lệ."
	}

	return ""
}

const TAX_STORE_CAP = 200 // src/data/constants.json taxStoreCap — xem anticheatViolation mục 5.

// maxBattleGoldSince: tổng vàng tối đa (loot.gold[1], mốc trên) từ các trận SUBMIT_BATTLE
// kind=assault đã được server chấp nhận (accepted=true) kể từ lastSavedAt.
func maxBattleGoldSince(c *fiber.Ctx, tx pgx.Tx, userID string, lastSavedAt time.Time) (int64, *apperrors.AppError) {
	var sum int64
	err := tx.QueryRow(c.Context(), `
		SELECT COALESCE(SUM((camps.loot->'gold'->>1)::bigint), 0)
		FROM battles JOIN camps ON camps.id = battles.camp_id
		WHERE battles.user_id = $1 AND battles.accepted = true AND battles.kind = 'assault' AND battles.created_at > $2`,
		userID, lastSavedAt).Scan(&sum)
	if err != nil {
		return 0, apperrors.ErrInternal
	}
	return sum, nil
}

// checkAnticheat: gọi từ handlePutCity (city.go) khi thành đã tồn tại — bỏ qua hoàn toàn (trả
// nil ngay) nếu cờ cấu hình put_city_anticheat chưa bật.
func checkAnticheat(c *fiber.Ctx, tx pgx.Tx, userID string, oldStateRaw []byte, newState map[string]interface{}, lastSavedAt time.Time) *apperrors.AppError {
	if !anticheatEnabled(c, tx) {
		return nil
	}
	var oldState map[string]interface{}
	if err := json.Unmarshal(oldStateRaw, &oldState); err != nil {
		return apperrors.ErrInternal
	}
	elapsedMs := time.Since(lastSavedAt).Milliseconds()
	if elapsedMs < 0 {
		elapsedMs = 0
	}
	goldCeiling, aerr := maxBattleGoldSince(c, tx, userID, lastSavedAt)
	if aerr != nil {
		return aerr
	}
	if msg := anticheatViolation(oldState, newState, elapsedMs, goldCeiling); msg != "" {
		return apperrors.New(422, "CITADEL_CITY_IMPLAUSIBLE", msg)
	}
	return nil
}
