package middleware

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/redis/go-redis/v9"

	"dev1002-api-center/core-api/internal/database"
)

const crockford32 = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// newULIDLike sinh một chuỗi 26 ký tự đơn điệu-gần-đúng theo thời gian (dạng ULID rút gọn),
// đủ để làm request_id duy nhất, có thể sắp xếp theo thời gian tạo.
func newULIDLike() string {
	ms := uint64(time.Now().UnixMilli())
	var timePart [10]byte
	for i := 9; i >= 0; i-- {
		timePart[i] = crockford32[ms%32]
		ms /= 32
	}
	randBytes := make([]byte, 16)
	_, _ = rand.Read(randBytes)
	var randPart [16]byte
	for i, b := range randBytes {
		randPart[i] = crockford32[int(b)%32]
	}
	var sb strings.Builder
	sb.Write(timePart[:])
	sb.Write(randPart[:])
	return sb.String()
}

// RequestIDLogger gắn mã trace request_id (X-Request-ID) vào context & response header
// (bước 1 Request Lifecycle). Sau khi response trả về: nếu HTTP status là 4xx/5xx thì ghi
// lại vào core.request_logs (SCR-07); đồng thời với mọi request vào /api/v1/*, cộng dồn
// bộ đếm tổng lượt gọi/tỷ lệ lỗi/độ trễ trong Redis để phục vụ SCR-02 (Tổng quan Hệ thống).
func RequestIDLogger(db *database.DB, rdb *redis.Client) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id := c.Get(fiber.HeaderXRequestID)
		if id == "" {
			id = "req_" + newULIDLike()
		}
		c.Locals("request_id", id)
		c.Set(fiber.HeaderXRequestID, id)

		start := time.Now()
		err := c.Next()
		elapsedMs := time.Since(start).Milliseconds()

		status := c.Response().StatusCode()
		isGatewayPath := strings.HasPrefix(c.Path(), "/api/v1/")
		if isGatewayPath {
			go recordMetrics(rdb, status, elapsedMs)
		}
		if status >= 400 {
			// Fiber tái sử dụng *fiber.Ctx ngay sau khi handler trả về (fasthttp pooling),
			// nên phải trích xuất toàn bộ giá trị cần dùng TRƯỚC KHI chạy goroutine nền.
			var envelope struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			}
			_ = json.Unmarshal(c.Response().Body(), &envelope)
			appCode, _ := c.Locals("app_code").(string)
			endpointCode, _ := c.Locals("endpoint_code").(string)
			method, path, ip := c.Method(), c.Path(), c.IP()

			go logFailedRequest(db, id, status, appCode, endpointCode, method, path, ip, envelope.Code, envelope.Message)
		}
		return err
	}
}

// recordMetrics cộng dồn số liệu theo ngày (UTC) vào Redis: total, failed, và danh sách độ
// trễ (giới hạn 5000 phần tử gần nhất) để tính P95 gần đúng cho Tổng quan Hệ thống.
func recordMetrics(rdb *redis.Client, status int, elapsedMs int64) {
	ctx := context.Background()
	day := time.Now().UTC().Format("2006-01-02")
	pipe := rdb.TxPipeline()
	pipe.Incr(ctx, "stats:"+day+":total")
	if status >= 400 {
		pipe.Incr(ctx, "stats:"+day+":failed")
	}
	pipe.LPush(ctx, "stats:"+day+":latency_ms", elapsedMs)
	pipe.LTrim(ctx, "stats:"+day+":latency_ms", 0, 4999)
	pipe.Expire(ctx, "stats:"+day+":total", 48*time.Hour)
	pipe.Expire(ctx, "stats:"+day+":failed", 48*time.Hour)
	pipe.Expire(ctx, "stats:"+day+":latency_ms", 48*time.Hour)
	_, _ = pipe.Exec(ctx)
}

func logFailedRequest(db *database.DB, requestID string, status int, appCode, endpointCode, method, path, ip, errorCode, message string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, _ = db.Pool.Exec(ctx, `
		INSERT INTO core.request_logs
			(request_id, app_code, endpoint_code, http_method, route_path, http_status, error_code, message, client_ip)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		requestID, appCode, endpointCode, method, path, status, errorCode, message, ip)
}
