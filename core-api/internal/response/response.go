// Package response implements chuẩn JSON Response dùng chung cho toàn bộ
// dev1002-api-center (mục 6.1 Tài liệu Kiến trúc & Kỹ thuật).
package response

import (
	"time"

	"github.com/gofiber/fiber/v2"

	apperrors "dev1002-api-center/core-api/internal/errors"
)

type FieldError struct {
	Field  string `json:"field"`
	Reason string `json:"reason"`
}

type Envelope struct {
	Success   bool         `json:"success"`
	Code      string       `json:"code"`
	Message   string       `json:"message"`
	RequestID string       `json:"request_id"`
	Timestamp int64        `json:"timestamp"`
	Data      interface{}  `json:"data,omitempty"`
	Errors    []FieldError `json:"errors,omitempty"`
}

func requestID(c *fiber.Ctx) string {
	if v, ok := c.Locals("request_id").(string); ok {
		return v
	}
	return c.GetRespHeader(fiber.HeaderXRequestID)
}

// Success trả HTTP 200 với envelope chuẩn.
func Success(c *fiber.Ctx, message string, data interface{}) error {
	return c.Status(fiber.StatusOK).JSON(Envelope{
		Success:   true,
		Code:      "SUCCESS",
		Message:   message,
		RequestID: requestID(c),
		Timestamp: time.Now().Unix(),
		Data:      data,
	})
}

// Created trả HTTP 201 với envelope chuẩn.
func Created(c *fiber.Ctx, message string, data interface{}) error {
	return c.Status(fiber.StatusCreated).JSON(Envelope{
		Success:   true,
		Code:      "SUCCESS",
		Message:   message,
		RequestID: requestID(c),
		Timestamp: time.Now().Unix(),
		Data:      data,
	})
}

// Fail trả lỗi theo danh mục mã lỗi tập trung (mục 6.2).
func Fail(c *fiber.Ctx, err *apperrors.AppError, fieldErrors ...FieldError) error {
	return c.Status(err.HTTPStatus).JSON(Envelope{
		Success:   false,
		Code:      err.Code,
		Message:   err.Message,
		RequestID: requestID(c),
		Timestamp: time.Now().Unix(),
		Errors:    fieldErrors,
	})
}
