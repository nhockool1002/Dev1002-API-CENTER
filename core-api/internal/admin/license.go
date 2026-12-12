// Package admin (license.go) — CMS cho hệ thống Cấp phép & Quyền sử dụng (License/
// Entitlement) dùng chung cho mọi ứng dụng: xem/tạo Plan, phát hành & tra cứu Key, tạo/gia
// hạn/hủy Subscription. Đây là hạ tầng MỚI, cộng thêm — chưa app nào gọi tới endpoint Verify
// (xem internal/license), nên không rủi ro với các app đang kết nối. Theo cùng RBAC với
// Data Browser/Motobrawl CMS: mọi role được gán app xem được, ghi/sửa/xoá giới hạn Super
// Admin & App Manager (Developer chỉ đọc).
package admin

import (
	"errors"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v2"

	"dev1002-api-center/core-api/internal/license"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/response"
)

// ---------- Plans ----------

func (h *Handlers) ListLicensePlans(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	plans, err := h.License.ListPlans(c.Context(), appCode)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	return response.Success(c, "Danh sách Plan.", plans)
}

type createLicensePlanRequest struct {
	PlanCode     string                 `json:"plan_code"`
	Name         string                 `json:"name"`
	Type         string                 `json:"type"`
	MaxDevices   int                    `json:"max_devices"`
	DurationDays *int                   `json:"duration_days"`
	FeatureFlags map[string]interface{} `json:"feature_flags"`
}

func (h *Handlers) CreateLicensePlan(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	var req createLicensePlanRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Fail(c, apperrors.ErrInvalidJSON)
	}

	var fieldErrs []response.FieldError
	if req.PlanCode == "" {
		fieldErrs = append(fieldErrs, response.FieldError{Field: "plan_code", Reason: "plan_code là bắt buộc."})
	}
	if req.Name == "" {
		fieldErrs = append(fieldErrs, response.FieldError{Field: "name", Reason: "Tên Plan là bắt buộc."})
	}
	if req.Type != license.PlanOneTimeKey && req.Type != license.PlanSubscription {
		fieldErrs = append(fieldErrs, response.FieldError{Field: "type", Reason: "type phải là 'one_time_key' hoặc 'subscription'."})
	}
	if req.MaxDevices < 1 {
		req.MaxDevices = 1
	}
	if req.DurationDays != nil && *req.DurationDays <= 0 {
		fieldErrs = append(fieldErrs, response.FieldError{Field: "duration_days", Reason: "duration_days phải > 0 nếu có."})
	}
	if len(fieldErrs) > 0 {
		return response.Fail(c, apperrors.ErrInvalidParameters, fieldErrs...)
	}

	plan, err := h.License.CreatePlan(c.Context(), license.CreatePlanInput{
		AppCode: appCode, PlanCode: req.PlanCode, Name: req.Name, Type: req.Type,
		MaxDevices: req.MaxDevices, DurationDays: req.DurationDays, FeatureFlags: req.FeatureFlags,
	})
	if err != nil {
		if isUniqueViolation(err) {
			return response.Fail(c, apperrors.ErrAlreadyExists)
		}
		return response.Fail(c, apperrors.ErrInternal)
	}

	h.auditLog(c, claimsFrom(c).Email, "CREATE_LICENSE_PLAN", appCode, fiber.Map{"plan_code": req.PlanCode, "type": req.Type})
	return response.Created(c, "Tạo Plan thành công.", plan)
}

type setPlanActiveRequest struct {
	IsActive bool `json:"is_active"`
}

func (h *Handlers) SetLicensePlanActive(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	planID := c.Params("plan_id")
	var req setPlanActiveRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Fail(c, apperrors.ErrInvalidJSON)
	}

	if err := h.License.SetPlanActive(c.Context(), planID, req.IsActive); err != nil {
		if errors.Is(err, license.ErrPlanNotFound) {
			return response.Fail(c, apperrors.ErrNotFound)
		}
		return response.Fail(c, apperrors.ErrInternal)
	}

	h.auditLog(c, claimsFrom(c).Email, "UPDATE_LICENSE_PLAN_ACTIVE", appCode, fiber.Map{"plan_id": planID, "is_active": req.IsActive})
	return response.Success(c, "Đã cập nhật trạng thái Plan.", fiber.Map{"plan_id": planID, "is_active": req.IsActive})
}

// ---------- Keys ----------

func (h *Handlers) ListLicenseKeys(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	page, _ := strconv.Atoi(c.Query("page", "1"))
	limit, _ := strconv.Atoi(c.Query("limit", "50"))

	keys, total, err := h.License.ListKeys(c.Context(), license.KeyFilter{
		AppCode: appCode, Status: c.Query("status"), Search: c.Query("q"), Page: page, Limit: limit,
	})
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	return response.Success(c, "Danh sách License Key.", fiber.Map{
		"keys": keys, "total": total, "page": page, "limit": limit,
	})
}

type issueLicenseKeysRequest struct {
	PlanID         string  `json:"plan_id"`
	Count          int     `json:"count"`
	MaxActivations int     `json:"max_activations"`
	IssuedToUserID *string `json:"issued_to_user_id"`
}

func (h *Handlers) IssueLicenseKeys(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	var req issueLicenseKeysRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Fail(c, apperrors.ErrInvalidJSON)
	}
	if req.PlanID == "" {
		return response.Fail(c, apperrors.ErrInvalidParameters, response.FieldError{Field: "plan_id", Reason: "plan_id là bắt buộc."})
	}
	if req.Count < 1 {
		req.Count = 1
	}

	keys, err := h.License.IssueKeys(c.Context(), req.PlanID, req.Count, req.MaxActivations, req.IssuedToUserID)
	if err != nil {
		if errors.Is(err, license.ErrPlanNotFound) {
			return response.Fail(c, apperrors.ErrNotFound)
		}
		return response.Fail(c, apperrors.ErrInternal)
	}

	h.auditLog(c, claimsFrom(c).Email, "ISSUE_LICENSE_KEYS", appCode, fiber.Map{"plan_id": req.PlanID, "count": req.Count})
	return response.Created(c, "Phát hành License Key thành công.", keys)
}

type revokeLicenseKeyRequest struct {
	Reason string `json:"reason"`
}

func (h *Handlers) RevokeLicenseKey(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	keyCode := c.Params("key_code")
	var req revokeLicenseKeyRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Fail(c, apperrors.ErrInvalidJSON)
	}
	if req.Reason == "" {
		return response.Fail(c, apperrors.ErrInvalidParameters, response.FieldError{Field: "reason", Reason: "Lý do thu hồi là bắt buộc (lưu vào nhật ký kiểm toán)."})
	}

	if err := h.License.RevokeKey(c.Context(), keyCode, req.Reason); err != nil {
		if errors.Is(err, license.ErrKeyNotFound) {
			return response.Fail(c, apperrors.ErrNotFound)
		}
		return response.Fail(c, apperrors.ErrInternal)
	}

	h.auditLog(c, claimsFrom(c).Email, "REVOKE_LICENSE_KEY", appCode, fiber.Map{"key_code": keyCode, "reason": req.Reason})
	return response.Success(c, "Đã thu hồi License Key.", fiber.Map{"key_code": keyCode})
}

// ---------- Subscriptions ----------

func (h *Handlers) ListLicenseSubscriptions(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	page, _ := strconv.Atoi(c.Query("page", "1"))
	limit, _ := strconv.Atoi(c.Query("limit", "50"))

	subs, total, err := h.License.ListSubscriptions(c.Context(), license.SubscriptionFilter{
		AppCode: appCode, UserID: c.Query("user_id"), Status: c.Query("status"), Page: page, Limit: limit,
	})
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	return response.Success(c, "Danh sách Subscription.", fiber.Map{
		"subscriptions": subs, "total": total, "page": page, "limit": limit,
	})
}

type createLicenseSubscriptionRequest struct {
	UserID    string `json:"user_id"`
	PlanID    string `json:"plan_id"`
	ExtraDays int    `json:"extra_days"` // số ngày hiệu lực kể từ bây giờ; 0 = không có hạn (vĩnh viễn)
	AutoRenew bool   `json:"auto_renew"`
	Source    string `json:"source"`
}

func (h *Handlers) CreateLicenseSubscription(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	var req createLicenseSubscriptionRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Fail(c, apperrors.ErrInvalidJSON)
	}
	if req.UserID == "" || req.PlanID == "" {
		return response.Fail(c, apperrors.ErrInvalidParameters,
			response.FieldError{Field: "user_id/plan_id", Reason: "user_id và plan_id là bắt buộc."})
	}

	var expiresAt *time.Time
	if req.ExtraDays > 0 {
		t := time.Now().AddDate(0, 0, req.ExtraDays)
		expiresAt = &t
	}

	sub, err := h.License.CreateSubscription(c.Context(), license.CreateSubscriptionInput{
		AppCode: appCode, UserID: req.UserID, PlanID: req.PlanID,
		ExpiresAt: expiresAt, AutoRenew: req.AutoRenew, Source: req.Source,
	})
	if err != nil {
		if errors.Is(err, license.ErrPlanNotFound) {
			return response.Fail(c, apperrors.ErrNotFound)
		}
		return response.Fail(c, apperrors.ErrInternal)
	}

	h.auditLog(c, claimsFrom(c).Email, "CREATE_LICENSE_SUBSCRIPTION", appCode, fiber.Map{"user_id": req.UserID, "plan_id": req.PlanID})
	return response.Created(c, "Tạo Subscription thành công.", sub)
}

type extendLicenseSubscriptionRequest struct {
	ExtraDays int `json:"extra_days"`
}

func (h *Handlers) ExtendLicenseSubscription(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	id := c.Params("subscription_id")
	var req extendLicenseSubscriptionRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Fail(c, apperrors.ErrInvalidJSON)
	}
	if req.ExtraDays < 1 {
		return response.Fail(c, apperrors.ErrInvalidParameters, response.FieldError{Field: "extra_days", Reason: "extra_days phải > 0."})
	}

	sub, err := h.License.ExtendSubscription(c.Context(), id, req.ExtraDays)
	if err != nil {
		if errors.Is(err, license.ErrSubNotFound) {
			return response.Fail(c, apperrors.ErrNotFound)
		}
		return response.Fail(c, apperrors.ErrInternal)
	}

	h.auditLog(c, claimsFrom(c).Email, "EXTEND_LICENSE_SUBSCRIPTION", appCode, fiber.Map{"subscription_id": id, "extra_days": req.ExtraDays})
	return response.Success(c, "Đã gia hạn Subscription.", sub)
}

type revokeLicenseSubscriptionRequest struct {
	Reason string `json:"reason"`
}

func (h *Handlers) RevokeLicenseSubscription(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	id := c.Params("subscription_id")
	var req revokeLicenseSubscriptionRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Fail(c, apperrors.ErrInvalidJSON)
	}
	if req.Reason == "" {
		return response.Fail(c, apperrors.ErrInvalidParameters, response.FieldError{Field: "reason", Reason: "Lý do hủy là bắt buộc (lưu vào nhật ký kiểm toán)."})
	}

	if err := h.License.RevokeSubscription(c.Context(), id, req.Reason); err != nil {
		if errors.Is(err, license.ErrSubNotFound) {
			return response.Fail(c, apperrors.ErrNotFound)
		}
		return response.Fail(c, apperrors.ErrInternal)
	}

	h.auditLog(c, claimsFrom(c).Email, "REVOKE_LICENSE_SUBSCRIPTION", appCode, fiber.Map{"subscription_id": id, "reason": req.Reason})
	return response.Success(c, "Đã hủy Subscription.", fiber.Map{"subscription_id": id})
}
