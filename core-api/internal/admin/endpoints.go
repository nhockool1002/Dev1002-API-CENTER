package admin

import (
	"encoding/json"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/response"
	"dev1002-api-center/core-api/internal/workspaces"
)

type endpointDTO struct {
	EndpointCode   string                      `json:"endpoint_code"`
	HTTPMethod     string                      `json:"http_method"`
	RoutePath      string                      `json:"route_path"`
	Description    string                      `json:"description"`
	AuthLevel      string                      `json:"auth_level"`
	RequireUserJWT bool                        `json:"require_user_jwt"`
	IsEnabled      bool                        `json:"is_enabled"`
	Maintenance    bool                        `json:"maintenance"`
	RawBody        bool                        `json:"raw_body"`
	RawResponse    bool                        `json:"raw_response"`
	RequestSchema  []workspaces.ParamSpec      `json:"request_schema"`
	SuccessSample  json.RawMessage             `json:"success_sample"`
	BusinessErrors []workspaces.BusinessError  `json:"business_errors"`
	Changelog      []workspaces.ChangelogEntry `json:"changelog"`
}

func (h *Handlers) appIDByCode(c *fiber.Ctx, appCode string) (string, error) {
	var id string
	err := h.DB.Pool.QueryRow(c.Context(), `SELECT id FROM core.apps WHERE app_code = $1`, appCode).Scan(&id)
	return id, err
}

// ListEndpoints — SCR-04: Danh sách API Endpoints của một Workspace.
func (h *Handlers) ListEndpoints(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	appUUID, err := h.appIDByCode(c, appCode)
	if err != nil {
		return response.Fail(c, apperrors.ErrNotFound)
	}

	rows, err := h.DB.Pool.Query(c.Context(), `
		SELECT endpoint_code, http_method, route_path, COALESCE(description,''), auth_level,
		       require_user_jwt, is_enabled, maintenance, raw_body, raw_response
		FROM core.app_endpoints WHERE app_id = $1 ORDER BY endpoint_code`, appUUID)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	defer rows.Close()

	type row struct {
		EndpointCode   string `json:"endpoint_code"`
		HTTPMethod     string `json:"http_method"`
		RoutePath      string `json:"route_path"`
		Description    string `json:"description"`
		AuthLevel      string `json:"auth_level"`
		RequireUserJWT bool   `json:"require_user_jwt"`
		IsEnabled      bool   `json:"is_enabled"`
		Maintenance    bool   `json:"maintenance"`
		RawBody        bool   `json:"raw_body"`
		RawResponse    bool   `json:"raw_response"`
	}
	list := []row{}
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.EndpointCode, &r.HTTPMethod, &r.RoutePath, &r.Description, &r.AuthLevel,
			&r.RequireUserJWT, &r.IsEnabled, &r.Maintenance, &r.RawBody, &r.RawResponse); err != nil {
			return response.Fail(c, apperrors.ErrInternal)
		}
		list = append(list, r)
	}
	return response.Success(c, "Danh sách API Endpoints.", list)
}

// GetEndpoint — SCR-04: Chi tiết đầy đủ 1 Endpoint (dùng để nạp Form Sửa trên Admin UI).
func (h *Handlers) GetEndpoint(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	endpointCode := c.Params("endpoint_code")
	appUUID, err := h.appIDByCode(c, appCode)
	if err != nil {
		return response.Fail(c, apperrors.ErrNotFound)
	}
	e, err := h.loadEndpoint(c, appUUID, endpointCode)
	if err != nil {
		return response.Fail(c, apperrors.ErrNotFound)
	}

	var dto endpointDTO
	dto.EndpointCode = e.endpointCode
	dto.HTTPMethod = e.httpMethod
	dto.RoutePath = e.routePath
	dto.Description = e.description
	dto.AuthLevel = e.authLevel
	dto.RawBody = e.rawBody
	dto.RawResponse = e.rawResponse
	_ = json.Unmarshal(e.requestSchema, &dto.RequestSchema)
	_ = json.Unmarshal(e.businessErrors, &dto.BusinessErrors)
	_ = json.Unmarshal(e.changelog, &dto.Changelog)
	if string(e.successSample) != "null" {
		dto.SuccessSample = e.successSample
	}

	row := h.DB.Pool.QueryRow(c.Context(), `SELECT require_user_jwt, is_enabled, maintenance FROM core.app_endpoints WHERE app_id=$1 AND endpoint_code=$2`, appUUID, endpointCode)
	if err := row.Scan(&dto.RequireUserJWT, &dto.IsEnabled, &dto.Maintenance); err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}

	return response.Success(c, "Chi tiết API Endpoint.", dto)
}

type toggleRequest struct {
	IsEnabled   *bool `json:"is_enabled"`
	Maintenance *bool `json:"maintenance"`
}

// ToggleEndpoint — SCR-04: Công tắc Bật/Tắt nhanh (is_enabled) hoặc chế độ bảo trì riêng.
func (h *Handlers) ToggleEndpoint(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	endpointCode := c.Params("endpoint_code")
	appUUID, err := h.appIDByCode(c, appCode)
	if err != nil {
		return response.Fail(c, apperrors.ErrNotFound)
	}

	var req toggleRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Fail(c, apperrors.ErrInvalidJSON)
	}

	var method, path string
	var isEnabled, maintenance bool
	row := h.DB.Pool.QueryRow(c.Context(), `SELECT http_method, route_path, is_enabled, maintenance FROM core.app_endpoints WHERE app_id = $1 AND endpoint_code = $2`, appUUID, endpointCode)
	if err := row.Scan(&method, &path, &isEnabled, &maintenance); err != nil {
		if err == pgx.ErrNoRows {
			return response.Fail(c, apperrors.ErrNotFound)
		}
		return response.Fail(c, apperrors.ErrInternal)
	}
	if req.IsEnabled != nil {
		isEnabled = *req.IsEnabled
	}
	if req.Maintenance != nil {
		maintenance = *req.Maintenance
	}

	_, err = h.DB.Pool.Exec(c.Context(), `UPDATE core.app_endpoints SET is_enabled=$1, maintenance=$2, updated_at=NOW() WHERE app_id=$3 AND endpoint_code=$4`,
		isEnabled, maintenance, appUUID, endpointCode)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}

	h.invalidateEndpointCache(c, appCode, method, path)
	h.auditLog(c, claimsFrom(c).Email, "TOGGLE_ENDPOINT", appCode, map[string]interface{}{
		"endpoint_code": endpointCode, "is_enabled": isEnabled, "maintenance": maintenance,
	})
	return response.Success(c, "Cập nhật trạng thái Endpoint thành công.", fiber.Map{"is_enabled": isEnabled, "maintenance": maintenance})
}

func (h *Handlers) invalidateEndpointCache(c *fiber.Ctx, appCode, method, path string) {
	var appID string
	if err := h.DB.Pool.QueryRow(c.Context(), `SELECT app_id FROM core.apps WHERE app_code = $1`, appCode).Scan(&appID); err == nil {
		h.Store.InvalidateEndpoint(c.Context(), appID, method, path)
	}
}
