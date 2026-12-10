// Package motobrawl (telemetry.go) — Đợt 4 (motobrawl_api_orders_batch4.md, yêu cầu người dùng
// 2026-12-10): TRACK_EVENTS nhận lô sự kiện sử dụng/kỹ thuật (FPS, lỗi, thời gian tải) do game tự
// gom và gửi định kỳ. Máy chủ CHỈ GHI LẠI — không ảnh hưởng ví/kho đồ/bảng xếp hạng (khác với
// REPORT_STATS ở stats.go, vẫn giữ nguyên vai trò cộng dồn thống kê/nhiệm vụ).
//
// context (platform/device_class/...) được LẶP vào MỖI dòng sự kiện thay vì tách bảng session
// riêng, vì ADMIN_TELEMETRY_SUMMARY (telemetryadmin.go) cần lọc theo build/embed_host/
// device_class trực tiếp trên từng dòng mà không phải JOIN thêm bảng.
//
// Chống trùng theo đúng mục 2: UNIQUE (device_id, client_event_id) — ghi bằng 1 câu INSERT nhiều
// dòng kèm ON CONFLICT DO NOTHING RETURNING để biết chính xác dòng nào được ghi (accepted) và
// dòng nào bị trùng (duplicates) trong ĐÚNG 1 lượt round-trip, đạt mục tiêu "< 100ms" mà không cần
// thêm hàng đợi/worker (hạ tầng không có sẵn trong codebase này).
package motobrawl

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

const (
	telemetryMaxEvents          = 100
	telemetryMaxBodyBytes       = 64 * 1024
	telemetryRateLimitPerMinute = 20
)

var (
	telemetryDeviceIDRegex = regexp.MustCompile(`^[A-Za-z0-9_-]{16,40}$`)
	telemetryBuildRegex    = regexp.MustCompile(`^v\d+$`)
)

var telemetryPlatforms = map[string]bool{"web": true, "android": true, "ios": true}

// telemetryDeviceClasses dùng chung cho cả TRACK_EVENTS (context.device_class) và
// ADMIN_TELEMETRY_SUMMARY (filter query ?device_class=, xem telemetryadmin.go).
var telemetryDeviceClasses = map[string]bool{"mobile": true, "tablet": true, "desktop": true}

// validTelemetryEventNames đúng theo danh mục mục 6 — tên ngoài danh mục bị bỏ qua (đếm vào
// "rejected") để hai bên luôn khớp nhau; thêm tên mới sẽ được báo trước (không tự suy diễn thêm).
var validTelemetryEventNames = map[string]bool{
	"session_start": true, "session_end": true,
	"load_done": true, "load_fail": true,
	"screen_view": true,
	"auth_done":   true,
	"tutorial":    true,
	"race_start":  true, "race_end": true, "item_use": true,
	"shop_buy": true, "shop_blocked": true,
	"hub_claim":   true,
	"perf_sample": true, "js_error": true, "api_error": true, "net_sample": true,
}

var (
	errTelemetryInvalid     = apperrors.New(422, "MOTO_TELEMETRY_INVALID", "Dữ liệu thống kê không hợp lệ.")
	errTelemetryTooLarge    = apperrors.New(413, "MOTO_TELEMETRY_TOO_LARGE", "Lô sự kiện quá lớn.")
	errTelemetryRateLimited = apperrors.New(429, "MOTO_TELEMETRY_RATE_LIMITED", "Gửi quá nhanh.")
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "TRACK_EVENTS", HTTPMethod: "POST", RoutePath: "/telemetry/events",
		Description: "Nhận 1 lô sự kiện sử dụng/kỹ thuật (FPS, lỗi, thời gian tải) do game tự gom và gửi định kỳ (~30s/lần). Chỉ ghi lại, KHÔNG ảnh hưởng ví/kho đồ/bảng xếp hạng.",
		AuthLevel:   "APP_SIGN", // User JWT tuỳ chọn: xem middleware/gateway.go Dispatch, nhánh RequireUserJWT=false — có token hợp lệ thì gắn user_id, token sai/hết hạn/không gửi thì coi như khách, KHÔNG trả 401.
		RequestSchema: []workspaces.ParamSpec{
			{Name: "device_id", In: "body", Type: "string", Required: true, MinLength: 16, MaxLength: 40},
			{Name: "session_id", In: "body", Type: "string", Required: true, MinLength: 16, MaxLength: 40},
			{Name: "build", In: "body", Type: "string", Required: true, MaxLength: 12},
			{Name: "sent_at", In: "body", Type: "number", Required: true},
			{Name: "context", In: "body", Type: "object", Required: true, Description: "{platform,device_class,is_guest,os?,browser?,screen?,gpu?,lang?,quality?,embed_host?} — gửi kèm mọi lô."},
			{Name: "events", In: "body", Type: "array", Required: true, Description: "1-100 phần tử {id,name,ts,seq,props?} — xem danh mục sự kiện ở mô tả nghiệp vụ."},
		},
		SuccessSample: map[string]interface{}{"accepted": 4, "duplicates": 0, "rejected": 0, "server_time": "2026-12-10T06:20:00Z"},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_TELEMETRY_INVALID", HTTPStatus: 422, Message: "Dữ liệu thống kê không hợp lệ."},
			{Code: "MOTO_TELEMETRY_TOO_LARGE", HTTPStatus: 413, Message: "Lô sự kiện quá lớn."},
			{Code: "MOTO_TELEMETRY_RATE_LIMITED", HTTPStatus: 429, Message: "Gửi quá nhanh."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-10", Note: "Khởi tạo ghi nhận telemetry."}},
		Handler:   handleTrackEvents,
	})
}

// telemetryContext giữ các trường context đã qua kiểm tra, dùng lặp lại cho mọi dòng sự kiện
// trong cùng 1 lô (xem comment đầu file).
type telemetryContext struct {
	platform, deviceClass                              string
	os, browser, screen, gpu, lang, quality, embedHost string
	isGuest                                            bool
}

// parseTelemetryContext kiểm tra khối "context" — platform/device_class/is_guest là BẮT BUỘC
// (dùng để lọc ở ADMIN_TELEMETRY_SUMMARY và ghi cột NOT NULL), các trường còn lại tuỳ chọn và chỉ
// bị cắt cho vừa độ dài cột, không chặn cả lô nếu sai định dạng/enum (đây là trường thông tin mô
// tả, không phải điều kiện nghiệp vụ).
func parseTelemetryContext(m map[string]interface{}) (telemetryContext, bool) {
	ctx := telemetryContext{}
	ctx.platform, _ = m["platform"].(string)
	ctx.deviceClass, _ = m["device_class"].(string)
	isGuest, hasIsGuest := m["is_guest"].(bool)
	if !telemetryPlatforms[ctx.platform] || !telemetryDeviceClasses[ctx.deviceClass] || !hasIsGuest {
		return ctx, false
	}
	ctx.isGuest = isGuest
	ctx.os = truncateTelemetryString(m["os"], 20)
	ctx.browser = truncateTelemetryString(m["browser"], 20)
	ctx.screen = truncateTelemetryString(m["screen"], 20)
	ctx.gpu = truncateTelemetryString(m["gpu"], 60)
	ctx.lang = truncateTelemetryString(m["lang"], 5)
	ctx.quality = truncateTelemetryString(m["quality"], 5)
	ctx.embedHost = truncateTelemetryString(m["embed_host"], 60)
	return ctx, true
}

func truncateTelemetryString(raw interface{}, max int) string {
	s, _ := raw.(string)
	if len(s) > max {
		return s[:max]
	}
	return s
}

// telemetryEventRow là 1 sự kiện đã qua kiểm tra, sẵn sàng ghi vào telemetry_events.
type telemetryEventRow struct {
	id       string
	name     string
	ts       time.Time
	seq      int
	propsRaw []byte
}

// parseTelemetryEvent kiểm tra 1 phần tử của "events" theo mục 3 — sai bất kỳ trường bắt buộc
// nào (object/id/name trong danh mục/ts/seq) hoặc props sai khuôn dạng (mục 1 lưu ý backend:
// không lồng, giá trị chỉ string ≤200/number/boolean, ≤20 khoá) thì trả về false để hàm gọi đếm
// vào "rejected" — KHÔNG làm hỏng phần còn lại của lô (yêu cầu mục 2).
func parseTelemetryEvent(raw interface{}) (telemetryEventRow, bool) {
	m, ok := raw.(map[string]interface{})
	if !ok {
		return telemetryEventRow{}, false
	}
	id, _ := m["id"].(string)
	name, _ := m["name"].(string)
	tsF, hasTs := m["ts"].(float64)
	seqF, hasSeq := m["seq"].(float64)
	if len(id) < 8 || len(id) > 40 || !validTelemetryEventNames[name] || !hasTs || !hasSeq || seqF < 0 {
		return telemetryEventRow{}, false
	}
	props, ok := parseTelemetryProps(m["props"])
	if !ok {
		return telemetryEventRow{}, false
	}
	propsJSON, err := json.Marshal(props)
	if err != nil {
		return telemetryEventRow{}, false
	}
	return telemetryEventRow{id: id, name: name, ts: time.UnixMilli(int64(tsF)).UTC(), seq: int(seqF), propsRaw: propsJSON}, true
}

// parseTelemetryProps: props vắng mặt coi như rỗng (hợp lệ); có mặt thì phải là object, ≤20 khoá,
// giá trị chỉ string (≤200 ký tự) / number / boolean — không lồng object/array (mục 1).
func parseTelemetryProps(raw interface{}) (map[string]interface{}, bool) {
	if raw == nil {
		return map[string]interface{}{}, true
	}
	m, ok := raw.(map[string]interface{})
	if !ok || len(m) > 20 {
		return nil, false
	}
	for _, v := range m {
		switch vv := v.(type) {
		case string:
			if len(vv) > 200 {
				return nil, false
			}
		case float64, bool:
			// hợp lệ
		default:
			return nil, false
		}
	}
	return m, true
}

// checkTelemetryRateLimit áp dụng đúng mục 5: tối đa 20 lô/phút/device_id — tách biệt với
// rate_limit_rpm chung của app (middleware.RateLimiter, theo header X-Device-ID/IP, không phải
// device_id trong body) vì đây là giới hạn RIÊNG theo device_id do GAME tự sinh. Cùng kiểu dùng
// workspaces.Redis() như checkMFARateLimit (kbookmark/mfa.go) — bỏ qua (không chặn) nếu Redis
// chưa cấu hình, không làm hỏng game vì thiếu hạ tầng phụ.
func checkTelemetryRateLimit(c *fiber.Ctx, deviceID string) *apperrors.AppError {
	rdb := workspaces.Redis()
	if rdb == nil {
		return nil
	}
	key := fmt.Sprintf("rl:motobrawl:telemetry:%s:%d", deviceID, time.Now().Unix()/60)
	count, err := rdb.Incr(c.Context(), key).Result()
	if err != nil {
		return apperrors.ErrInternal
	}
	if count == 1 {
		rdb.Expire(c.Context(), key, 65*time.Second)
	}
	if count > telemetryRateLimitPerMinute {
		return errTelemetryRateLimited
	}
	return nil
}

// loadTelemetryEnabled đọc app_config (key='telemetry').enabled — THIẾU dòng này (app_config
// chưa có key='telemetry') nghĩa là tắt, giống đúng quy ước "thiếu khối telemetry thì coi như
// enabled: false" ở GET_CONFIG (mục 59).
func loadTelemetryEnabled(c *fiber.Ctx, tx pgx.Tx) (bool, *apperrors.AppError) {
	var raw []byte
	err := tx.QueryRow(c.Context(), `SELECT value FROM app_config WHERE key = 'telemetry'`).Scan(&raw)
	if err != nil {
		if err == pgx.ErrNoRows {
			return false, nil
		}
		return false, apperrors.ErrInternal
	}
	var cfg struct {
		Enabled bool `json:"enabled"`
	}
	_ = json.Unmarshal(raw, &cfg)
	return cfg.Enabled, nil
}

func handleTrackEvents(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	if len(c.Body()) > telemetryMaxBodyBytes {
		return nil, errTelemetryTooLarge
	}

	deviceID := stringField(body, "device_id")
	sessionID := stringField(body, "session_id")
	build := stringField(body, "build")
	_, hasSentAt := numberField(body, "sent_at")
	contextRaw, _ := body["context"].(map[string]interface{})
	eventsRaw, _ := body["events"].([]interface{})

	if !telemetryDeviceIDRegex.MatchString(deviceID) || !telemetryDeviceIDRegex.MatchString(sessionID) ||
		!telemetryBuildRegex.MatchString(build) || !hasSentAt || contextRaw == nil || len(eventsRaw) == 0 {
		return nil, errTelemetryInvalid
	}
	if len(eventsRaw) > telemetryMaxEvents {
		return nil, errTelemetryTooLarge
	}
	ctx, ok := parseTelemetryContext(contextRaw)
	if !ok {
		return nil, errTelemetryInvalid
	}
	if aerr := checkTelemetryRateLimit(c, deviceID); aerr != nil {
		return nil, aerr
	}

	enabled, aerr := loadTelemetryEnabled(c, tx)
	if aerr != nil {
		return nil, aerr
	}
	serverTime := time.Now().UTC()
	if !enabled {
		return map[string]interface{}{"accepted": 0, "duplicates": 0, "rejected": 0, "server_time": serverTime}, nil
	}

	rows := make([]telemetryEventRow, 0, len(eventsRaw))
	rejected := 0
	for _, raw := range eventsRaw {
		row, ok := parseTelemetryEvent(raw)
		if !ok {
			rejected++
			continue
		}
		rows = append(rows, row)
	}

	userID := nullableString(currentUserID(c))
	accepted, duplicates, aerr := insertTelemetryEvents(c, tx, deviceID, sessionID, userID, build, ctx, rows)
	if aerr != nil {
		return nil, aerr
	}

	return map[string]interface{}{
		"accepted": accepted, "duplicates": duplicates, "rejected": rejected, "server_time": serverTime,
	}, nil
}

// insertTelemetryEvents ghi mọi dòng hợp lệ bằng 1 câu INSERT nhiều dòng (xem comment đầu file) —
// ON CONFLICT (device_id, client_event_id) DO NOTHING RETURNING client_event_id cho biết CHÍNH
// XÁC bao nhiêu dòng mới (accepted); số còn lại là trùng (duplicates).
func insertTelemetryEvents(c *fiber.Ctx, tx pgx.Tx, deviceID, sessionID string, userID interface{}, build string, ctx telemetryContext, rows []telemetryEventRow) (accepted, duplicates int, aerr *apperrors.AppError) {
	if len(rows) == 0 {
		return 0, 0, nil
	}

	const colsPerRow = 19
	var sb strings.Builder
	sb.WriteString(`INSERT INTO telemetry_events (device_id, session_id, user_id, build, client_event_id, name, client_ts, seq, props, platform, device_class, os, browser, screen, gpu, lang, quality, embed_host, is_guest) VALUES `)
	args := make([]interface{}, 0, len(rows)*colsPerRow)
	for i, r := range rows {
		if i > 0 {
			sb.WriteString(",")
		}
		base := i*colsPerRow + 1
		sb.WriteString("(")
		for j := 0; j < colsPerRow; j++ {
			if j > 0 {
				sb.WriteString(",")
			}
			sb.WriteString(fmt.Sprintf("$%d", base+j))
		}
		sb.WriteString(")")
		args = append(args,
			deviceID, sessionID, userID, build, r.id, r.name, r.ts, r.seq, r.propsRaw,
			ctx.platform, ctx.deviceClass, nullableString(ctx.os), nullableString(ctx.browser), nullableString(ctx.screen),
			nullableString(ctx.gpu), nullableString(ctx.lang), nullableString(ctx.quality), nullableString(ctx.embedHost), ctx.isGuest,
		)
	}
	sb.WriteString(` ON CONFLICT (device_id, client_event_id) DO NOTHING RETURNING client_event_id`)

	resRows, err := tx.Query(c.Context(), sb.String(), args...)
	if err != nil {
		return 0, 0, apperrors.ErrInternal
	}
	defer resRows.Close()
	for resRows.Next() {
		accepted++
	}
	if err := resRows.Err(); err != nil {
		return 0, 0, apperrors.ErrInternal
	}
	return accepted, len(rows) - accepted, nil
}
