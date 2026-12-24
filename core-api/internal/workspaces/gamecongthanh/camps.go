// Package gamecongthanh (camps.go) — GET_CAMPS (API 9): danh sách trại bot toàn cục, admin-
// editable qua bảng camps (seed-data), KHÔNG hardcode trong Go. Field name trả về camelCase
// (marchSec/gateHp/respawnMin) khớp đúng camps.json của FE repo — game đọc trực tiếp.
package gamecongthanh

import (
	"encoding/json"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_CAMPS", HTTPMethod: "GET", RoutePath: "/camps",
		Description: "Danh sách trại bot toàn cục (giống nhau cho mọi người chơi ở batch này).",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{"camps": []interface{}{
			map[string]interface{}{
				"id": "doi_sim", "name": "Trại cướp Đồi Sim", "level": 1, "marchSec": 30,
				"army": map[string]interface{}{"militia": 2}, "gateHp": 200, "cover": 0.6,
				"loot":       map[string]interface{}{"gold": []int{70, 130}, "resources": map[string]interface{}{"food": 40}, "items": map[string]interface{}{"hide": 1}},
				"respawnMin": 10,
			},
		}},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-24", Note: "Khởi tạo lấy danh sách trại bot."}},
		Handler:   handleGetCamps,
	})
}

func handleGetCamps(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	rows, err := tx.Query(c.Context(), `
		SELECT id, name, level, march_sec, army, gate_hp, cover, loot, respawn_min
		FROM camps WHERE active = true ORDER BY sort_order, level, id`)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	camps := []map[string]interface{}{}
	for rows.Next() {
		var id, name string
		var level, marchSec, gateHp, respawnMin int
		var cover float64
		var armyRaw, lootRaw []byte
		if err := rows.Scan(&id, &name, &level, &marchSec, &armyRaw, &gateHp, &cover, &lootRaw, &respawnMin); err != nil {
			return nil, apperrors.ErrInternal
		}
		var army, loot interface{}
		_ = json.Unmarshal(armyRaw, &army)
		_ = json.Unmarshal(lootRaw, &loot)
		camps = append(camps, map[string]interface{}{
			"id": id, "name": name, "level": level, "marchSec": marchSec,
			"army": army, "gateHp": gateHp, "cover": cover, "loot": loot, "respawnMin": respawnMin,
		})
	}
	return map[string]interface{}{"camps": camps}, nil
}
