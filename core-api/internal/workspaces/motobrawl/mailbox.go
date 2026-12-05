// Package motobrawl (mailbox.go) — Nhóm Hộp thư: GET_MAILBOX, CLAIM_MAIL (29-30 trong
// motobrawl_api_orders_batch2.md). Thư được tạo bởi ADMIN_GIVE_ITEM/ADMIN_SEND_MAIL
// (internal/admin/motobrawl.go) — người chơi chỉ xem và nhận ở đây.
package motobrawl

import (
	"encoding/json"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

const maxMailboxRows = 50

var (
	errMailNotFound       = apperrors.New(404, "MOTO_MAIL_NOT_FOUND", "Không tìm thấy thư.")
	errMailAlreadyClaimed = apperrors.New(409, "MOTO_MAIL_ALREADY_CLAIMED", "Bạn đã nhận thư này rồi.")
	errMailExpired        = apperrors.New(410, "MOTO_MAIL_EXPIRED", "Thư đã hết hạn.")
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_MAILBOX", HTTPMethod: "GET", RoutePath: "/mailbox",
		Description: "Hộp thư của người chơi: quà từ quản trị, thưởng giải đấu/sự kiện, thông báo bù lỗi.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "status", In: "query", Type: "string", Enum: []string{"unclaimed", "all"}},
		},
		SuccessSample: map[string]interface{}{
			"unclaimed": 1,
			"mails": []interface{}{map[string]interface{}{
				"mail_id": "uuid", "title": "Quà bù bảo trì", "body": "Cảm ơn bạn đã chờ.", "coins": 500,
				"items":   []interface{}{map[string]interface{}{"item_code": "sayain", "qty": 2}},
				"claimed": false, "expires_at": "2026-12-31T16:59:59Z", "created_at": "2026-12-05T08:00:00Z",
			}},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo hộp thư."}},
		Handler:   handleGetMailbox,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "CLAIM_MAIL", HTTPMethod: "POST", RoutePath: "/mailbox/claim",
		Description: "Nhận xu và vật phẩm đính kèm của một thư trong một giao dịch, rồi đánh dấu thư đã nhận.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "mail_id", In: "body", Type: "string", Required: true},
		},
		SuccessSample: map[string]interface{}{
			"coins": 13000, "items": []interface{}{map[string]interface{}{"item_code": "sayain", "type": "supply", "qty": 4, "level": 0}},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_MAIL_NOT_FOUND", HTTPStatus: 404, Message: "Không tìm thấy thư."},
			{Code: "MOTO_MAIL_ALREADY_CLAIMED", HTTPStatus: 409, Message: "Bạn đã nhận thư này rồi."},
			{Code: "MOTO_MAIL_EXPIRED", HTTPStatus: 410, Message: "Thư đã hết hạn."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo nhận thư."}},
		Handler:   handleClaimMail,
	})
}

func handleGetMailbox(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	status := c.Query("status", "unclaimed")

	rows, err := tx.Query(c.Context(), `
		SELECT id, title, body, coins, items, claimed_at, expires_at, created_at FROM mails
		WHERE user_id = $1 AND expires_at > NOW() AND ($2 = 'all' OR claimed_at IS NULL)
		ORDER BY created_at DESC LIMIT $3`, userID, status, maxMailboxRows)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	mails := []map[string]interface{}{}
	unclaimed := 0
	for rows.Next() {
		var id, title string
		var bodyText *string
		var coins int64
		var itemsRaw []byte
		var claimedAt *time.Time
		var expiresAt, createdAt interface{}
		if err := rows.Scan(&id, &title, &bodyText, &coins, &itemsRaw, &claimedAt, &expiresAt, &createdAt); err != nil {
			return nil, apperrors.ErrInternal
		}
		var items []interface{}
		_ = json.Unmarshal(itemsRaw, &items)
		claimed := claimedAt != nil
		if !claimed {
			unclaimed++
		}
		mails = append(mails, map[string]interface{}{
			"mail_id": id, "title": title, "body": bodyText, "coins": coins, "items": items,
			"claimed": claimed, "expires_at": expiresAt, "created_at": createdAt,
		})
	}

	return map[string]interface{}{"unclaimed": unclaimed, "mails": mails}, nil
}

func handleClaimMail(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	mailID := stringField(body, "mail_id")

	var coins int64
	var itemsRaw []byte
	var claimedAt *time.Time
	var expiresAt time.Time
	row := tx.QueryRow(c.Context(), `SELECT coins, items, claimed_at, expires_at FROM mails WHERE id = $1 AND user_id = $2`, mailID, userID)
	if err := row.Scan(&coins, &itemsRaw, &claimedAt, &expiresAt); err != nil {
		if err == pgx.ErrNoRows {
			return nil, errMailNotFound
		}
		return nil, apperrors.ErrInternal
	}
	if claimedAt != nil {
		return nil, errMailAlreadyClaimed
	}
	if time.Now().After(expiresAt) {
		return nil, errMailExpired
	}

	tag, err := tx.Exec(c.Context(), `UPDATE mails SET claimed_at = NOW() WHERE id = $1 AND claimed_at IS NULL`, mailID)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	if tag.RowsAffected() == 0 {
		return nil, errMailAlreadyClaimed
	}

	var rawItems []interface{}
	_ = json.Unmarshal(itemsRaw, &rawItems)
	items := parseRewardItems(rawItems)

	newCoins, _, resultItems, aerr := grantReward(c, tx, userID, "mail", "mail", coins, items)
	if aerr != nil {
		return nil, aerr
	}
	return map[string]interface{}{"coins": newCoins, "items": resultItems}, nil
}
