package kbookmark

import (
	"encoding/json"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode:        appCode,
		EndpointCode:   "GET_BOOKMARK_DATA",
		HTTPMethod:     "GET",
		RoutePath:      "/bookmarks/sync",
		Description:    "Lấy về cây bookmark/folder/note mới nhất của user đang gọi, lưu từ lần đồng bộ gần nhất (từ bất kỳ thiết bị nào).",
		AuthLevel:      "APP_SIGN_USER_JWT",
		RequireUserJWT: true,
		SuccessSample: map[string]interface{}{
			"data":      map[string]interface{}{"version": 1, "trashIds": []interface{}{}, "nodes": map[string]interface{}{}},
			"updatedAt": "2026-12-01T10:00:00.000Z",
		},
		Changelog: []workspaces.ChangelogEntry{
			{Version: "1.0.0", Date: "2026-12-01", Note: "Khởi tạo API lấy dữ liệu bookmark."},
		},
		Handler: handleGetBookmarkData,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode:        appCode,
		EndpointCode:   "SAVE_BOOKMARK_DATA",
		HTTPMethod:     "PUT",
		RoutePath:      "/bookmarks/sync",
		Description:    "Ghi đè toàn bộ cây bookmark/folder/note của user đang gọi (last-write-wins, không merge ở backend).",
		AuthLevel:      "APP_SIGN_USER_JWT",
		RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "data", In: "body", Type: "object", Required: true, Description: "JSON object tuỳ ý do extension tự định nghĩa cấu trúc — backend lưu/trả lại nguyên vẹn."},
		},
		SuccessSample: map[string]interface{}{
			"data":      map[string]interface{}{"version": 1, "trashIds": []interface{}{}, "nodes": map[string]interface{}{}},
			"updatedAt": "2026-12-01T10:00:05.000Z",
		},
		Changelog: []workspaces.ChangelogEntry{
			{Version: "1.0.0", Date: "2026-12-01", Note: "Khởi tạo API lưu dữ liệu bookmark."},
		},
		Handler: handleSaveBookmarkData,
	})
}

func handleGetBookmarkData(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID, _ := c.Locals("user_id").(string)
	if userID == "" {
		return nil, apperrors.ErrUserTokenInvalid
	}

	var raw []byte
	var updatedAt time.Time
	row := tx.QueryRow(c.Context(), `SELECT data, updated_at FROM bookmark_data WHERE user_id = $1`, userID)
	if err := row.Scan(&raw, &updatedAt); err != nil {
		return map[string]interface{}{"data": nil, "updatedAt": nil}, nil
	}

	var data interface{}
	_ = json.Unmarshal(raw, &data)
	return map[string]interface{}{
		"data":      data,
		"updatedAt": updatedAt.UTC().Format("2006-01-02T15:04:05.000Z"),
	}, nil
}

func handleSaveBookmarkData(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID, _ := c.Locals("user_id").(string)
	if userID == "" {
		return nil, apperrors.ErrUserTokenInvalid
	}

	raw, err := json.Marshal(body["data"])
	if err != nil {
		return nil, apperrors.ErrInternal
	}

	var updatedAt time.Time
	row := tx.QueryRow(c.Context(), `
		INSERT INTO bookmark_data (user_id, data, updated_at) VALUES ($1,$2,NOW())
		ON CONFLICT (user_id) DO UPDATE SET data = EXCLUDED.data, updated_at = NOW()
		RETURNING updated_at`, userID, raw)
	if err := row.Scan(&updatedAt); err != nil {
		return nil, apperrors.ErrInternal
	}

	return map[string]interface{}{
		"data":      body["data"],
		"updatedAt": updatedAt.UTC().Format("2006-01-02T15:04:05.000Z"),
	}, nil
}
