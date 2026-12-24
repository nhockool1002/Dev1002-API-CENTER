// Package admin (gamecongthanh.go) — "Quản trị" (CMS) riêng cho app gamecongthanh, theo đúng
// Order Format API 14 (ADMIN_GRANT_KIM_NGAN): "CMS-only — never called from the game client" —
// đặt ở đây (control-plane, RBAC core.admin_users) thay vì endpoint công khai qua Gateway, theo
// đúng cách motobrawl đã làm cho CMS của nó (xem motobrawl.go) — tìm người chơi, xem số dư +
// lịch sử quà, cấp quà Kim Ngân (chờ người chơi tự CLAIM_GRANT trong game).
package admin

import (
	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/response"
)

var gameCongThanhGrantSources = map[string]bool{"topup": true, "event": true, "admin": true}

func requireGameCongThanh(c *fiber.Ctx) *apperrors.AppError {
	if c.Params("app_code") != "gamecongthanh" {
		return apperrors.ErrNotFound
	}
	return nil
}

// ListGameCongThanhPlayers — tìm người chơi theo username/email/display_name, kèm số dư Kim Ngân.
func (h *Handlers) ListGameCongThanhPlayers(c *fiber.Ctx) error {
	if aerr := requireGameCongThanh(c); aerr != nil {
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

	var total int64
	if err := h.DB.Pool.QueryRow(c.Context(), `
		SELECT COUNT(*) FROM app_gamecongthanh.users u
		WHERE ($1 = '' OR u.username_lower ILIKE '%'||$1||'%' OR u.email_lower ILIKE '%'||$1||'%' OR u.display_name ILIKE '%'||$1||'%')`,
		q).Scan(&total); err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}

	rows, err := h.DB.Pool.Query(c.Context(), `
		SELECT u.id, COALESCE(u.username,''), COALESCE(u.email,''), COALESCE(u.display_name,''),
		       u.locked_at, u.created_at, COALESCE(w.kim_ngan, 0)
		FROM app_gamecongthanh.users u
		LEFT JOIN app_gamecongthanh.wallets w ON w.user_id = u.id
		WHERE ($1 = '' OR u.username_lower ILIKE '%'||$1||'%' OR u.email_lower ILIKE '%'||$1||'%' OR u.display_name ILIKE '%'||$1||'%')
		ORDER BY u.created_at DESC LIMIT $2 OFFSET $3`, q, limit, (page-1)*limit)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	defer rows.Close()

	players := []fiber.Map{}
	for rows.Next() {
		var id, username, email, displayName string
		var lockedAt, createdAt interface{}
		var kimNgan int64
		if err := rows.Scan(&id, &username, &email, &displayName, &lockedAt, &createdAt, &kimNgan); err != nil {
			return response.Fail(c, apperrors.ErrInternal)
		}
		status := "active"
		if lockedAt != nil {
			status = "locked"
		}
		players = append(players, fiber.Map{
			"id": id, "username": username, "email": email, "display_name": displayName,
			"status": status, "created_at": createdAt, "kim_ngan": kimNgan,
		})
	}
	return response.Success(c, "Danh sách người chơi Game Công Thành.", fiber.Map{
		"players": players, "total": total, "page": page, "limit": limit,
	})
}

// GetGameCongThanhPlayerDetail — số dư + lịch sử quà (pending/claimed) của 1 người chơi.
func (h *Handlers) GetGameCongThanhPlayerDetail(c *fiber.Ctx) error {
	if aerr := requireGameCongThanh(c); aerr != nil {
		return response.Fail(c, aerr)
	}
	userID := c.Query("user_id")

	var kimNgan int64
	err := h.DB.Pool.QueryRow(c.Context(), `SELECT COALESCE(kim_ngan,0) FROM app_gamecongthanh.wallets WHERE user_id = $1`, userID).Scan(&kimNgan)
	if err != nil && err != pgx.ErrNoRows {
		return response.Fail(c, apperrors.ErrInternal)
	}

	rows, err := h.DB.Pool.Query(c.Context(), `
		SELECT id, kim_ngan, reason, source, status, created_at, claimed_at
		FROM app_gamecongthanh.wallet_grants WHERE user_id = $1 ORDER BY created_at DESC LIMIT 100`, userID)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	defer rows.Close()

	grants := []fiber.Map{}
	for rows.Next() {
		var id, reason, source, status string
		var grantKimNgan int64
		var createdAt, claimedAt interface{}
		if err := rows.Scan(&id, &grantKimNgan, &reason, &source, &status, &createdAt, &claimedAt); err != nil {
			return response.Fail(c, apperrors.ErrInternal)
		}
		grants = append(grants, fiber.Map{
			"id": id, "kim_ngan": grantKimNgan, "reason": reason, "source": source,
			"status": status, "created_at": createdAt, "claimed_at": claimedAt,
		})
	}
	return response.Success(c, "Hồ sơ người chơi Game Công Thành.", fiber.Map{"kim_ngan": kimNgan, "grants": grants})
}

// GrantGameCongThanhKimNgan — API 14 ADMIN_GRANT_KIM_NGAN: tạo 1 quà Kim Ngân đang chờ (người
// chơi tự CLAIM_GRANT trong game để nhận vào số dư).
func (h *Handlers) GrantGameCongThanhKimNgan(c *fiber.Ctx) error {
	if aerr := requireGameCongThanh(c); aerr != nil {
		return response.Fail(c, aerr)
	}
	var body struct {
		UserID  string `json:"user_id"`
		KimNgan int64  `json:"kim_ngan"`
		Reason  string `json:"reason"`
		Source  string `json:"source"`
	}
	if err := c.BodyParser(&body); err != nil {
		return response.Fail(c, apperrors.ErrInvalidJSON)
	}
	if body.UserID == "" || body.KimNgan < 1 || body.KimNgan > 100000 ||
		len(body.Reason) < 1 || len(body.Reason) > 120 || !gameCongThanhGrantSources[body.Source] {
		return response.Fail(c, apperrors.ErrInvalidParameters)
	}

	var exists bool
	if err := h.DB.Pool.QueryRow(c.Context(), `SELECT EXISTS(SELECT 1 FROM app_gamecongthanh.users WHERE id = $1)`, body.UserID).Scan(&exists); err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	if !exists {
		return response.Fail(c, apperrors.ErrNotFound)
	}

	var grant fiber.Map
	row := h.DB.Pool.QueryRow(c.Context(), `
		INSERT INTO app_gamecongthanh.wallet_grants (user_id, kim_ngan, reason, source)
		VALUES ($1,$2,$3,$4) RETURNING id, user_id, kim_ngan, reason, source, created_at`,
		body.UserID, body.KimNgan, body.Reason, body.Source)
	var id, userID, reason, source string
	var kimNgan int64
	var createdAt interface{}
	if err := row.Scan(&id, &userID, &kimNgan, &reason, &source, &createdAt); err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	grant = fiber.Map{"id": id, "user_id": userID, "kim_ngan": kimNgan, "reason": reason, "source": source, "created_at": createdAt}

	h.auditLog(c, claimsFrom(c).Email, "GAMECONGTHANH_GRANT_KIM_NGAN", "gamecongthanh", map[string]interface{}{
		"user_id": body.UserID, "kim_ngan": body.KimNgan, "reason": body.Reason, "source": body.Source,
	})
	return response.Created(c, "Đã cấp quà Kim Ngân.", fiber.Map{"grant": grant})
}
