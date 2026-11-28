package admin

import (
	"encoding/json"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/bcrypt"

	"dev1002-api-center/core-api/internal/adminauth"
	"dev1002-api-center/core-api/internal/docexport"
	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/response"
	"dev1002-api-center/core-api/internal/workspaces"
)

type exportRequest struct {
	Format      string `json:"format"`      // md | postman | openapi
	Credentials string `json:"credentials"` // masked | full
	Password    string `json:"password"`    // bắt buộc nếu credentials=full
	OTP         string `json:"otp"`
}

// appRow: internalID là khóa chính UUID (core.apps.id, dùng làm FK tra cứu endpoints),
// publicAppID là giá trị X-App-ID công khai gửi trong Header (core.apps.app_id).
type appRow struct {
	internalID, publicAppID, appCode, appName, schemaName, status string
	rateLimitRPM                                                  int
	encSecret                                                     string
}

func (h *Handlers) loadApp(c *fiber.Ctx, appCode string) (*appRow, error) {
	var a appRow
	a.appCode = appCode
	err := h.DB.Pool.QueryRow(c.Context(), `
		SELECT id, app_id, app_name, schema_name, status, rate_limit_rpm, app_secret
		FROM core.apps WHERE app_code = $1`, appCode).
		Scan(&a.internalID, &a.publicAppID, &a.appName, &a.schemaName, &a.status, &a.rateLimitRPM, &a.encSecret)
	return &a, err
}

type endpointRow struct {
	endpointCode, httpMethod, routePath, description, authLevel string
	rawBody, rawResponse                                        bool
	requestSchema, successSample, businessErrors, changelog     []byte
}

func (h *Handlers) loadEndpoint(c *fiber.Ctx, appID, endpointCode string) (*endpointRow, error) {
	var e endpointRow
	err := h.DB.Pool.QueryRow(c.Context(), `
		SELECT endpoint_code, http_method, route_path, COALESCE(description,''), auth_level, raw_body, raw_response,
		       request_schema, COALESCE(success_sample,'null'), business_errors, changelog
		FROM core.app_endpoints WHERE app_id = $1 AND endpoint_code = $2`, appID, endpointCode).
		Scan(&e.endpointCode, &e.httpMethod, &e.routePath, &e.description, &e.authLevel, &e.rawBody, &e.rawResponse,
			&e.requestSchema, &e.successSample, &e.businessErrors, &e.changelog)
	return &e, err
}

func (h *Handlers) loadAllEndpoints(c *fiber.Ctx, appID string) ([]*endpointRow, error) {
	rows, err := h.DB.Pool.Query(c.Context(), `
		SELECT endpoint_code, http_method, route_path, COALESCE(description,''), auth_level, raw_body, raw_response,
		       request_schema, COALESCE(success_sample,'null'), business_errors, changelog
		FROM core.app_endpoints WHERE app_id = $1 ORDER BY endpoint_code`, appID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []*endpointRow
	for rows.Next() {
		var e endpointRow
		if err := rows.Scan(&e.endpointCode, &e.httpMethod, &e.routePath, &e.description, &e.authLevel, &e.rawBody, &e.rawResponse,
			&e.requestSchema, &e.successSample, &e.businessErrors, &e.changelog); err != nil {
			return nil, err
		}
		list = append(list, &e)
	}
	return list, nil
}

// buildEndpointDoc gộp dữ liệu App + Endpoint thành docexport.EndpointDoc, áp dụng Chế độ
// chèn thông tin xác thực (Masked mặc định, hoặc Full Credentials sau khi xác thực lại mật khẩu/OTP).
func (h *Handlers) buildEndpointDoc(c *fiber.Ctx, a *appRow, e *endpointRow, full bool) (docexport.EndpointDoc, error) {
	secretDisplay := "<YOUR_APP_SECRET>"
	if full {
		plain, err := h.Enc.Decrypt(a.encSecret)
		if err != nil {
			return docexport.EndpointDoc{}, err
		}
		secretDisplay = plain
	}

	var params []workspaces.ParamSpec
	_ = json.Unmarshal(e.requestSchema, &params)
	var bizErrors []workspaces.BusinessError
	_ = json.Unmarshal(e.businessErrors, &bizErrors)
	var changelog []workspaces.ChangelogEntry
	_ = json.Unmarshal(e.changelog, &changelog)

	return docexport.EndpointDoc{
		GeneratedAt:       time.Now(),
		AppCode:           a.appCode,
		AppName:           a.appName,
		BaseURL:           h.Cfg.PublicAPIBaseURL,
		EndpointCode:      e.endpointCode,
		HTTPMethod:        e.httpMethod,
		RoutePath:         e.routePath,
		Description:       e.description,
		AuthLevel:         e.authLevel,
		RateLimitRPM:      a.rateLimitRPM,
		AppStatus:         a.status,
		AppID:             a.publicAppID,
		AppSecretDisplay:  secretDisplay,
		CredentialsIsFull: full,
		RawBody:           e.rawBody,
		RawResponse:       e.rawResponse,
		Params:            params,
		SuccessSample:     e.successSample,
		BusinessErrors:    bizErrors,
		Changelog:         changelog,
	}, nil
}

func (h *Handlers) verifyFullCredentialsAuth(c *fiber.Ctx, req exportRequest) *apperrors.AppError {
	if req.Credentials != "full" {
		return nil
	}
	claims := claimsFrom(c)
	// RBAC (mục 5): "Export API Documents (Full Secret)" — Super Admin (2FA), App Manager
	// (App được gán, 2FA). Developer KHÔNG được phép dù endpoint nằm trong app được gán.
	if claims.Role == adminauth.RoleDeveloper {
		return apperrors.ErrForbidden
	}
	var passwordHash, totpSecret string
	var totpEnabled bool
	if err := h.DB.Pool.QueryRow(c.Context(), `SELECT password_hash, COALESCE(totp_secret,''), totp_enabled FROM core.admin_users WHERE id = $1`, claims.UserID).
		Scan(&passwordHash, &totpSecret, &totpEnabled); err != nil {
		return apperrors.ErrInternal
	}
	if bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(req.Password)) != nil {
		return apperrors.ErrInvalidLogin
	}
	if totpEnabled && (req.OTP == "" || !totp.Validate(req.OTP, totpSecret)) {
		return apperrors.ErrInvalidLogin
	}
	return nil
}

func contentTypeAndExt(format string) (string, string) {
	switch format {
	case "postman":
		return "application/json", "postman_collection.json"
	case "openapi":
		return "application/yaml", "openapi.yaml"
	default:
		return "text/markdown", "md"
	}
}

// ExportEndpoint — SCR-04: Nút [Export API Doc] trên từng dòng API (Hình 4).
func (h *Handlers) ExportEndpoint(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	endpointCode := c.Params("endpoint_code")

	var req exportRequest
	_ = c.BodyParser(&req)
	if req.Format == "" {
		req.Format = "md"
	}
	if authErr := h.verifyFullCredentialsAuth(c, req); authErr != nil {
		return response.Fail(c, authErr)
	}

	a, err := h.loadApp(c, appCode)
	if err != nil {
		return response.Fail(c, apperrors.ErrNotFound)
	}
	e, err := h.loadEndpoint(c, a.internalID, endpointCode)
	if err != nil {
		return response.Fail(c, apperrors.ErrNotFound)
	}

	doc, err := h.buildEndpointDoc(c, a, e, req.Credentials == "full")
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}

	content, contentType, filename := renderDoc(req.Format, doc.AppName, []docexport.EndpointDoc{doc})

	h.auditLog(c, claimsFrom(c).Email, "EXPORT_API_DOC", appCode, map[string]interface{}{
		"endpoint_code": endpointCode, "format": req.Format, "credentials": req.Credentials,
	})

	c.Set(fiber.HeaderContentType, contentType)
	c.Set(fiber.HeaderContentDisposition, "attachment; filename=\""+appCode+"_"+endpointCode+"."+filename+"\"")
	return c.Send(content)
}

// ExportWorkspace — SCR-04: Nút [Export Toàn Bộ Workspace] (gộp toàn bộ API của ứng dụng).
func (h *Handlers) ExportWorkspace(c *fiber.Ctx) error {
	appCode := c.Params("app_code")

	var req exportRequest
	_ = c.BodyParser(&req)
	if req.Format == "" {
		req.Format = "md"
	}
	if authErr := h.verifyFullCredentialsAuth(c, req); authErr != nil {
		return response.Fail(c, authErr)
	}

	a, err := h.loadApp(c, appCode)
	if err != nil {
		return response.Fail(c, apperrors.ErrNotFound)
	}
	endpoints, err := h.loadAllEndpoints(c, a.internalID)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}

	docs := make([]docexport.EndpointDoc, 0, len(endpoints))
	for _, e := range endpoints {
		d, err := h.buildEndpointDoc(c, a, e, req.Credentials == "full")
		if err != nil {
			return response.Fail(c, apperrors.ErrInternal)
		}
		docs = append(docs, d)
	}

	content, contentType, filename := renderDoc(req.Format, a.appName, docs)

	h.auditLog(c, claimsFrom(c).Email, "EXPORT_API_DOC", appCode, map[string]interface{}{
		"scope": "workspace", "format": req.Format, "credentials": req.Credentials, "endpoint_count": len(docs),
	})

	c.Set(fiber.HeaderContentType, contentType)
	c.Set(fiber.HeaderContentDisposition, "attachment; filename=\""+appCode+"_workspace."+filename+"\"")
	return c.Send(content)
}

// DownloadOrderFormTemplate — SCR-04: nút "Tải Order Format API Mới". Trả về 1 file
// Markdown mẫu (rỗng, sẵn điền) để App điền thông tin API muốn đặt hàng, rồi gửi lại cho
// đội dev1002-api-center cài đặt (workspaces.RegisterEndpoint) đúng theo yêu cầu.
func (h *Handlers) DownloadOrderFormTemplate(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	a, err := h.loadApp(c, appCode)
	if err != nil {
		return response.Fail(c, apperrors.ErrNotFound)
	}

	content := docexport.OrderFormTemplate(a.appCode, a.appName, h.Cfg.PublicAPIBaseURL)

	c.Set(fiber.HeaderContentType, "text/markdown")
	c.Set(fiber.HeaderContentDisposition, "attachment; filename=\""+appCode+"_order_format.md\"")
	return c.Send(content)
}

func renderDoc(format, appName string, docs []docexport.EndpointDoc) (content []byte, contentType, ext string) {
	contentType, ext = contentTypeAndExt(format)
	switch format {
	case "postman":
		baseURL := ""
		if len(docs) > 0 {
			baseURL = docs[0].BaseURL
		}
		return docexport.PostmanMulti(appName, baseURL, docs), contentType, ext
	case "openapi":
		baseURL := ""
		if len(docs) > 0 {
			baseURL = docs[0].BaseURL
		}
		return docexport.OpenAPIMulti(appName, baseURL, docs), contentType, ext
	default:
		if len(docs) == 1 {
			return docexport.Markdown(docs[0]), contentType, ext
		}
		return docexport.MarkdownMulti(appName, docs), contentType, ext
	}
}
