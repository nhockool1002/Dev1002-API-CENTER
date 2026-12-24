// Package gamecongthanh (wallet.go) — GET_WALLET, CLAIM_GRANT (API 10-11). Kim Ngân (premium
// currency) chỉ tăng qua top-up/event/admin, không bao giờ qua chơi game — CLAIM_GRANT phải
// idempotent dưới gọi đồng thời/lặp lại: khoá đúng 1 dòng wallet_grants bằng SELECT ... FOR
// UPDATE rồi kiểm tra status TRONG transaction, không tính idempotency ở tầng ứng dụng.
package gamecongthanh

import (
	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_WALLET", HTTPMethod: "GET", RoutePath: "/wallet",
		Description: "Số dư Kim Ngân + danh sách quà đang chờ nhận (pending grants).",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{
			"kim_ngan": 150, "pending_grants": []interface{}{
				map[string]interface{}{"id": "uuid", "kim_ngan": 100, "reason": "Nạp lần đầu", "source": "topup", "created_at": "2026-12-24T16:00:00Z"},
			},
			"inventory": map[string]interface{}{"identity_token": 1},
		},
		Changelog: []workspaces.ChangelogEntry{
			{Version: "1.0.0", Date: "2026-12-24", Note: "Khởi tạo lấy ví."},
			{Version: "1.1.0", Date: "2026-12-24", Note: "Thêm inventory (batch 2) để game hiện đúng số identity_token sau khi đăng nhập ở máy khác."},
		},
		Handler: handleGetWallet,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "CLAIM_GRANT", HTTPMethod: "POST", RoutePath: "/wallet/grants/claim",
		Description: "Nhận 1 quà Kim Ngân đang chờ vào số dư. Idempotent — nhận lại quà đã nhận không bị cộng 2 lần.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "grant_id", In: "body", Type: "string", Required: true},
		},
		SuccessSample: map[string]interface{}{
			"kim_ngan": 250, "claimed": map[string]interface{}{"id": "uuid", "kim_ngan": 100, "reason": "Nạp lần đầu"},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "CITADEL_GRANT_NOT_FOUND", HTTPStatus: 404, Message: "Không tìm thấy quà này."},
			{Code: "CITADEL_GRANT_ALREADY_CLAIMED", HTTPStatus: 409, Message: "Quà này đã được nhận trước đó."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-24", Note: "Khởi tạo nhận quà Kim Ngân."}},
		Handler:   handleClaimGrant,
	})
}

func handleGetWallet(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)

	var kimNgan int64
	if err := tx.QueryRow(c.Context(), `SELECT kim_ngan FROM wallets WHERE user_id = $1`, userID).Scan(&kimNgan); err != nil && err != pgx.ErrNoRows {
		return nil, apperrors.ErrInternal
	}

	rows, err := tx.Query(c.Context(), `
		SELECT id, kim_ngan, reason, source, created_at FROM wallet_grants
		WHERE user_id = $1 AND status = 'pending' ORDER BY created_at`, userID)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	pending := []map[string]interface{}{}
	for rows.Next() {
		var id, reason, source string
		var grantKimNgan int64
		var createdAt interface{}
		if err := rows.Scan(&id, &grantKimNgan, &reason, &source, &createdAt); err != nil {
			return nil, apperrors.ErrInternal
		}
		pending = append(pending, map[string]interface{}{
			"id": id, "kim_ngan": grantKimNgan, "reason": reason, "source": source, "created_at": createdAt,
		})
	}
	invRows, err := tx.Query(c.Context(), `SELECT item, qty FROM premium_inventory WHERE user_id = $1 AND qty > 0`, userID)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer invRows.Close()
	inventory := map[string]interface{}{}
	for invRows.Next() {
		var item string
		var qty int
		if err := invRows.Scan(&item, &qty); err != nil {
			return nil, apperrors.ErrInternal
		}
		inventory[item] = qty
	}

	return map[string]interface{}{"kim_ngan": kimNgan, "pending_grants": pending, "inventory": inventory}, nil
}

func handleClaimGrant(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	grantID := stringField(body, "grant_id")

	var grantKimNgan int64
	var reason, status string
	err := tx.QueryRow(c.Context(),
		`SELECT kim_ngan, reason, status FROM wallet_grants WHERE id = $1 AND user_id = $2 FOR UPDATE`,
		grantID, userID).Scan(&grantKimNgan, &reason, &status)
	if err != nil {
		return nil, apperrors.New(404, "CITADEL_GRANT_NOT_FOUND", "Không tìm thấy quà này.")
	}
	if !canClaimGrant(status) {
		return nil, apperrors.New(409, "CITADEL_GRANT_ALREADY_CLAIMED", "Quà này đã được nhận trước đó.")
	}

	if _, err := tx.Exec(c.Context(),
		`UPDATE wallet_grants SET status = 'claimed', claimed_at = NOW() WHERE id = $1`, grantID); err != nil {
		return nil, apperrors.ErrInternal
	}
	var newBalance int64
	row := tx.QueryRow(c.Context(), `
		INSERT INTO wallets (user_id, kim_ngan) VALUES ($1, $2)
		ON CONFLICT (user_id) DO UPDATE SET kim_ngan = wallets.kim_ngan + $2, updated_at = NOW()
		RETURNING kim_ngan`, userID, grantKimNgan)
	if err := row.Scan(&newBalance); err != nil {
		return nil, apperrors.ErrInternal
	}

	return map[string]interface{}{
		"kim_ngan": newBalance,
		"claimed":  map[string]interface{}{"id": grantID, "kim_ngan": grantKimNgan, "reason": reason},
	}, nil
}

// canClaimGrant: chỉ grant đang "pending" mới nhận được — tách hàm thuần để unit test không
// cần DB (idempotency thật sự được đảm bảo bởi FOR UPDATE + kiểm tra status trong transaction).
func canClaimGrant(status string) bool {
	return status == "pending"
}
