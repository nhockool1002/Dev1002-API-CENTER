// Package motobrawl (admin.go) — PING (kiểm tra kết nối cho Frontend) + ADMIN_RESET_ALL_DATA
// (thao tác 1 lần, nguy hiểm, CHỈ tài khoản is_admin gọi được — dùng đúng 1 lần để xoá toàn bộ
// tài khoản + dữ liệu xu hiện có trên PRODUCTION trước khi Frontend bắt đầu dùng chính thức,
// theo yêu cầu người dùng ngày 2026-12-05). KHÔNG đưa logic xoá này vào seed-data/migration vì
// 2 cơ chế đó tự chạy lại ở MỌI lần deploy/khởi động server — nếu đặt lệnh xoá ở đó sẽ xoá sạch
// dữ liệu người chơi ở MỌI lần deploy sau này, không chỉ 1 lần như mong muốn.
package motobrawl

import (
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

const resetAllDataConfirmPhrase = "DELETE_ALL_PLAYER_DATA"

var errAdminOnly = apperrors.New(403, "MOTO_ADMIN_ONLY", "Chỉ tài khoản quản trị mới được gọi API này.")

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "PING", HTTPMethod: "GET", RoutePath: "/ping",
		Description: "Kiểm tra kết nối/chữ ký (Frontend dùng để xác nhận đã kết nối được tới máy chủ).",
		AuthLevel:   "APP_SIGN",
		SuccessSample: map[string]interface{}{
			"pong": true, "app": "motobrawl", "server_time": "2026-12-05T00:00:00Z",
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo kiểm tra kết nối."}},
		Handler:   handlePing,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "ADMIN_RESET_ALL_DATA", HTTPMethod: "POST", RoutePath: "/admin/reset-all-data",
		Description: "NGUY HIỂM — chỉ is_admin gọi được: xoá VĨNH VIỄN toàn bộ tài khoản (và xu/kho đồ/tiến " +
			"trình/lịch sử đua liên quan) trừ các tài khoản is_admin. Dùng 1 lần duy nhất trước khi Frontend " +
			"chính thức vận hành — KHÔNG phải 1 trong 20 API gốc.",
		AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "confirm", In: "body", Type: "string", Required: true,
				Description: `Phải đúng chuỗi "` + resetAllDataConfirmPhrase + `" để xác nhận đã hiểu đây là xoá vĩnh viễn.`},
		},
		SuccessSample: map[string]interface{}{"deleted_users": 12},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_ADMIN_ONLY", HTTPStatus: 403, Message: "Chỉ tài khoản quản trị mới được gọi API này."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo xoá toàn bộ dữ liệu người chơi (dùng 1 lần)."}},
		Handler:   handleAdminResetAllData,
	})
}

func handlePing(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	return map[string]interface{}{"pong": true, "app": appCode, "server_time": time.Now().UTC()}, nil
}

func requireAdmin(c *fiber.Ctx, tx pgx.Tx, userID string) *apperrors.AppError {
	var isAdmin bool
	if err := tx.QueryRow(c.Context(), `SELECT is_admin FROM users WHERE id = $1`, userID).Scan(&isAdmin); err != nil {
		return apperrors.ErrInternal
	}
	if !isAdmin {
		return errAdminOnly
	}
	return nil
}

func handleAdminResetAllData(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	if aerr := requireAdmin(c, tx, userID); aerr != nil {
		return nil, aerr
	}
	if stringField(body, "confirm") != resetAllDataConfirmPhrase {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", `confirm phải đúng chuỗi "`+resetAllDataConfirmPhrase+`".`)
	}

	// coin_transactions/races KHÔNG có ON DELETE CASCADE trên user_id (xem routes.go DDL) —
	// phải tự xoá trước, nếu không DELETE users sẽ bị chặn bởi ràng buộc khoá ngoại. best_times
	// cũng tham chiếu races(id) (race_id, không cascade) nên PHẢI xoá best_times trước races,
	// không thì xoá races sẽ bị chặn bởi chính best_times đang còn trỏ tới.
	if _, err := tx.Exec(c.Context(), `DELETE FROM coin_transactions WHERE user_id IN (SELECT id FROM users WHERE is_admin = false)`); err != nil {
		return nil, apperrors.ErrInternal
	}
	if _, err := tx.Exec(c.Context(), `DELETE FROM best_times WHERE user_id IN (SELECT id FROM users WHERE is_admin = false)`); err != nil {
		return nil, apperrors.ErrInternal
	}
	if _, err := tx.Exec(c.Context(), `DELETE FROM races WHERE user_id IN (SELECT id FROM users WHERE is_admin = false)`); err != nil {
		return nil, apperrors.ErrInternal
	}
	// wallets/inventory/equipment/refresh_tokens/password_resets/progress đều có
	// ON DELETE CASCADE trên user_id -> tự xoá theo khi xoá users.
	tag, err := tx.Exec(c.Context(), `DELETE FROM users WHERE is_admin = false`)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	return map[string]interface{}{"deleted_users": tag.RowsAffected()}, nil
}
