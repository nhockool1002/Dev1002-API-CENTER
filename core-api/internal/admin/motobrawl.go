// Package admin (motobrawl.go) — "Quản trị" (CMS) riêng cho app motobrawl, theo yêu cầu
// người dùng 2026-12-05: CRUD vật phẩm (items), điều chỉnh xu (coins) và quản lý người
// dùng/quyền (is_admin) — hiển thị trong admin-ui dưới tab "Quản trị" của ứng dụng motobrawl,
// dùng CHUNG cơ chế đăng nhập/RBAC của Admin Dashboard (core.admin_users, RequireAppScope +
// Super Admin/App Manager cho thao tác ghi) — KHÔNG liên quan tới tài khoản "admin" trong
// chính game (app_motobrawl.users, is_admin — chỉ dùng cho cheat:true + ADMIN_RESET_ALL_DATA,
// xem internal/workspaces/motobrawl/admin.go).
//
// Khác với Data Browser (data.go) vốn generic cho MỌI app qua information_schema, các handler
// ở đây biết trước đúng cấu trúc bảng items/users/wallets của motobrawl nên viết SQL trực tiếp
// (có kiểm tra app_code == "motobrawl" ở đầu mỗi handler) để có form/validate đúng nghiệp vụ
// (loại vật phẩm, lý do cộng/trừ xu...) thay vì chỉnh sửa ô dữ liệu thô.
package admin

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/response"
	"dev1002-api-center/core-api/internal/workspaces"
)

var motobrawlItemTypes = map[string]bool{
	"bike": true, "char": true, "weapon": true, "gear": true, "supply": true,
	"upgrade": true, "paint": true, "suit": true, "dash": true,
}

func requireMotobrawl(c *fiber.Ctx) *apperrors.AppError {
	if c.Params("app_code") != "motobrawl" {
		return apperrors.ErrNotFound
	}
	return nil
}

func jsonbArg(v interface{}) interface{} {
	if v == nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}

// ListMotobrawlItems — SCR Quản trị: toàn bộ danh mục vật phẩm (không phân trang, ~80 dòng).
func (h *Handlers) ListMotobrawlItems(c *fiber.Ctx) error {
	if aerr := requireMotobrawl(c); aerr != nil {
		return response.Fail(c, aerr)
	}
	rows, err := h.DB.Pool.Query(c.Context(), `
		SELECT item_code, type, name, price, level_prices, sell_price, stackable, max_level,
		       stock, sellable, starter, active, purchasable, sort_order, meta
		FROM app_motobrawl.items ORDER BY type, sort_order, item_code`)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	items, err := pgx.CollectRows(rows, pgx.RowToMap)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	return response.Success(c, "Danh mục vật phẩm Moto Brawl.", fiber.Map{"items": items})
}

type itemPayload struct {
	ItemCode    *string      `json:"item_code"`
	Type        *string      `json:"type"`
	Name        *string      `json:"name"`
	Price       *int64       `json:"price"`
	LevelPrices *interface{} `json:"level_prices"`
	SellPrice   *int64       `json:"sell_price"`
	Stackable   *bool        `json:"stackable"`
	MaxLevel    *int         `json:"max_level"`
	Stock       *interface{} `json:"stock"`
	Sellable    *bool        `json:"sellable"`
	Starter     *bool        `json:"starter"`
	Active      *bool        `json:"active"`
	Purchasable *bool        `json:"purchasable"`
	SortOrder   *int         `json:"sort_order"`
	Meta        *interface{} `json:"meta"`
}

// CreateMotobrawlItem — thêm vật phẩm mới vào danh mục.
func (h *Handlers) CreateMotobrawlItem(c *fiber.Ctx) error {
	if aerr := requireMotobrawl(c); aerr != nil {
		return response.Fail(c, aerr)
	}
	var p itemPayload
	if err := c.BodyParser(&p); err != nil {
		return response.Fail(c, apperrors.ErrInvalidJSON)
	}
	if p.ItemCode == nil || *p.ItemCode == "" || p.Type == nil || *p.Type == "" || p.Name == nil || *p.Name == "" || p.Price == nil {
		return response.Fail(c, apperrors.ErrInvalidParameters)
	}
	if !motobrawlItemTypes[*p.Type] {
		return response.Fail(c, apperrors.New(422, "VAL_INVALID_PARAMETERS", "type không hợp lệ."))
	}

	sellPrice := int64(0)
	if p.SellPrice != nil {
		sellPrice = *p.SellPrice
	}
	stackable := false
	if p.Stackable != nil {
		stackable = *p.Stackable
	}
	maxLevel := 0
	if p.MaxLevel != nil {
		maxLevel = *p.MaxLevel
	}
	sellable := true
	if p.Sellable != nil {
		sellable = *p.Sellable
	}
	active := true
	if p.Active != nil {
		active = *p.Active
	}
	starter := false
	if p.Starter != nil {
		starter = *p.Starter
	}
	purchasable := true
	if p.Purchasable != nil {
		purchasable = *p.Purchasable
	}
	sortOrder := 0
	if p.SortOrder != nil {
		sortOrder = *p.SortOrder
	}
	var stock interface{}
	if p.Stock != nil {
		stock = *p.Stock
	}
	var levelPrices interface{}
	if p.LevelPrices != nil {
		levelPrices = jsonbArg(*p.LevelPrices)
	}
	var meta interface{}
	if p.Meta != nil {
		meta = jsonbArg(*p.Meta)
	}

	_, err := h.DB.Pool.Exec(c.Context(), `
		INSERT INTO app_motobrawl.items
			(item_code, type, name, price, level_prices, sell_price, stackable, max_level, stock, sellable, starter, active, purchasable, sort_order, meta)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
		*p.ItemCode, *p.Type, *p.Name, *p.Price, levelPrices, sellPrice, stackable, maxLevel, stock, sellable, starter, active, purchasable, sortOrder, meta)
	if err != nil {
		if workspaces.IsUniqueViolation(err) {
			return response.Fail(c, apperrors.New(409, "MOTO_ITEM_EXISTS", "item_code này đã tồn tại."))
		}
		return response.Fail(c, apperrors.ErrInternal)
	}
	h.auditLog(c, claimsFrom(c).Email, "MOTO_CREATE_ITEM", "motobrawl", map[string]interface{}{"item_code": *p.ItemCode})
	return response.Created(c, "Đã tạo vật phẩm.", fiber.Map{"item_code": *p.ItemCode})
}

// UpdateMotobrawlItem — sửa 1 phần thuộc tính của vật phẩm (chỉ field có mặt trong body).
func (h *Handlers) UpdateMotobrawlItem(c *fiber.Ctx) error {
	if aerr := requireMotobrawl(c); aerr != nil {
		return response.Fail(c, aerr)
	}
	itemCode := c.Params("item_code")
	var p itemPayload
	if err := c.BodyParser(&p); err != nil {
		return response.Fail(c, apperrors.ErrInvalidJSON)
	}
	if p.Type != nil && !motobrawlItemTypes[*p.Type] {
		return response.Fail(c, apperrors.New(422, "VAL_INVALID_PARAMETERS", "type không hợp lệ."))
	}

	sets := []string{}
	args := []interface{}{}
	add := func(col string, val interface{}) {
		args = append(args, val)
		sets = append(sets, col+" = $"+strconv.Itoa(len(args)))
	}
	if p.Type != nil {
		add("type", *p.Type)
	}
	if p.Name != nil {
		add("name", *p.Name)
	}
	if p.Price != nil {
		add("price", *p.Price)
	}
	if p.LevelPrices != nil {
		add("level_prices", jsonbArg(*p.LevelPrices))
	}
	if p.SellPrice != nil {
		add("sell_price", *p.SellPrice)
	}
	if p.Stackable != nil {
		add("stackable", *p.Stackable)
	}
	if p.MaxLevel != nil {
		add("max_level", *p.MaxLevel)
	}
	if p.Stock != nil {
		add("stock", *p.Stock)
	}
	if p.Sellable != nil {
		add("sellable", *p.Sellable)
	}
	if p.Starter != nil {
		add("starter", *p.Starter)
	}
	if p.Active != nil {
		add("active", *p.Active)
	}
	if p.Purchasable != nil {
		add("purchasable", *p.Purchasable)
	}
	if p.SortOrder != nil {
		add("sort_order", *p.SortOrder)
	}
	if p.Meta != nil {
		add("meta", jsonbArg(*p.Meta))
	}
	if len(sets) == 0 {
		return response.Fail(c, apperrors.ErrInvalidParameters)
	}

	args = append(args, itemCode)
	query := "UPDATE app_motobrawl.items SET " + strings.Join(sets, ", ") + ", updated_at = NOW() WHERE item_code = $" + strconv.Itoa(len(args))
	tag, err := h.DB.Pool.Exec(c.Context(), query, args...)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	if tag.RowsAffected() == 0 {
		return response.Fail(c, apperrors.ErrNotFound)
	}
	h.auditLog(c, claimsFrom(c).Email, "MOTO_UPDATE_ITEM", "motobrawl", map[string]interface{}{"item_code": itemCode})
	return response.Success(c, "Đã cập nhật vật phẩm.", fiber.Map{"item_code": itemCode})
}

// DeleteMotobrawlItem — xoá vật phẩm khỏi danh mục (chặn nếu đang được người chơi sở hữu/trang bị).
func (h *Handlers) DeleteMotobrawlItem(c *fiber.Ctx) error {
	if aerr := requireMotobrawl(c); aerr != nil {
		return response.Fail(c, aerr)
	}
	itemCode := c.Params("item_code")
	tag, err := h.DB.Pool.Exec(c.Context(), `DELETE FROM app_motobrawl.items WHERE item_code = $1`, itemCode)
	if err != nil {
		if workspaces.IsForeignKeyViolation(err) {
			return response.Fail(c, apperrors.New(409, "MOTO_ITEM_IN_USE", "Vật phẩm đang được người chơi sở hữu/trang bị — hãy đặt active=false thay vì xoá."))
		}
		return response.Fail(c, apperrors.ErrInternal)
	}
	if tag.RowsAffected() == 0 {
		return response.Fail(c, apperrors.ErrNotFound)
	}
	h.auditLog(c, claimsFrom(c).Email, "MOTO_DELETE_ITEM", "motobrawl", map[string]interface{}{"item_code": itemCode})
	return response.Success(c, "Đã xoá vật phẩm.", fiber.Map{"item_code": itemCode})
}

// ListMotobrawlUsers — SCR Quản trị: danh sách người chơi + số xu + quyền is_admin, phân
// trang + tìm theo username/email.
func (h *Handlers) ListMotobrawlUsers(c *fiber.Ctx) error {
	if aerr := requireMotobrawl(c); aerr != nil {
		return response.Fail(c, aerr)
	}
	page := c.QueryInt("page", 1)
	if page < 1 {
		page = 1
	}
	limit := c.QueryInt("limit", 50)
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := c.Query("q")
	status := c.Query("status")

	var total int64
	if err := h.DB.Pool.QueryRow(c.Context(), `
		SELECT COUNT(*) FROM app_motobrawl.users u
		WHERE ($1 = '' OR u.username_lower ILIKE '%'||$1||'%' OR u.email_lower ILIKE '%'||$1||'%' OR u.display_name ILIKE '%'||$1||'%')
		  AND ($2 = '' OR ($2 = 'locked' AND u.locked_at IS NOT NULL) OR ($2 = 'active' AND u.locked_at IS NULL))`, q, status).Scan(&total); err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}

	rows, err := h.DB.Pool.Query(c.Context(), `
		SELECT u.id, COALESCE(u.username,''), COALESCE(u.email,''), COALESCE(u.display_name,''),
		       u.is_admin, u.locked_at, u.created_at, u.last_login_at, COALESCE(w.coins, 0)
		FROM app_motobrawl.users u
		LEFT JOIN app_motobrawl.wallets w ON w.user_id = u.id
		WHERE ($1 = '' OR u.username_lower ILIKE '%'||$1||'%' OR u.email_lower ILIKE '%'||$1||'%' OR u.display_name ILIKE '%'||$1||'%')
		  AND ($2 = '' OR ($2 = 'locked' AND u.locked_at IS NOT NULL) OR ($2 = 'active' AND u.locked_at IS NULL))
		ORDER BY u.created_at DESC LIMIT $3 OFFSET $4`, q, status, limit, (page-1)*limit)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	defer rows.Close()

	users := []fiber.Map{}
	for rows.Next() {
		var id, username, email, displayName string
		var isAdmin bool
		var lockedAt, createdAt, lastLoginAt interface{}
		var coins int64
		if err := rows.Scan(&id, &username, &email, &displayName, &isAdmin, &lockedAt, &createdAt, &lastLoginAt, &coins); err != nil {
			return response.Fail(c, apperrors.ErrInternal)
		}
		userStatus := "active"
		if lockedAt != nil {
			userStatus = "locked"
		}
		users = append(users, fiber.Map{
			"id": id, "username": username, "email": email, "display_name": displayName,
			"is_admin": isAdmin, "status": userStatus, "locked_at": lockedAt, "created_at": createdAt,
			"last_login_at": lastLoginAt, "coins": coins,
		})
	}
	return response.Success(c, "Danh sách người chơi Moto Brawl.", fiber.Map{
		"users": users, "total": total, "page": page, "limit": limit,
	})
}

// AdjustMotobrawlUserCoins — cộng/trừ xu trực tiếp cho 1 người chơi (reason='admin' trong coin_transactions).
func (h *Handlers) AdjustMotobrawlUserCoins(c *fiber.Ctx) error {
	if aerr := requireMotobrawl(c); aerr != nil {
		return response.Fail(c, aerr)
	}
	userID := c.Params("user_id")
	var body struct {
		Delta int64  `json:"delta"`
		Note  string `json:"note"`
	}
	if err := c.BodyParser(&body); err != nil {
		return response.Fail(c, apperrors.ErrInvalidJSON)
	}
	if body.Delta == 0 {
		return response.Fail(c, apperrors.New(422, "VAL_INVALID_PARAMETERS", "delta phải khác 0."))
	}
	if len(body.Note) < 3 || len(body.Note) > 200 {
		return response.Fail(c, apperrors.New(422, "VAL_INVALID_PARAMETERS", "note bắt buộc, 3-200 ký tự."))
	}

	tx, err := h.DB.Pool.Begin(c.Context())
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	defer tx.Rollback(c.Context())

	var coins int64
	if err := tx.QueryRow(c.Context(), `SELECT coins FROM app_motobrawl.wallets WHERE user_id = $1 FOR UPDATE`, userID).Scan(&coins); err != nil {
		return response.Fail(c, apperrors.ErrNotFound)
	}
	newCoins := coins + body.Delta
	if newCoins < 0 {
		return response.Fail(c, apperrors.New(409, "MOTO_COINS_NEGATIVE", "Số xu sau khi trừ không được âm."))
	}
	if _, err := tx.Exec(c.Context(), `UPDATE app_motobrawl.wallets SET coins = $1, updated_at = NOW() WHERE user_id = $2`, newCoins, userID); err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	if _, err := tx.Exec(c.Context(), `
		INSERT INTO app_motobrawl.coin_transactions (user_id, delta, balance_after, reason) VALUES ($1,$2,$3,'admin')`,
		userID, body.Delta, newCoins); err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	if err := tx.Commit(c.Context()); err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	h.auditLog(c, claimsFrom(c).Email, "MOTO_ADJUST_COINS", "motobrawl", map[string]interface{}{
		"user_id": userID, "delta": body.Delta, "note": body.Note,
	})
	return response.Success(c, "Đã điều chỉnh xu.", fiber.Map{"coins": newCoins, "delta": body.Delta})
}

// SetMotobrawlUserAdmin — bật/tắt quyền is_admin cho 1 người chơi (cheat:true + được gọi
// ADMIN_RESET_ALL_DATA, xem internal/workspaces/motobrawl/admin.go và progress.go).
func (h *Handlers) SetMotobrawlUserAdmin(c *fiber.Ctx) error {
	if aerr := requireMotobrawl(c); aerr != nil {
		return response.Fail(c, aerr)
	}
	userID := c.Params("user_id")
	var body struct {
		IsAdmin *bool `json:"is_admin"`
	}
	if err := c.BodyParser(&body); err != nil || body.IsAdmin == nil {
		return response.Fail(c, apperrors.ErrInvalidParameters)
	}
	tag, err := h.DB.Pool.Exec(c.Context(), `UPDATE app_motobrawl.users SET is_admin = $1 WHERE id = $2`, *body.IsAdmin, userID)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	if tag.RowsAffected() == 0 {
		return response.Fail(c, apperrors.ErrNotFound)
	}
	h.auditLog(c, claimsFrom(c).Email, "MOTO_SET_USER_ADMIN", "motobrawl", map[string]interface{}{"user_id": userID, "is_admin": *body.IsAdmin})
	return response.Success(c, "Đã cập nhật quyền.", fiber.Map{"user_id": userID, "is_admin": *body.IsAdmin})
}
