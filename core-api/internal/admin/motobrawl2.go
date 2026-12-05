// Package admin (motobrawl2.go) — Nhóm G (đợt 2, 45-55 trong motobrawl_api_orders_batch2.md):
// các API quản trị nội bộ CHỈ gọi từ CMS dev1002-api-center (không phải App Sign / User JWT của
// game) để can thiệp dữ liệu người chơi, tặng/thu hồi vật phẩm, gửi thư, và cấu hình nhiệm vụ/
// giải đấu/sự kiện. Mọi thao tác ghi đều gọi h.auditLog (yêu cầu "mọi thao tác phải được ghi vào
// nhật ký quản trị"). ADMIN_SET_USER_STATUS KHÔNG có handler riêng — tái dùng LockUser/UnlockUser
// đã có sẵn ở data.go (cùng cơ chế locked_at/locked_reason/locked_by dùng chung toàn hệ thống).
package admin

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/response"
	"dev1002-api-center/core-api/internal/workspaces"
)

var errMotobrawlUserNotFound = apperrors.New(404, "MOTO_USER_NOT_FOUND", "Không tìm thấy người chơi.")
var errMotobrawlItemNotFound = apperrors.New(404, "MOTO_ITEM_NOT_FOUND", "Vật phẩm không tồn tại.")

func randomSlug(prefix string) string {
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

// randomUUID: dùng cho mails.batch_id (kiểu cột uuid) — randomSlug không hợp lệ cho cột này.
func randomUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// resolveMotobrawlUser tìm user theo user_id hoặc username (mục 6 nhiều API batch2: "Phải gửi
// một trong hai: user_id hoặc username").
func resolveMotobrawlUser(h *Handlers, c *fiber.Ctx, userID, username string) (id, uname string, aerr *apperrors.AppError) {
	if userID == "" && username == "" {
		return "", "", apperrors.ErrInvalidParameters
	}
	var row pgx.Row
	if userID != "" {
		row = h.DB.Pool.QueryRow(c.Context(), `SELECT id, COALESCE(username,'') FROM app_motobrawl.users WHERE id = $1`, userID)
	} else {
		row = h.DB.Pool.QueryRow(c.Context(), `SELECT id, COALESCE(username,'') FROM app_motobrawl.users WHERE username_lower = LOWER($1)`, username)
	}
	if err := row.Scan(&id, &uname); err != nil {
		if err == pgx.ErrNoRows {
			return "", "", errMotobrawlUserNotFound
		}
		return "", "", apperrors.ErrInternal
	}
	return id, uname, nil
}

func motobrawlItemsExist(h *Handlers, c *fiber.Ctx, codes []string) *apperrors.AppError {
	if len(codes) == 0 {
		return nil
	}
	var count int
	if err := h.DB.Pool.QueryRow(c.Context(), `SELECT COUNT(DISTINCT item_code) FROM app_motobrawl.items WHERE item_code = ANY($1)`, codes).Scan(&count); err != nil {
		return apperrors.ErrInternal
	}
	if count != len(uniqueStrings(codes)) {
		return errMotobrawlItemNotFound
	}
	return nil
}

func uniqueStrings(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

type giveItemEntry struct {
	ItemCode string `json:"item_code"`
	Qty      int    `json:"qty"`
}

// GiveMotobrawlItem — ADMIN_GIVE_ITEM (47): tặng vật phẩm LUÔN qua hộp thư (mails), KHÔNG đưa
// thẳng vào kho đồ — người chơi tự mở GET_MAILBOX/CLAIM_MAIL (yêu cầu người dùng 2026-12-05).
func (h *Handlers) GiveMotobrawlItem(c *fiber.Ctx) error {
	if aerr := requireMotobrawl(c); aerr != nil {
		return response.Fail(c, aerr)
	}
	var body struct {
		UserID    string          `json:"user_id"`
		Username  string          `json:"username"`
		Items     []giveItemEntry `json:"items"`
		Coins     int64           `json:"coins"`
		Title     string          `json:"title"`
		Body      string          `json:"body"`
		ExpiresAt *time.Time      `json:"expires_at"`
		Note      string          `json:"note"`
	}
	if err := c.BodyParser(&body); err != nil {
		return response.Fail(c, apperrors.ErrInvalidJSON)
	}
	if len(body.Items) < 1 || len(body.Items) > 20 || strings.TrimSpace(body.Title) == "" || len(body.Title) > 80 ||
		len(body.Note) < 3 || len(body.Note) > 200 || body.Coins < 0 || body.Coins > 1000000000 {
		return response.Fail(c, apperrors.ErrInvalidParameters)
	}
	codes := make([]string, 0, len(body.Items))
	for _, it := range body.Items {
		if it.Qty < 1 || it.Qty > 999 || it.ItemCode == "" {
			return response.Fail(c, apperrors.ErrInvalidParameters)
		}
		codes = append(codes, it.ItemCode)
	}
	if aerr := motobrawlItemsExist(h, c, codes); aerr != nil {
		return response.Fail(c, aerr)
	}

	userID, username, aerr := resolveMotobrawlUser(h, c, body.UserID, body.Username)
	if aerr != nil {
		return response.Fail(c, aerr)
	}

	expiresAt := time.Now().UTC().AddDate(0, 0, 30)
	if body.ExpiresAt != nil {
		expiresAt = *body.ExpiresAt
	}
	itemsJSON, _ := json.Marshal(body.Items)
	claims := claimsFrom(c)

	var mailID string
	if err := h.DB.Pool.QueryRow(c.Context(), `
		INSERT INTO app_motobrawl.mails (user_id, title, body, coins, items, source, expires_at, created_by)
		VALUES ($1,$2,$3,$4,$5,'admin',$6,$7) RETURNING id`,
		userID, body.Title, nullableStr(body.Body), body.Coins, itemsJSON, expiresAt, claims.Email).Scan(&mailID); err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}

	h.auditLog(c, claims.Email, "MOTO_GIVE_ITEM", "motobrawl", map[string]interface{}{
		"user_id": userID, "username": username, "mail_id": mailID, "items": body.Items, "coins": body.Coins, "note": body.Note,
	})
	return response.Created(c, "Đã gửi quà vào hộp thư người chơi.", fiber.Map{
		"mail_id": mailID, "user_id": userID, "username": username, "items": body.Items, "coins": body.Coins, "expires_at": expiresAt,
	})
}

func nullableStr(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}

// TakeMotobrawlItem — ADMIN_TAKE_ITEM (48): thu hồi vật phẩm khỏi kho đồ; nếu món đang trang bị
// thì trả ô đó về món khởi đầu (items.starter=true cùng type).
func (h *Handlers) TakeMotobrawlItem(c *fiber.Ctx) error {
	if aerr := requireMotobrawl(c); aerr != nil {
		return response.Fail(c, aerr)
	}
	var body struct {
		UserID   string `json:"user_id"`
		Username string `json:"username"`
		ItemCode string `json:"item_code"`
		Qty      *int   `json:"qty"`
		Note     string `json:"note"`
	}
	if err := c.BodyParser(&body); err != nil {
		return response.Fail(c, apperrors.ErrInvalidJSON)
	}
	if body.ItemCode == "" || len(body.Note) < 3 || len(body.Note) > 200 {
		return response.Fail(c, apperrors.ErrInvalidParameters)
	}
	userID, username, aerr := resolveMotobrawlUser(h, c, body.UserID, body.Username)
	if aerr != nil {
		return response.Fail(c, aerr)
	}

	tx, err := h.DB.Pool.Begin(c.Context())
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	defer tx.Rollback(c.Context())

	var ownedQty, level int
	var itemType string
	if err := tx.QueryRow(c.Context(), `
		SELECT i.qty, i.level, it.type FROM app_motobrawl.inventory i JOIN app_motobrawl.items it ON it.item_code = i.item_code
		WHERE i.user_id = $1 AND i.item_code = $2`, userID, body.ItemCode).Scan(&ownedQty, &level, &itemType); err != nil {
		if err == pgx.ErrNoRows {
			return response.Fail(c, apperrors.New(409, "MOTO_INV_NOT_OWNED", "Người chơi không có vật phẩm này."))
		}
		return response.Fail(c, apperrors.ErrInternal)
	}

	takeQty := ownedQty
	if body.Qty != nil && *body.Qty > 0 && *body.Qty < ownedQty {
		takeQty = *body.Qty
	}
	newQty := ownedQty - takeQty
	if newQty <= 0 {
		if _, err := tx.Exec(c.Context(), `DELETE FROM app_motobrawl.inventory WHERE user_id = $1 AND item_code = $2`, userID, body.ItemCode); err != nil {
			return response.Fail(c, apperrors.ErrInternal)
		}
		newQty = 0
	} else {
		if _, err := tx.Exec(c.Context(), `UPDATE app_motobrawl.inventory SET qty = $1, updated_at = NOW() WHERE user_id = $2 AND item_code = $3`, newQty, userID, body.ItemCode); err != nil {
			return response.Fail(c, apperrors.ErrInternal)
		}
	}

	var equippedReset interface{}
	if newQty == 0 {
		var equippedCode string
		err := tx.QueryRow(c.Context(), `SELECT item_code FROM app_motobrawl.equipment WHERE user_id = $1 AND slot = $2`, userID, itemType).Scan(&equippedCode)
		if err == nil && equippedCode == body.ItemCode {
			var starterCode string
			serr := tx.QueryRow(c.Context(), `SELECT item_code FROM app_motobrawl.items WHERE type = $1 AND starter = true ORDER BY item_code LIMIT 1`, itemType).Scan(&starterCode)
			if serr == nil {
				if _, err := tx.Exec(c.Context(), `UPDATE app_motobrawl.equipment SET item_code = $1, updated_at = NOW() WHERE user_id = $2 AND slot = $3`, starterCode, userID, itemType); err != nil {
					return response.Fail(c, apperrors.ErrInternal)
				}
			} else {
				if _, err := tx.Exec(c.Context(), `DELETE FROM app_motobrawl.equipment WHERE user_id = $1 AND slot = $2`, userID, itemType); err != nil {
					return response.Fail(c, apperrors.ErrInternal)
				}
			}
			equippedReset = itemType
		}
	}

	if err := tx.Commit(c.Context()); err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}

	claims := claimsFrom(c)
	h.auditLog(c, claims.Email, "MOTO_TAKE_ITEM", "motobrawl", map[string]interface{}{
		"user_id": userID, "username": username, "item_code": body.ItemCode, "qty": takeQty, "note": body.Note,
	})
	return response.Success(c, "Đã thu hồi vật phẩm.", fiber.Map{
		"item":           fiber.Map{"item_code": body.ItemCode, "type": itemType, "qty": newQty, "level": level},
		"equipped_reset": equippedReset,
	})
}

// GetMotobrawlUserDetail — ADMIN_GET_USER (46): hồ sơ đầy đủ 1 người chơi cho CMS.
func (h *Handlers) GetMotobrawlUserDetail(c *fiber.Ctx) error {
	if aerr := requireMotobrawl(c); aerr != nil {
		return response.Fail(c, aerr)
	}
	userID, username, aerr := resolveMotobrawlUser(h, c, c.Query("user_id"), c.Query("username"))
	if aerr != nil {
		return response.Fail(c, aerr)
	}

	var email, displayName string
	var lockedAt interface{}
	if err := h.DB.Pool.QueryRow(c.Context(), `SELECT COALESCE(email,''), COALESCE(display_name,''), locked_at FROM app_motobrawl.users WHERE id = $1`, userID).
		Scan(&email, &displayName, &lockedAt); err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	status := "active"
	if lockedAt != nil {
		status = "locked"
	}

	var coins int64
	_ = h.DB.Pool.QueryRow(c.Context(), `SELECT coins FROM app_motobrawl.wallets WHERE user_id = $1`, userID).Scan(&coins)

	itemRows, err := h.DB.Pool.Query(c.Context(), `
		SELECT i.item_code, it.type, i.qty, i.level FROM app_motobrawl.inventory i
		JOIN app_motobrawl.items it ON it.item_code = i.item_code WHERE i.user_id = $1 ORDER BY it.type, i.item_code`, userID)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	items := []fiber.Map{}
	for itemRows.Next() {
		var code, itemType string
		var qty, level int
		if err := itemRows.Scan(&code, &itemType, &qty, &level); err != nil {
			itemRows.Close()
			return response.Fail(c, apperrors.ErrInternal)
		}
		items = append(items, fiber.Map{"item_code": code, "type": itemType, "qty": qty, "level": level})
	}
	itemRows.Close()

	equipped := fiber.Map{}
	eqRows, err := h.DB.Pool.Query(c.Context(), `SELECT slot, item_code FROM app_motobrawl.equipment WHERE user_id = $1`, userID)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	for eqRows.Next() {
		var slot, code string
		if err := eqRows.Scan(&slot, &code); err != nil {
			eqRows.Close()
			return response.Fail(c, apperrors.ErrInternal)
		}
		equipped[slot] = code
	}
	eqRows.Close()

	stats := fiber.Map{}
	var races, wins, top3, kos, wheelieS, policeEscapes, crashes, nitroUses int
	var distanceM int64
	err = h.DB.Pool.QueryRow(c.Context(), `
		SELECT races, wins, top3, kos, wheelie_s, police_escapes, distance_m, crashes, nitro_uses FROM app_motobrawl.user_stats WHERE user_id = $1`, userID).
		Scan(&races, &wins, &top3, &kos, &wheelieS, &policeEscapes, &distanceM, &crashes, &nitroUses)
	if err == nil {
		stats = fiber.Map{
			"races": races, "wins": wins, "top3": top3, "kos": kos, "wheelie_s": wheelieS,
			"police_escapes": policeEscapes, "distance_km": float64(distanceM) / 1000.0, "crashes": crashes, "nitro_uses": nitroUses,
		}
	}

	txRows, err := h.DB.Pool.Query(c.Context(), `
		SELECT id, delta, balance_after, reason, ref, created_at FROM app_motobrawl.coin_transactions
		WHERE user_id = $1 ORDER BY id DESC LIMIT 20`, userID)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	transactions := []fiber.Map{}
	for txRows.Next() {
		var id int64
		var delta, balanceAfter int64
		var reason string
		var ref *string
		var createdAt interface{}
		if err := txRows.Scan(&id, &delta, &balanceAfter, &reason, &ref, &createdAt); err != nil {
			txRows.Close()
			return response.Fail(c, apperrors.ErrInternal)
		}
		transactions = append(transactions, fiber.Map{"id": id, "delta": delta, "balance_after": balanceAfter, "reason": reason, "ref": ref, "created_at": createdAt})
	}
	txRows.Close()

	return response.Success(c, "Hồ sơ người chơi Moto Brawl.", fiber.Map{
		"user":  fiber.Map{"id": userID, "username": username, "email": email, "display_name": displayName, "status": status},
		"coins": coins, "items": items, "equipped": equipped, "stats": stats, "transactions": transactions,
	})
}

// --- Nhiệm vụ (tasks) ---

var motobrawlTaskTypes = map[string]bool{"daily": true, "weekly": true, "achievement": true}
var motobrawlTaskMetrics = map[string]bool{
	"races": true, "wins": true, "kos": true, "distance_km": true, "wheelie_s": true,
	"police_escapes": true, "top3": true, "map_wins": true,
}

func (h *Handlers) ListMotobrawlTasks(c *fiber.Ctx) error {
	if aerr := requireMotobrawl(c); aerr != nil {
		return response.Fail(c, aerr)
	}
	rows, err := h.DB.Pool.Query(c.Context(), `SELECT task_code, type, title, metric, target, map_id, reward, active, sort_order FROM app_motobrawl.tasks ORDER BY sort_order, task_code`)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	tasks, err := pgx.CollectRows(rows, pgx.RowToMap)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	return response.Success(c, "Danh sách nhiệm vụ Moto Brawl.", fiber.Map{"tasks": tasks})
}

type taskRewardItem struct {
	ItemCode string `json:"item_code"`
	Qty      int    `json:"qty"`
}
type taskReward struct {
	Coins int64            `json:"coins"`
	Items []taskRewardItem `json:"items"`
}

// UpsertMotobrawlTask — ADMIN_UPSERT_TASK (52).
func (h *Handlers) UpsertMotobrawlTask(c *fiber.Ctx) error {
	if aerr := requireMotobrawl(c); aerr != nil {
		return response.Fail(c, aerr)
	}
	var body struct {
		TaskCode string      `json:"task_code"`
		Type     *string     `json:"type"`
		Title    *string     `json:"title"`
		Metric   *string     `json:"metric"`
		Target   *int        `json:"target"`
		MapID    *string     `json:"map_id"`
		Reward   *taskReward `json:"reward"`
		Active   *bool       `json:"active"`
	}
	if err := c.BodyParser(&body); err != nil {
		return response.Fail(c, apperrors.ErrInvalidJSON)
	}
	if body.TaskCode == "" {
		return response.Fail(c, apperrors.ErrInvalidParameters)
	}

	var exists bool
	if err := h.DB.Pool.QueryRow(c.Context(), `SELECT EXISTS(SELECT 1 FROM app_motobrawl.tasks WHERE task_code = $1)`, body.TaskCode).Scan(&exists); err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}

	if !exists {
		if body.Type == nil || !motobrawlTaskTypes[*body.Type] || body.Title == nil || *body.Title == "" ||
			body.Metric == nil || !motobrawlTaskMetrics[*body.Metric] || body.Target == nil || *body.Target < 1 || body.Reward == nil {
			return response.Fail(c, apperrors.New(422, "VAL_INVALID_PARAMETERS", "Thiếu thông tin nhiệm vụ."))
		}
		codes := make([]string, 0, len(body.Reward.Items))
		for _, it := range body.Reward.Items {
			codes = append(codes, it.ItemCode)
		}
		if aerr := motobrawlItemsExist(h, c, codes); aerr != nil {
			return response.Fail(c, aerr)
		}
		active := true
		if body.Active != nil {
			active = *body.Active
		}
		rewardJSON, _ := json.Marshal(body.Reward)
		if _, err := h.DB.Pool.Exec(c.Context(), `
			INSERT INTO app_motobrawl.tasks (task_code, type, title, metric, target, map_id, reward, active)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
			body.TaskCode, *body.Type, *body.Title, *body.Metric, *body.Target, nullableStr(derefStr(body.MapID)), rewardJSON, active); err != nil {
			if workspaces.IsForeignKeyViolation(err) {
				return response.Fail(c, apperrors.New(404, "MOTO_RACE_MAP_NOT_FOUND", "Map không tồn tại."))
			}
			return response.Fail(c, apperrors.ErrInternal)
		}
	} else {
		sets := []string{}
		args := []interface{}{}
		add := func(col string, val interface{}) {
			args = append(args, val)
			sets = append(sets, col+" = $"+strconv.Itoa(len(args)))
		}
		if body.Type != nil {
			if !motobrawlTaskTypes[*body.Type] {
				return response.Fail(c, apperrors.ErrInvalidParameters)
			}
			add("type", *body.Type)
		}
		if body.Title != nil {
			add("title", *body.Title)
		}
		if body.Metric != nil {
			if !motobrawlTaskMetrics[*body.Metric] {
				return response.Fail(c, apperrors.ErrInvalidParameters)
			}
			add("metric", *body.Metric)
		}
		if body.Target != nil {
			add("target", *body.Target)
		}
		if body.MapID != nil {
			add("map_id", nullableStr(*body.MapID))
		}
		if body.Reward != nil {
			codes := make([]string, 0, len(body.Reward.Items))
			for _, it := range body.Reward.Items {
				codes = append(codes, it.ItemCode)
			}
			if aerr := motobrawlItemsExist(h, c, codes); aerr != nil {
				return response.Fail(c, aerr)
			}
			rewardJSON, _ := json.Marshal(body.Reward)
			add("reward", rewardJSON)
		}
		if body.Active != nil {
			add("active", *body.Active)
		}
		if len(sets) > 0 {
			args = append(args, body.TaskCode)
			query := "UPDATE app_motobrawl.tasks SET " + strings.Join(sets, ", ") + ", updated_at = NOW() WHERE task_code = $" + strconv.Itoa(len(args))
			if _, err := h.DB.Pool.Exec(c.Context(), query, args...); err != nil {
				if workspaces.IsForeignKeyViolation(err) {
					return response.Fail(c, apperrors.New(404, "MOTO_RACE_MAP_NOT_FOUND", "Map không tồn tại."))
				}
				return response.Fail(c, apperrors.ErrInternal)
			}
		}
	}

	var out fiber.Map
	row := h.DB.Pool.QueryRow(c.Context(), `SELECT type, title, metric, target, reward, active FROM app_motobrawl.tasks WHERE task_code = $1`, body.TaskCode)
	var typ, title, metric string
	var target int
	var rewardRaw []byte
	var active bool
	if err := row.Scan(&typ, &title, &metric, &target, &rewardRaw, &active); err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	var reward interface{}
	_ = json.Unmarshal(rewardRaw, &reward)
	out = fiber.Map{"task_code": body.TaskCode, "type": typ, "title": title, "metric": metric, "target": target, "reward": reward, "active": active}

	claims := claimsFrom(c)
	h.auditLog(c, claims.Email, "MOTO_UPSERT_TASK", "motobrawl", map[string]interface{}{"task_code": body.TaskCode})
	return response.Success(c, "Đã lưu nhiệm vụ.", out)
}

func derefStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// --- Giải đấu (tournaments) ---

type stageInput struct {
	Stage int    `json:"stage"`
	MapID string `json:"map_id"`
	Laps  int    `json:"laps"`
}
type rewardTierInput struct {
	RankFrom int              `json:"rank_from"`
	RankTo   int              `json:"rank_to"`
	Coins    int64            `json:"coins"`
	Items    []taskRewardItem `json:"items"`
}

func (h *Handlers) ListMotobrawlTournaments(c *fiber.Ctx) error {
	if aerr := requireMotobrawl(c); aerr != nil {
		return response.Fail(c, aerr)
	}
	rows, err := h.DB.Pool.Query(c.Context(), `
		SELECT tournament_id, name, starts_at, ends_at, entry_fee, stages, rewards, allow_retry, active FROM app_motobrawl.tournaments ORDER BY starts_at DESC`)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	tournaments, err := pgx.CollectRows(rows, pgx.RowToMap)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	return response.Success(c, "Danh sách giải đấu Moto Brawl.", fiber.Map{"tournaments": tournaments})
}

// UpsertMotobrawlTournament — ADMIN_UPSERT_TOURNAMENT (53).
func (h *Handlers) UpsertMotobrawlTournament(c *fiber.Ctx) error {
	if aerr := requireMotobrawl(c); aerr != nil {
		return response.Fail(c, aerr)
	}
	var body struct {
		TournamentID string            `json:"tournament_id"`
		Name         *string           `json:"name"`
		StartsAt     *time.Time        `json:"starts_at"`
		EndsAt       *time.Time        `json:"ends_at"`
		EntryFee     *int              `json:"entry_fee"`
		Stages       []stageInput      `json:"stages"`
		Rewards      []rewardTierInput `json:"rewards"`
		AllowRetry   *bool             `json:"allow_retry"`
		Active       *bool             `json:"active"`
	}
	if err := c.BodyParser(&body); err != nil {
		return response.Fail(c, apperrors.ErrInvalidJSON)
	}

	isNew := body.TournamentID == ""
	if isNew {
		if body.Name == nil || *body.Name == "" || body.StartsAt == nil || body.EndsAt == nil ||
			!body.EndsAt.After(*body.StartsAt) || len(body.Stages) < 1 || len(body.Stages) > 10 || len(body.Rewards) == 0 {
			return response.Fail(c, apperrors.ErrInvalidParameters)
		}
		for _, s := range body.Stages {
			var exists bool
			if err := h.DB.Pool.QueryRow(c.Context(), `SELECT EXISTS(SELECT 1 FROM app_motobrawl.maps WHERE map_id = $1)`, s.MapID).Scan(&exists); err != nil {
				return response.Fail(c, apperrors.ErrInternal)
			}
			if !exists {
				return response.Fail(c, apperrors.New(404, "MOTO_RACE_MAP_NOT_FOUND", "Map không tồn tại."))
			}
		}
		entryFee := 0
		if body.EntryFee != nil {
			entryFee = *body.EntryFee
		}
		allowRetry := false
		if body.AllowRetry != nil {
			allowRetry = *body.AllowRetry
		}
		active := true
		if body.Active != nil {
			active = *body.Active
		}
		tournamentID := randomSlug("t_")
		stagesJSON, _ := json.Marshal(body.Stages)
		rewardsJSON, _ := json.Marshal(body.Rewards)
		if _, err := h.DB.Pool.Exec(c.Context(), `
			INSERT INTO app_motobrawl.tournaments (tournament_id, name, starts_at, ends_at, entry_fee, stages, rewards, allow_retry, active)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
			tournamentID, *body.Name, *body.StartsAt, *body.EndsAt, entryFee, stagesJSON, rewardsJSON, allowRetry, active); err != nil {
			return response.Fail(c, apperrors.ErrInternal)
		}
		body.TournamentID = tournamentID
	} else {
		var startsAt time.Time
		if err := h.DB.Pool.QueryRow(c.Context(), `SELECT starts_at FROM app_motobrawl.tournaments WHERE tournament_id = $1`, body.TournamentID).Scan(&startsAt); err != nil {
			if err == pgx.ErrNoRows {
				return response.Fail(c, apperrors.ErrNotFound)
			}
			return response.Fail(c, apperrors.ErrInternal)
		}
		started := time.Now().UTC().After(startsAt)
		if started && (body.StartsAt != nil || len(body.Stages) > 0 || len(body.Rewards) > 0 || body.EntryFee != nil || body.AllowRetry != nil) {
			return response.Fail(c, apperrors.New(409, "MOTO_TOURNAMENT_IN_PROGRESS", "Không thể sửa giải đang diễn ra."))
		}

		sets := []string{}
		args := []interface{}{}
		add := func(col string, val interface{}) {
			args = append(args, val)
			sets = append(sets, col+" = $"+strconv.Itoa(len(args)))
		}
		if body.Name != nil {
			add("name", *body.Name)
		}
		if body.EndsAt != nil {
			add("ends_at", *body.EndsAt)
		}
		if body.Active != nil {
			add("active", *body.Active)
		}
		if !started {
			if body.StartsAt != nil {
				add("starts_at", *body.StartsAt)
			}
			if body.EntryFee != nil {
				add("entry_fee", *body.EntryFee)
			}
			if body.AllowRetry != nil {
				add("allow_retry", *body.AllowRetry)
			}
			if len(body.Stages) > 0 {
				for _, s := range body.Stages {
					var exists bool
					if err := h.DB.Pool.QueryRow(c.Context(), `SELECT EXISTS(SELECT 1 FROM app_motobrawl.maps WHERE map_id = $1)`, s.MapID).Scan(&exists); err != nil {
						return response.Fail(c, apperrors.ErrInternal)
					}
					if !exists {
						return response.Fail(c, apperrors.New(404, "MOTO_RACE_MAP_NOT_FOUND", "Map không tồn tại."))
					}
				}
				stagesJSON, _ := json.Marshal(body.Stages)
				add("stages", stagesJSON)
			}
			if len(body.Rewards) > 0 {
				rewardsJSON, _ := json.Marshal(body.Rewards)
				add("rewards", rewardsJSON)
			}
		}
		if len(sets) > 0 {
			args = append(args, body.TournamentID)
			query := "UPDATE app_motobrawl.tournaments SET " + strings.Join(sets, ", ") + " WHERE tournament_id = $" + strconv.Itoa(len(args))
			if _, err := h.DB.Pool.Exec(c.Context(), query, args...); err != nil {
				return response.Fail(c, apperrors.ErrInternal)
			}
		}
	}

	var name string
	var startsAt, endsAt time.Time
	if err := h.DB.Pool.QueryRow(c.Context(), `SELECT name, starts_at, ends_at FROM app_motobrawl.tournaments WHERE tournament_id = $1`, body.TournamentID).Scan(&name, &startsAt, &endsAt); err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	now := time.Now().UTC()
	status := "active"
	if now.Before(startsAt) {
		status = "upcoming"
	} else if now.After(endsAt) {
		status = "finished"
	}

	claims := claimsFrom(c)
	h.auditLog(c, claims.Email, "MOTO_UPSERT_TOURNAMENT", "motobrawl", map[string]interface{}{"tournament_id": body.TournamentID})
	return response.Success(c, "Đã lưu giải đấu.", fiber.Map{"tournament_id": body.TournamentID, "name": name, "status": status})
}

// --- Sự kiện (events) ---

type eventEffectsInput struct {
	CoinMultiplier  int    `json:"coin_multiplier"`
	ShopDiscountPct int    `json:"shop_discount_pct"`
	FeaturedMap     string `json:"featured_map"`
}
type eventMilestoneInput struct {
	Points int              `json:"points"`
	Coins  int64            `json:"coins"`
	Items  []taskRewardItem `json:"items"`
}

var motobrawlEventTypes = map[string]bool{"multiplier": true, "discount": true, "points": true}

func (h *Handlers) ListMotobrawlEvents(c *fiber.Ctx) error {
	if aerr := requireMotobrawl(c); aerr != nil {
		return response.Fail(c, aerr)
	}
	rows, err := h.DB.Pool.Query(c.Context(), `
		SELECT event_id, name, type, starts_at, ends_at, banner, effects, milestones, active FROM app_motobrawl.events ORDER BY starts_at DESC`)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	events, err := pgx.CollectRows(rows, pgx.RowToMap)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	return response.Success(c, "Danh sách sự kiện Moto Brawl.", fiber.Map{"events": events})
}

// UpsertMotobrawlEvent — ADMIN_UPSERT_EVENT (54).
func (h *Handlers) UpsertMotobrawlEvent(c *fiber.Ctx) error {
	if aerr := requireMotobrawl(c); aerr != nil {
		return response.Fail(c, aerr)
	}
	var body struct {
		EventID    string                `json:"event_id"`
		Name       *string               `json:"name"`
		Type       *string               `json:"type"`
		StartsAt   *time.Time            `json:"starts_at"`
		EndsAt     *time.Time            `json:"ends_at"`
		Banner     *string               `json:"banner"`
		Effects    *eventEffectsInput    `json:"effects"`
		Milestones []eventMilestoneInput `json:"milestones"`
		Active     *bool                 `json:"active"`
	}
	if err := c.BodyParser(&body); err != nil {
		return response.Fail(c, apperrors.ErrInvalidJSON)
	}
	if body.Effects != nil {
		if (body.Effects.CoinMultiplier != 0 && (body.Effects.CoinMultiplier < 1 || body.Effects.CoinMultiplier > 5)) ||
			body.Effects.ShopDiscountPct < 0 || body.Effects.ShopDiscountPct > 90 {
			return response.Fail(c, apperrors.New(422, "VAL_INVALID_PARAMETERS", "Cấu hình sự kiện không hợp lệ."))
		}
	}

	isNew := body.EventID == ""
	if isNew {
		if body.Name == nil || *body.Name == "" || body.Type == nil || !motobrawlEventTypes[*body.Type] || body.StartsAt == nil || body.EndsAt == nil || !body.EndsAt.After(*body.StartsAt) {
			return response.Fail(c, apperrors.ErrInvalidParameters)
		}
		eventID := randomSlug("e_")
		effects := eventEffectsInput{}
		if body.Effects != nil {
			effects = *body.Effects
		}
		milestones := body.Milestones
		if milestones == nil {
			milestones = []eventMilestoneInput{}
		}
		active := true
		if body.Active != nil {
			active = *body.Active
		}
		effectsJSON, _ := json.Marshal(effects)
		milestonesJSON, _ := json.Marshal(milestones)
		if _, err := h.DB.Pool.Exec(c.Context(), `
			INSERT INTO app_motobrawl.events (event_id, name, type, starts_at, ends_at, banner, effects, milestones, active)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
			eventID, *body.Name, *body.Type, *body.StartsAt, *body.EndsAt, nullableStr(derefStr(body.Banner)), effectsJSON, milestonesJSON, active); err != nil {
			return response.Fail(c, apperrors.ErrInternal)
		}
		body.EventID = eventID
	} else {
		sets := []string{}
		args := []interface{}{}
		add := func(col string, val interface{}) {
			args = append(args, val)
			sets = append(sets, col+" = $"+strconv.Itoa(len(args)))
		}
		if body.Name != nil {
			add("name", *body.Name)
		}
		if body.Type != nil {
			if !motobrawlEventTypes[*body.Type] {
				return response.Fail(c, apperrors.ErrInvalidParameters)
			}
			add("type", *body.Type)
		}
		if body.StartsAt != nil {
			add("starts_at", *body.StartsAt)
		}
		if body.EndsAt != nil {
			add("ends_at", *body.EndsAt)
		}
		if body.Banner != nil {
			add("banner", nullableStr(*body.Banner))
		}
		if body.Effects != nil {
			effectsJSON, _ := json.Marshal(*body.Effects)
			add("effects", effectsJSON)
		}
		if body.Milestones != nil {
			milestonesJSON, _ := json.Marshal(body.Milestones)
			add("milestones", milestonesJSON)
		}
		if body.Active != nil {
			add("active", *body.Active)
		}
		if len(sets) > 0 {
			args = append(args, body.EventID)
			query := "UPDATE app_motobrawl.events SET " + strings.Join(sets, ", ") + " WHERE event_id = $" + strconv.Itoa(len(args))
			tag, err := h.DB.Pool.Exec(c.Context(), query, args...)
			if err != nil {
				return response.Fail(c, apperrors.ErrInternal)
			}
			if tag.RowsAffected() == 0 {
				return response.Fail(c, apperrors.ErrNotFound)
			}
		}
	}

	var name, evType string
	var startsAt, endsAt time.Time
	if err := h.DB.Pool.QueryRow(c.Context(), `SELECT name, type, starts_at, ends_at FROM app_motobrawl.events WHERE event_id = $1`, body.EventID).Scan(&name, &evType, &startsAt, &endsAt); err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	now := time.Now().UTC()
	status := "active"
	if now.Before(startsAt) {
		status = "upcoming"
	} else if now.After(endsAt) {
		status = "finished"
	}

	claims := claimsFrom(c)
	h.auditLog(c, claims.Email, "MOTO_UPSERT_EVENT", "motobrawl", map[string]interface{}{"event_id": body.EventID})
	return response.Success(c, "Đã lưu sự kiện.", fiber.Map{"event_id": body.EventID, "name": name, "type": evType, "status": status})
}

// SendMotobrawlMail — ADMIN_SEND_MAIL (55): gửi thư cho "all" hoặc danh sách username.
func (h *Handlers) SendMotobrawlMail(c *fiber.Ctx) error {
	if aerr := requireMotobrawl(c); aerr != nil {
		return response.Fail(c, aerr)
	}
	var body struct {
		To        string          `json:"to"`
		Title     string          `json:"title"`
		Body      string          `json:"body"`
		Coins     int64           `json:"coins"`
		Items     []giveItemEntry `json:"items"`
		ExpiresAt *time.Time      `json:"expires_at"`
	}
	if err := c.BodyParser(&body); err != nil {
		return response.Fail(c, apperrors.ErrInvalidJSON)
	}
	if body.To == "" || strings.TrimSpace(body.Title) == "" || len(body.Title) > 80 || body.Coins < 0 || body.Coins > 1000000000 || len(body.Items) > 20 {
		return response.Fail(c, apperrors.ErrInvalidParameters)
	}
	codes := make([]string, 0, len(body.Items))
	for _, it := range body.Items {
		codes = append(codes, it.ItemCode)
	}
	if aerr := motobrawlItemsExist(h, c, codes); aerr != nil {
		return response.Fail(c, aerr)
	}
	expiresAt := time.Now().UTC().AddDate(0, 0, 30)
	if body.ExpiresAt != nil {
		expiresAt = *body.ExpiresAt
	}
	itemsJSON, _ := json.Marshal(body.Items)
	batchID := randomUUID()

	var recipients int64
	if strings.TrimSpace(body.To) == "all" {
		tag, err := h.DB.Pool.Exec(c.Context(), `
			INSERT INTO app_motobrawl.mails (batch_id, user_id, title, body, coins, items, source, expires_at, created_by)
			SELECT $1, id, $2, $3, $4, $5, 'admin', $6, $7 FROM app_motobrawl.users WHERE deleted_at IS NULL`,
			batchID, body.Title, nullableStr(body.Body), body.Coins, itemsJSON, expiresAt, claimsFrom(c).Email)
		if err != nil {
			return response.Fail(c, apperrors.ErrInternal)
		}
		recipients = tag.RowsAffected()
	} else {
		usernames := uniqueStrings(strings.Split(body.To, ","))
		if len(usernames) > 200 {
			return response.Fail(c, apperrors.ErrInvalidParameters)
		}
		tx, err := h.DB.Pool.Begin(c.Context())
		if err != nil {
			return response.Fail(c, apperrors.ErrInternal)
		}
		defer tx.Rollback(c.Context())
		for _, raw := range usernames {
			uname := strings.TrimSpace(raw)
			if uname == "" {
				continue
			}
			var userID string
			if err := tx.QueryRow(c.Context(), `SELECT id FROM app_motobrawl.users WHERE username_lower = LOWER($1)`, uname).Scan(&userID); err != nil {
				if err == pgx.ErrNoRows {
					return response.Fail(c, errMotobrawlUserNotFound)
				}
				return response.Fail(c, apperrors.ErrInternal)
			}
			if _, err := tx.Exec(c.Context(), `
				INSERT INTO app_motobrawl.mails (batch_id, user_id, title, body, coins, items, source, expires_at, created_by)
				VALUES ($1,$2,$3,$4,$5,$6,'admin',$7,$8)`,
				batchID, userID, body.Title, nullableStr(body.Body), body.Coins, itemsJSON, expiresAt, claimsFrom(c).Email); err != nil {
				return response.Fail(c, apperrors.ErrInternal)
			}
			recipients++
		}
		if err := tx.Commit(c.Context()); err != nil {
			return response.Fail(c, apperrors.ErrInternal)
		}
	}

	claims := claimsFrom(c)
	h.auditLog(c, claims.Email, "MOTO_SEND_MAIL", "motobrawl", map[string]interface{}{"to": body.To, "recipients": recipients, "title": body.Title})
	return response.Created(c, "Đã gửi thư.", fiber.Map{"mail_batch_id": batchID, "recipients": recipients})
}
