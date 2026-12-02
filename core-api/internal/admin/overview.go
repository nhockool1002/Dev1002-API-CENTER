package admin

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/response"
)

type schemaUsage struct {
	AppCode    string `json:"app_code"`
	AppName    string `json:"app_name"`
	SchemaName string `json:"schema_name"`
	Status     string `json:"status"`
	SizeBytes  int64  `json:"size_bytes"`
}

// Overview — SCR-02: Tổng request 24h, tỷ lệ thành công, độ trễ trung bình/P95,
// dung lượng từng schema app_* trong PostgreSQL và bộ nhớ Redis đang sử dụng.
func (h *Handlers) Overview(c *fiber.Ctx) error {
	ctx := c.Context()
	day := time.Now().UTC().Format("2006-01-02")

	total, _ := h.Redis.Get(ctx, "stats:"+day+":total").Int64()
	failed, _ := h.Redis.Get(ctx, "stats:"+day+":failed").Int64()
	latencies, _ := h.Redis.LRange(ctx, "stats:"+day+":latency_ms", 0, -1).Result()

	avgMs, p95Ms := computeLatencyStats(latencies)
	successRate := 100.0
	if total > 0 {
		successRate = 100.0 * float64(total-failed) / float64(total)
	}

	rows, err := h.DB.Pool.Query(ctx, `
		SELECT app_code, app_name, schema_name, status,
		       pg_total_relation_size(format('%I.%I', schema_name, 'users')) +
		       pg_total_relation_size(format('%I.%I', schema_name, 'devices')) +
		       pg_total_relation_size(format('%I.%I', schema_name, 'app_configs')) AS size_bytes
		FROM core.apps ORDER BY app_code`)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	defer rows.Close()

	schemas := []schemaUsage{}
	var appCount, activeCount int
	for rows.Next() {
		var s schemaUsage
		if err := rows.Scan(&s.AppCode, &s.AppName, &s.SchemaName, &s.Status, &s.SizeBytes); err != nil {
			continue
		}
		schemas = append(schemas, s)
		appCount++
		if s.Status == "ACTIVE" {
			activeCount++
		}
	}

	redisInfo, _ := h.Redis.Info(ctx, "memory").Result()
	redisUsedMemory := parseRedisUsedMemory(redisInfo)

	hourly, err := h.hourlyRequestBuckets(ctx)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	topErrors, err := h.topErrorCodes(ctx)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	byApp, err := h.requestsByApp(ctx)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}

	return response.Success(c, "Tổng quan hệ thống.", fiber.Map{
		"requests_24h": fiber.Map{
			"total":          total,
			"failed":         failed,
			"success_rate":   round2(successRate),
			"avg_latency_ms": avgMs,
			"p95_latency_ms": p95Ms,
		},
		"apps": fiber.Map{
			"total":  appCount,
			"active": activeCount,
		},
		"schemas":           schemas,
		"redis_used_memory": redisUsedMemory,
		"hourly_errors":     hourly,
		"top_error_codes":   topErrors,
		"errors_by_app_24h": byApp,
	})
}

type hourlyBucket struct {
	Hour       time.Time `json:"hour"`
	ErrorCount int64     `json:"error_count"`
}

// hourlyRequestBuckets — số request LỖI (4xx/5xx) theo từng giờ trong 24h gần nhất
// (bucket liên tục kể cả giờ không có lỗi nào, phục vụ biểu đồ đường ở Overview).
// Lưu ý: core.request_logs CHỈ ghi lại request lỗi (xem middleware.RequestIDLogger),
// nên bảng này không dùng được để suy ra tổng lưu lượng — tổng/tỷ lệ thành công thật sự
// lấy từ bộ đếm Redis (stats:{day}:total/failed) ở phần đầu Overview.
func (h *Handlers) hourlyRequestBuckets(ctx context.Context) ([]hourlyBucket, error) {
	rows, err := h.DB.Pool.Query(ctx, `
		SELECT gs.hour, COUNT(rl.id) AS error_count
		FROM generate_series(
		       date_trunc('hour', now() - interval '23 hours'),
		       date_trunc('hour', now()),
		       interval '1 hour'
		     ) AS gs(hour)
		LEFT JOIN core.request_logs rl ON date_trunc('hour', rl.created_at) = gs.hour
		GROUP BY gs.hour
		ORDER BY gs.hour`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []hourlyBucket{}
	for rows.Next() {
		var b hourlyBucket
		if err := rows.Scan(&b.Hour, &b.ErrorCount); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

type errorCodeCount struct {
	ErrorCode string `json:"error_code"`
	Count     int64  `json:"count"`
}

// topErrorCodes — mã lỗi xuất hiện nhiều nhất trong 24h gần nhất (top 8).
func (h *Handlers) topErrorCodes(ctx context.Context) ([]errorCodeCount, error) {
	rows, err := h.DB.Pool.Query(ctx, `
		SELECT error_code, COUNT(*) AS count
		FROM core.request_logs
		WHERE created_at >= now() - interval '24 hours' AND error_code IS NOT NULL AND error_code <> ''
		GROUP BY error_code
		ORDER BY count DESC
		LIMIT 8`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []errorCodeCount{}
	for rows.Next() {
		var e errorCodeCount
		if err := rows.Scan(&e.ErrorCode, &e.Count); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

type appRequestCount struct {
	AppCode    string `json:"app_code"`
	ErrorCount int64  `json:"error_count"`
}

// requestsByApp — số request LỖI (4xx/5xx) theo từng app trong 24h gần nhất. Cùng lưu ý
// về phạm vi dữ liệu như hourlyRequestBuckets ở trên — đây là lỗi theo app, không phải
// tổng lưu lượng theo app (hệ thống hiện không lưu tổng lưu lượng tách theo từng app).
func (h *Handlers) requestsByApp(ctx context.Context) ([]appRequestCount, error) {
	rows, err := h.DB.Pool.Query(ctx, `
		SELECT app_code, COUNT(*) AS error_count
		FROM core.request_logs
		WHERE created_at >= now() - interval '24 hours' AND app_code IS NOT NULL AND app_code <> ''
		GROUP BY app_code
		ORDER BY error_count DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []appRequestCount{}
	for rows.Next() {
		var a appRequestCount
		if err := rows.Scan(&a.AppCode, &a.ErrorCount); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func computeLatencyStats(raw []string) (avg float64, p95 float64) {
	if len(raw) == 0 {
		return 0, 0
	}
	values := make([]float64, 0, len(raw))
	var sum float64
	for _, v := range raw {
		n, err := strconv.ParseFloat(v, 64)
		if err != nil {
			continue
		}
		values = append(values, n)
		sum += n
	}
	if len(values) == 0 {
		return 0, 0
	}
	sort.Float64s(values)
	avg = sum / float64(len(values))
	idx := int(float64(len(values)) * 0.95)
	if idx >= len(values) {
		idx = len(values) - 1
	}
	p95 = values[idx]
	return round2(avg), round2(p95)
}

func round2(v float64) float64 {
	return float64(int(v*100)) / 100
}

func parseRedisUsedMemory(info string) string {
	for _, line := range strings.Split(info, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.HasPrefix(line, "used_memory_human:") {
			return strings.TrimPrefix(line, "used_memory_human:")
		}
	}
	return "unknown"
}
