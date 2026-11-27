package admin

import (
	"encoding/json"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v2"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/response"
)

// enforceLogScope áp dụng quy tắc RBAC hàng "Sử dụng Signature Simulator & Xem Error Logs":
// Super Admin xem toàn bộ; App Manager/Developer bắt buộc chỉ định app_code và phải nằm
// trong danh sách app được gán.
func enforceLogScope(c *fiber.Ctx, appCode string) *apperrors.AppError {
	claims := claimsFrom(c)
	if claims.IsSuperAdmin() {
		return nil
	}
	if appCode == "" || !claims.CanAccessApp(appCode) {
		return apperrors.ErrForbidden
	}
	return nil
}

type requestLogRow struct {
	ID           int64     `json:"id"`
	RequestID    string    `json:"request_id"`
	AppCode      string    `json:"app_code"`
	EndpointCode string    `json:"endpoint_code"`
	HTTPMethod   string    `json:"http_method"`
	RoutePath    string    `json:"route_path"`
	HTTPStatus   int       `json:"http_status"`
	ErrorCode    string    `json:"error_code"`
	Message      string    `json:"message"`
	ClientIP     string    `json:"client_ip"`
	CreatedAt    time.Time `json:"created_at"`
}

// RequestLogs — SCR-07: Tra cứu Request Lỗi theo request_id, app_code, error_code, khoảng thời gian.
func (h *Handlers) RequestLogs(c *fiber.Ctx) error {
	requestID := c.Query("request_id")
	appCode := c.Query("app_code")
	errorCode := c.Query("error_code")
	limit := c.QueryInt("limit", 100)
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	if scopeErr := enforceLogScope(c, appCode); scopeErr != nil {
		return response.Fail(c, scopeErr)
	}

	query := `
		SELECT id, request_id, COALESCE(app_code,''), COALESCE(endpoint_code,''), COALESCE(http_method,''),
		       COALESCE(route_path,''), http_status, COALESCE(error_code,''), COALESCE(message,''),
		       COALESCE(client_ip,''), created_at
		FROM core.request_logs WHERE 1=1`
	var args []interface{}
	addArg := func(cond string, v interface{}) {
		args = append(args, v)
		query += " AND " + cond + " = $" + strconv.Itoa(len(args))
	}
	if requestID != "" {
		addArg("request_id", requestID)
	}
	if appCode != "" {
		addArg("app_code", appCode)
	}
	if errorCode != "" {
		addArg("error_code", errorCode)
	}
	args = append(args, limit)
	query += " ORDER BY created_at DESC LIMIT $" + strconv.Itoa(len(args))

	rows, err := h.DB.Pool.Query(c.Context(), query, args...)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	defer rows.Close()

	list := []requestLogRow{}
	for rows.Next() {
		var r requestLogRow
		if err := rows.Scan(&r.ID, &r.RequestID, &r.AppCode, &r.EndpointCode, &r.HTTPMethod, &r.RoutePath,
			&r.HTTPStatus, &r.ErrorCode, &r.Message, &r.ClientIP, &r.CreatedAt); err != nil {
			return response.Fail(c, apperrors.ErrInternal)
		}
		list = append(list, r)
	}
	return response.Success(c, "Nhật ký request lỗi.", list)
}

type auditLogRow struct {
	ID            int64                  `json:"id"`
	AdminEmail    string                 `json:"admin_email"`
	Action        string                 `json:"action"`
	TargetAppCode string                 `json:"target_app_code"`
	Payload       map[string]interface{} `json:"payload"`
	CreatedAt     time.Time              `json:"created_at"`
}

// AuditLogs — SCR-07: Nhật ký Kiểm toán Quản trị (chỉ đọc) mọi thao tác quan trọng của Admin.
func (h *Handlers) AuditLogs(c *fiber.Ctx) error {
	appCode := c.Query("app_code")
	limit := c.QueryInt("limit", 100)
	if limit <= 0 || limit > 500 {
		limit = 100
	}

	query := `SELECT id, admin_email, action, COALESCE(target_app_code,''), COALESCE(payload,'{}'::jsonb), created_at
		FROM core.audit_logs WHERE 1=1`
	var args []interface{}
	if appCode != "" {
		args = append(args, appCode)
		query += " AND target_app_code = $" + strconv.Itoa(len(args))
	}
	args = append(args, limit)
	query += " ORDER BY created_at DESC LIMIT $" + strconv.Itoa(len(args))

	rows, err := h.DB.Pool.Query(c.Context(), query, args...)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	defer rows.Close()

	list := []auditLogRow{}
	for rows.Next() {
		var row auditLogRow
		var payload []byte
		if err := rows.Scan(&row.ID, &row.AdminEmail, &row.Action, &row.TargetAppCode, &payload, &row.CreatedAt); err != nil {
			return response.Fail(c, apperrors.ErrInternal)
		}
		row.Payload = decodeJSONMap(payload)
		list = append(list, row)
	}
	return response.Success(c, "Nhật ký kiểm toán quản trị.", list)
}

func decodeJSONMap(raw []byte) map[string]interface{} {
	if len(raw) == 0 {
		return map[string]interface{}{}
	}
	var m map[string]interface{}
	if err := json.Unmarshal(raw, &m); err != nil {
		return map[string]interface{}{}
	}
	return m
}
