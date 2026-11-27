package admin

import (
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
	})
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
