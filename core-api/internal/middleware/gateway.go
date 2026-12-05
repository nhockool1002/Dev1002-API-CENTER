// Package middleware (gateway.go) hiện thực 4 bước bảo mật của Request Lifecycle
// (mục 1 & 5 Tài liệu Kiến trúc & Kỹ thuật): Workspace Guard, Endpoint Resolver,
// Signature & Anti-Replay, Rate Limiter — trước khi Schema Router thực thi handler.
package middleware

import (
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"

	"dev1002-api-center/core-api/internal/cryptoutil"
	"dev1002-api-center/core-api/internal/database"
	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/response"
	"dev1002-api-center/core-api/internal/workspaces"
)

const maxTimestampSkewSeconds = 300

// WorkspaceGuard thực hiện Bước 1-4 của mục 5.1 (Cross-App Protection):
// lấy X-App-ID, tra cứu cấu hình app, khóa chéo workspace theo app_code trên URL,
// và kiểm tra trạng thái hoạt động (ACTIVE/MAINTENANCE/SUSPENDED).
func WorkspaceGuard(store *workspaces.AppStore) fiber.Handler {
	return func(c *fiber.Ctx) error {
		urlAppCode := c.Params("app_code")
		appID := c.Get("X-App-ID")
		if appID == "" {
			return response.Fail(c, apperrors.ErrMissingHeaders)
		}

		meta, err := store.GetByAppID(c.Context(), appID)
		if err != nil {
			if err == workspaces.ErrAppNotFound {
				return response.Fail(c, apperrors.ErrInvalidAppID)
			}
			return response.Fail(c, apperrors.ErrInternal)
		}

		if meta.AppCode != urlAppCode {
			return response.Fail(c, apperrors.ErrCrossAccessDenied)
		}
		if meta.Status == "SUSPENDED" {
			return response.Fail(c, apperrors.ErrAppSuspended)
		}

		c.Locals("app_meta", meta)
		c.Locals("app_code", meta.AppCode)
		return c.Next()
	}
}

// endpointPathFromURL loại bỏ tiền tố /api/v1/{app_code} khỏi đường dẫn đầy đủ,
// trả về route_path đúng như lưu trong core.app_endpoints (VD: "/aaa").
func endpointPathFromURL(fullPath, appCode string) string {
	prefix := "/api/v1/" + appCode
	rest := strings.TrimPrefix(fullPath, prefix)
	if rest == "" {
		rest = "/"
	}
	if !strings.HasPrefix(rest, "/") {
		rest = "/" + rest
	}
	return rest
}

// EndpointResolver tra cứu endpoint khai báo trong Admin Dashboard theo (method, path)
// và chặn sớm nếu không tồn tại / bị tắt / đang bảo trì riêng cho endpoint đó.
func EndpointResolver(store *workspaces.AppStore) fiber.Handler {
	return func(c *fiber.Ctx) error {
		meta := c.Locals("app_meta").(*workspaces.AppMeta)
		path := endpointPathFromURL(c.Path(), meta.AppCode)

		ep, pathParams, err := store.GetEndpoint(c.Context(), meta.AppID, c.Method(), path)
		if err != nil {
			if err == workspaces.ErrEndpointNotFound {
				return response.Fail(c, apperrors.ErrEndpointNotFound)
			}
			return response.Fail(c, apperrors.ErrInternal)
		}
		if !ep.IsEnabled {
			return response.Fail(c, apperrors.ErrEndpointNotFound)
		}
		if ep.Maintenance || meta.Status == "MAINTENANCE" {
			return response.Fail(c, apperrors.ErrAppMaintenance)
		}

		c.Locals("endpoint_meta", ep)
		c.Locals("endpoint_code", ep.EndpointCode)
		c.Locals("path_params", pathParams)
		return c.Next()
	}
}

// sortedQueryString sắp xếp tham số query theo thứ tự bảng chữ cái ASCII tăng dần
// và encode chuẩn URL (mục 5.3): a=1&b=2. Query rỗng -> chuỗi rỗng "".
//
// Dùng cryptoutil.RFC3986QueryEscape (KHÔNG phải url.QueryEscape) để encode lại key/value:
// url.QueryEscape theo chuẩn application/x-www-form-urlencoded, encode dấu cách thành '+',
// trong khi mọi client ký chữ ký (JS encodeURIComponent, v.v.) đều dùng RFC 3986 — dấu cách ->
// '%20'. Lệch quy ước này khiến canonical string server tái tạo khác byte so với canonical
// string client đã ký bất cứ khi nào query value chứa khoảng trắng, dẫn tới
// SIG_VERIFICATION_FAILED dù chữ ký client tính hoàn toàn đúng (bug đã được báo cáo và xác
// nhận tái hiện bằng request thật).
func sortedQueryString(raw string) string {
	values, err := url.ParseQuery(raw)
	if err != nil || len(values) == 0 {
		return ""
	}
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		for _, v := range values[k] {
			parts = append(parts, cryptoutil.RFC3986QueryEscape(k)+"="+cryptoutil.RFC3986QueryEscape(v))
		}
	}
	return strings.Join(parts, "&")
}

// SignatureAntiReplay hiện thực mục 5.2 & 5.3: kiểm tra X-Timestamp còn hiệu lực,
// X-Nonce chưa từng dùng (SETNX Redis TTL 300s), và chữ ký HMAC-SHA256 khớp với
// app_secret (hoặc secondary_secret còn hiệu lực trong giai đoạn Key Rotation).
func SignatureAntiReplay(store *workspaces.AppStore) fiber.Handler {
	return func(c *fiber.Ctx) error {
		meta := c.Locals("app_meta").(*workspaces.AppMeta)

		timestamp := c.Get("X-Timestamp")
		nonce := c.Get("X-Nonce")
		signature := c.Get("X-Signature")
		if timestamp == "" || nonce == "" || signature == "" {
			return response.Fail(c, apperrors.ErrMissingHeaders)
		}

		ts, err := strconv.ParseInt(timestamp, 10, 64)
		if err != nil {
			return response.Fail(c, apperrors.ErrMissingHeaders)
		}
		if abs(time.Now().Unix()-ts) > maxTimestampSkewSeconds {
			return response.Fail(c, apperrors.ErrTimestampExpired)
		}

		nonceKey := "nonce:" + meta.AppID + ":" + nonce
		ok, err := store.RedisClient().SetNX(c.Context(), nonceKey, 1, maxTimestampSkewSeconds*time.Second).Result()
		if err != nil {
			return response.Fail(c, apperrors.ErrInternal)
		}
		if !ok {
			return response.Fail(c, apperrors.ErrNonceReused)
		}

		routePath := c.OriginalURL()
		if i := strings.IndexByte(routePath, '?'); i >= 0 {
			routePath = routePath[:i]
		}
		query := sortedQueryString(string(c.Request().URI().QueryString()))
		bodyHash := cryptoutil.SHA256Hex(c.Body())
		canonical := cryptoutil.CanonicalString(c.Method(), routePath, query, timestamp, nonce, bodyHash)

		if cryptoutil.VerifyHMACSHA256(meta.AppSecret, canonical, signature) {
			return c.Next()
		}
		if meta.SecondarySecret != "" && (meta.SecondarySecretExpiresAt == nil || meta.SecondarySecretExpiresAt.After(time.Now())) {
			if cryptoutil.VerifyHMACSHA256(meta.SecondarySecret, canonical, signature) {
				return c.Next()
			}
		}
		return response.Fail(c, apperrors.ErrSignatureInvalid)
	}
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

// RateLimiter áp dụng ngưỡng rate_limit_rpm (request/phút/thiết bị) cấu hình theo app,
// dùng Redis INCR theo cửa sổ phút hiện tại + X-Device-ID (fallback IP) để công bằng per-device.
func RateLimiter(store *workspaces.AppStore) fiber.Handler {
	return func(c *fiber.Ctx) error {
		meta := c.Locals("app_meta").(*workspaces.AppMeta)
		device := c.Get("X-Device-ID")
		if device == "" {
			device = c.IP()
		}
		bucket := time.Now().Unix() / 60
		key := fmt.Sprintf("rl:%s:%s:%d", meta.AppID, device, bucket)

		count, err := store.RedisClient().Incr(c.Context(), key).Result()
		if err != nil {
			return response.Fail(c, apperrors.ErrInternal)
		}
		if count == 1 {
			store.RedisClient().Expire(c.Context(), key, 65*time.Second)
		}
		if int(count) > meta.RateLimitRPM {
			return response.Fail(c, apperrors.ErrRateLimitExceeded)
		}
		return c.Next()
	}
}

// Dispatch là bước cuối (Schema Router & Handler Execution, mục 1): mở Transaction với
// search_path trỏ vào schema riêng của app rồi gọi business handler (tùy biến hoặc generic).
func Dispatch(db *database.DB, store *workspaces.AppStore, registry *workspaces.Registry) fiber.Handler {
	return func(c *fiber.Ctx) error {
		meta := c.Locals("app_meta").(*workspaces.AppMeta)
		ep := c.Locals("endpoint_meta").(*workspaces.EndpointMeta)

		if ep.RequireUserJWT {
			userID, uerr := verifyUserToken(c, meta.AppSecret)
			if uerr != nil {
				return response.Fail(c, uerr)
			}
			c.Locals("user_id", userID)
		} else if c.Get(fiber.HeaderAuthorization) != "" {
			// Endpoint không bắt buộc đăng nhập nhưng client VẪN gửi kèm Bearer token hợp lệ
			// (VD: GET_CONFIG gọi sau khi đã đăng nhập) — thử giải mã, có thì gán user_id để
			// Handler tự tuỳ chọn cá nhân hoá (VD: features.cheat cho tài khoản is_admin),
			// không hợp lệ/không gửi thì bỏ qua, KHÔNG chặn request như khi RequireUserJWT=true.
			if userID, uerr := verifyUserToken(c, meta.AppSecret); uerr == nil {
				c.Locals("user_id", userID)
			}
		}

		// raw_body: endpoint nhận file nhị phân thuần (Content-Type: application/octet-stream),
		// không phải JSON — bỏ qua parse/validate JSON, Handler tự đọc c.Body() lấy byte thô.
		// Chữ ký HMAC đã tính trên đúng byte thô này ở bước SignatureAntiReplay phía trên,
		// không phụ thuộc endpoint có raw_body hay không.
		var body map[string]interface{}
		if ep.RawBody {
			body = map[string]interface{}{}
		} else {
			if len(c.Body()) > 0 {
				if err := json.Unmarshal(c.Body(), &body); err != nil {
					return response.Fail(c, apperrors.ErrInvalidJSON)
				}
			} else {
				body = map[string]interface{}{}
			}

			if fieldErrs := workspaces.ValidateBody(ep.RequestSchema, body); len(fieldErrs) > 0 {
				return response.Fail(c, apperrors.ErrInvalidParameters, fieldErrs...)
			}
		}

		handler := registry.Lookup(meta.AppCode, ep.EndpointCode)
		if handler == nil {
			handler = workspaces.GenericDemoHandler
		}

		var data interface{}
		var handlerErr *apperrors.AppError
		txErr := db.WithAppSchema(c.Context(), meta.SchemaName, func(tx pgx.Tx) error {
			if ep.RequireUserJWT {
				userID, _ := c.Locals("user_id").(string)
				locked, lockErr := workspaces.IsUserLocked(c.Context(), tx, userID)
				if lockErr != nil {
					handlerErr = apperrors.ErrInternal
					return handlerErr
				}
				if locked {
					handlerErr = apperrors.ErrUserAccountLocked
					return handlerErr
				}
			}
			data, handlerErr = handler(c, tx, meta, ep, body)
			if handlerErr != nil {
				return handlerErr
			}
			return nil
		})
		if handlerErr != nil {
			return response.Fail(c, handlerErr)
		}
		if txErr != nil {
			return response.Fail(c, apperrors.ErrInternal)
		}

		// raw_response: Handler đã tự ghi response (c.Send/c.Status/c.Set header) với dữ liệu
		// nhị phân thuần — không bọc lại trong envelope JSON chuẩn như mọi endpoint khác.
		if ep.RawResponse {
			return nil
		}
		return response.Success(c, "Yêu cầu được xử lý thành công.", data)
	}
}

// verifyUserToken kiểm tra header Authorization: Bearer <token> cho endpoint yêu cầu
// phiên đăng nhập người dùng (require_user_jwt). Token do chính app tự cấp lúc Login
// (ký HMAC-SHA256 bằng app_secret của riêng app đó — xem internal/workspaces/kapinotes/auth.go),
// tách biệt hoàn toàn với JWT phiên Admin Dashboard.
func verifyUserToken(c *fiber.Ctx, appSecret string) (string, *apperrors.AppError) {
	header := c.Get(fiber.HeaderAuthorization)
	if !strings.HasPrefix(header, "Bearer ") {
		return "", apperrors.ErrUserTokenInvalid
	}
	raw := strings.TrimPrefix(header, "Bearer ")

	claims := jwt.MapClaims{}
	token, err := jwt.ParseWithClaims(raw, claims, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method")
		}
		return []byte(appSecret), nil
	})
	if err != nil || !token.Valid {
		return "", apperrors.ErrUserTokenInvalid
	}
	userID, ok := claims["sub"].(string)
	if !ok || userID == "" {
		return "", apperrors.ErrUserTokenInvalid
	}
	return userID, nil
}
