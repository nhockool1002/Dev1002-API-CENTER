package admin

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"dev1002-api-center/core-api/internal/cryptoutil"
	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/response"
)

type simulateRequest struct {
	AppCode     string                 `json:"app_code"`
	Method      string                 `json:"method"`
	Path        string                 `json:"path"` // VD: "/aaa" (không gồm /api/v1/{app_code})
	Query       map[string]string      `json:"query"`
	Body        map[string]interface{} `json:"body"`
	Execute     bool                   `json:"execute"`      // true: gọi thật tới Gateway (Cột phải - Live Response)
	AccessToken string                 `json:"access_token"` // tùy chọn: User JWT cho endpoint require_user_jwt=true (lấy từ response của API Login)
}

// Simulate — SCR-06: Signature Simulator & API Tester. Tự tính Timestamp/Nonce/Canonical
// String/X-Signature cho developer đối chiếu, và tùy chọn gọi thẳng tới Gateway nội bộ.
func (h *Handlers) Simulate(c *fiber.Ctx) error {
	var req simulateRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Fail(c, apperrors.ErrInvalidJSON)
	}
	if req.AppCode == "" || req.Method == "" || req.Path == "" {
		return response.Fail(c, apperrors.ErrInvalidParameters,
			response.FieldError{Field: "app_code/method/path", Reason: "Các trường này là bắt buộc."})
	}
	if scopeErr := enforceLogScope(c, req.AppCode); scopeErr != nil {
		return response.Fail(c, scopeErr)
	}
	req.Method = strings.ToUpper(req.Method)
	if !strings.HasPrefix(req.Path, "/") {
		req.Path = "/" + req.Path
	}

	var appID, encSecret string
	if err := h.DB.Pool.QueryRow(c.Context(), `SELECT app_id, app_secret FROM core.apps WHERE app_code = $1`, req.AppCode).
		Scan(&appID, &encSecret); err != nil {
		return response.Fail(c, apperrors.ErrNotFound)
	}
	appSecret, err := h.Enc.Decrypt(encSecret)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}

	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	nonce := uuid.NewString()

	var bodyBytes []byte
	if req.Body != nil {
		bodyBytes, _ = json.Marshal(req.Body)
	}
	bodySHA256 := cryptoutil.SHA256Hex(bodyBytes)

	fullRoutePath := "/api/v1/" + req.AppCode + req.Path
	sortedQuery := sortedQueryFromMap(req.Query)
	canonical := cryptoutil.CanonicalString(req.Method, fullRoutePath, sortedQuery, timestamp, nonce, bodySHA256)
	signature := cryptoutil.SignHMACSHA256(appSecret, canonical)

	headers := fiber.Map{
		"Content-Type": "application/json",
		"X-App-ID":     appID,
		"X-Timestamp":  timestamp,
		"X-Nonce":      nonce,
		"X-Signature":  signature,
		"X-Platform":   "android",
	}
	if req.AccessToken != "" {
		headers["Authorization"] = "Bearer " + req.AccessToken
	}

	result := fiber.Map{
		"request_headers": headers,
		"debugger": fiber.Map{
			"body_sha256_hex":  bodySHA256,
			"canonical_string": canonical,
			"signature":        signature,
		},
	}

	if req.Execute {
		liveResp, liveErr := h.callGatewayLoopback(req.Method, fullRoutePath, sortedQuery, bodyBytes, appID, timestamp, nonce, signature, req.AccessToken)
		if liveErr != nil {
			result["live_response"] = fiber.Map{"error": liveErr.Error()}
		} else {
			result["live_response"] = liveResp
		}
	}

	return response.Success(c, "Tính toán chữ ký thành công.", result)
}

// sortedQueryFromMap PHẢI dùng cùng quy ước escape với gateway thật (xem
// cryptoutil.RFC3986QueryEscape) — nếu không, Simulator sẽ tự ký/tự verify "khớp" với chính
// nó (cùng một lỗi ở cả 2 đầu che mất bug) nhưng lệch với client thật bên ngoài.
func sortedQueryFromMap(q map[string]string) string {
	if len(q) == 0 {
		return ""
	}
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, cryptoutil.RFC3986QueryEscape(k)+"="+cryptoutil.RFC3986QueryEscape(q[k]))
	}
	return strings.Join(parts, "&")
}

func (h *Handlers) callGatewayLoopback(method, routePath, sortedQuery string, body []byte, appID, timestamp, nonce, signature, accessToken string) (fiber.Map, error) {
	target := "http://127.0.0.1:" + h.Cfg.AppPort + routePath
	if sortedQuery != "" {
		target += "?" + sortedQuery
	}
	httpReq, err := http.NewRequest(method, target, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("X-App-ID", appID)
	httpReq.Header.Set("X-Timestamp", timestamp)
	httpReq.Header.Set("X-Nonce", nonce)
	httpReq.Header.Set("X-Signature", signature)
	httpReq.Header.Set("X-Platform", "android")
	httpReq.Header.Set("X-App-Version", "simulator")
	if accessToken != "" {
		httpReq.Header.Set("Authorization", "Bearer "+accessToken)
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("gọi Gateway thất bại: %w", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)

	var parsed interface{}
	_ = json.Unmarshal(respBody, &parsed)

	return fiber.Map{
		"http_status": resp.StatusCode,
		"request_id":  resp.Header.Get("X-Request-Id"),
		"body":        parsed,
	}, nil
}
