// Package motobrawl (telemetryadmin.go) — ADMIN_TELEMETRY_SUMMARY (60 trong
// motobrawl_api_orders_batch4.md): số liệu tổng hợp theo ngày cho CMS, tính từ telemetry_events
// (xem telemetry.go). Theo đúng ghi chú mục 6 của order doc ("60 có thể làm sau, trong lúc đó
// truy vấn thẳng cơ sở dữ liệu"), đây là truy vấn trực tiếp trên dữ liệu thô — KHÔNG có job tính
// sẵn theo giờ, vì codebase này chưa có hạ tầng job/cron nào (không tự thêm mới chỉ để tối ưu 1
// API nội bộ CMS ít gọi).
//
// "Ngày" luôn tính theo GIỜ MÁY CHỦ (received_at, +7h quy đổi VN) theo đúng mục 2 của #58
// ("Đồng hồ máy người chơi có thể sai, nên báo cáo theo ngày dùng giờ máy chủ") — cùng quy ước
// +7h/-7h đã dùng ở todayVN() (wallet2.go) và loginStreakResetsAt (loginstreak.go).
package motobrawl

import (
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

var errTelemetryRangeInvalid = apperrors.New(422, "MOTO_TELEMETRY_RANGE_INVALID", "Khoảng thời gian không hợp lệ.")

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "ADMIN_TELEMETRY_SUMMARY", HTTPMethod: "GET", RoutePath: "/admin/telemetry/summary",
		Description: "Số liệu tổng hợp theo ngày cho màn thống kê CMS (hoạt động, retention, funnel, theo map, cửa hàng, hiệu năng, lỗi) tính từ dữ liệu TRACK_EVENTS. Chỉ CMS gọi — game không bao giờ gọi.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true, // Admin: cùng cơ chế requireAdmin() với các API /admin/* khác của app này (xem admin.go).
		RequestSchema: []workspaces.ParamSpec{
			{Name: "from", In: "query", Type: "string", Required: true, Description: "YYYY-MM-DD, giờ Việt Nam."},
			{Name: "to", In: "query", Type: "string", Required: true, Description: "YYYY-MM-DD, tối đa 90 ngày sau from."},
			{Name: "build", In: "query", Type: "string"},
			{Name: "embed_host", In: "query", Type: "string", Description: `"direct" = trang gốc (embed_host rỗng/NULL).`},
			{Name: "device_class", In: "query", Type: "string", Enum: []string{"mobile", "tablet", "desktop"}},
		},
		SuccessSample: map[string]interface{}{
			"range":     map[string]interface{}{"from": "2026-12-01", "to": "2026-12-10"},
			"daily":     []interface{}{map[string]interface{}{"date": "2026-12-10", "active_devices": 412, "active_users": 138, "new_devices": 96, "sessions": 655, "avg_session_s": 540, "races": 2104, "registrations": 21}},
			"retention": map[string]interface{}{"d1": 0.31, "d7": 0.12},
			"funnel":    map[string]interface{}{"session_start": 655, "load_done": 631, "race_start": 540, "race_end_win": 322, "auth_done": 21},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_TELEMETRY_RANGE_INVALID", HTTPStatus: 422, Message: "Khoảng thời gian không hợp lệ."},
			{Code: "MOTO_ADMIN_ONLY", HTTPStatus: 403, Message: "Chỉ tài khoản quản trị mới được gọi API này."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-10", Note: "Khởi tạo tổng hợp telemetry cho CMS."}},
		Handler:   handleAdminTelemetrySummary,
	})
}

// telemetryFilter gom điều kiện lọc chung cho mọi truy vấn của ADMIN_TELEMETRY_SUMMARY — khoảng
// ngày (BẮT BUỘC, theo giờ máy chủ +7h) và build/embed_host/device_class (tuỳ chọn, mục 3).
type telemetryFilter struct {
	fromDate, toDate, build, embedHost, deviceClass string
}

// whereClause trả về điều kiện WHERE (không gồm từ khoá "WHERE") cùng danh sách args theo đúng
// thứ tự $1, $2, ... bắt đầu từ startIdx — cho phép truy vấn gọi thêm điều kiện riêng (VD:
// name = $N) nối tiếp bằng len(args)+1 sau khi gọi hàm này.
func (f telemetryFilter) whereClause(startIdx int) (string, []interface{}) {
	args := []interface{}{f.fromDate, f.toDate}
	clause := fmt.Sprintf(`received_at >= ($%d::date - interval '7 hours') AND received_at < (($%d::date + interval '1 day') - interval '7 hours')`, startIdx, startIdx+1)
	idx := startIdx + 2
	if f.build != "" {
		clause += fmt.Sprintf(" AND build = $%d", idx)
		args = append(args, f.build)
		idx++
	}
	if f.embedHost != "" {
		if f.embedHost == "direct" {
			clause += " AND (embed_host IS NULL OR embed_host = '')"
		} else {
			clause += fmt.Sprintf(" AND embed_host = $%d", idx)
			args = append(args, f.embedHost)
			idx++
		}
	}
	if f.deviceClass != "" {
		clause += fmt.Sprintf(" AND device_class = $%d", idx)
		args = append(args, f.deviceClass)
	}
	return clause, args
}

func roundTo2(v float64) float64 {
	return math.Round(v*100) / 100
}

func handleAdminTelemetrySummary(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	if aerr := requireAdmin(c, tx, currentUserID(c)); aerr != nil {
		return nil, aerr
	}

	fromStr := c.Query("from")
	toStr := c.Query("to")
	deviceClass := c.Query("device_class")
	if deviceClass != "" && !telemetryDeviceClasses[deviceClass] {
		return nil, errTelemetryRangeInvalid
	}
	fromDate, err1 := time.Parse("2006-01-02", fromStr)
	toDate, err2 := time.Parse("2006-01-02", toStr)
	if err1 != nil || err2 != nil || toDate.Before(fromDate) || toDate.Sub(fromDate) > 90*24*time.Hour {
		return nil, errTelemetryRangeInvalid
	}

	filter := telemetryFilter{fromDate: fromStr, toDate: toStr, build: c.Query("build"), embedHost: c.Query("embed_host"), deviceClass: deviceClass}

	daily, aerr := queryTelemetryDaily(c, tx, filter)
	if aerr != nil {
		return nil, aerr
	}
	retention, aerr := queryTelemetryRetention(c, tx, fromStr, toStr)
	if aerr != nil {
		return nil, aerr
	}
	funnel, aerr := queryTelemetryFunnel(c, tx, filter)
	if aerr != nil {
		return nil, aerr
	}
	racesByMap, aerr := queryTelemetryRacesByMap(c, tx, filter)
	if aerr != nil {
		return nil, aerr
	}
	topItems, aerr := queryTelemetryItemAgg(c, tx, filter, "shop_buy")
	if aerr != nil {
		return nil, aerr
	}
	shopBlocked, aerr := queryTelemetryItemAgg(c, tx, filter, "shop_blocked")
	if aerr != nil {
		return nil, aerr
	}
	perf, aerr := queryTelemetryPerf(c, tx, filter)
	if aerr != nil {
		return nil, aerr
	}
	errs, aerr := queryTelemetryErrors(c, tx, filter)
	if aerr != nil {
		return nil, aerr
	}
	byHost, aerr := queryTelemetryByEmbedHost(c, tx, filter)
	if aerr != nil {
		return nil, aerr
	}

	return map[string]interface{}{
		"range":            map[string]interface{}{"from": fromStr, "to": toStr},
		"daily":            daily,
		"retention":        retention,
		"funnel":           funnel,
		"races_by_map":     racesByMap,
		"top_items_bought": topItems,
		"shop_blocked":     shopBlocked,
		"perf":             perf,
		"errors":           errs,
		"by_embed_host":    byHost,
	}, nil
}

// queryTelemetryDaily: active_devices/active_users/new_devices/sessions/races/registrations theo
// 1 truy vấn (new_devices = thiết bị mà lần xuất hiện ĐẦU TIÊN trong TOÀN BỘ dữ liệu — không chỉ
// trong khoảng lọc — rơi đúng vào ngày đó); avg_session_s tính riêng từ props.duration_s của
// session_end vì không gộp được vào FILTER (...) do cần ép kiểu numeric có điều kiện.
func queryTelemetryDaily(c *fiber.Ctx, tx pgx.Tx, f telemetryFilter) ([]map[string]interface{}, *apperrors.AppError) {
	where, args := f.whereClause(1)

	sql := `
		WITH first_seen AS (
			SELECT device_id, min(date(received_at + interval '7 hours')) AS first_day FROM telemetry_events GROUP BY device_id
		)
		SELECT date(te.received_at + interval '7 hours') AS d,
			count(DISTINCT te.device_id) AS active_devices,
			count(DISTINCT te.user_id) AS active_users,
			count(DISTINCT te.device_id) FILTER (WHERE fs.first_day = date(te.received_at + interval '7 hours')) AS new_devices,
			count(*) FILTER (WHERE te.name = 'session_start') AS sessions,
			count(*) FILTER (WHERE te.name = 'race_start') AS races,
			count(*) FILTER (WHERE te.name = 'auth_done') AS registrations
		FROM telemetry_events te
		JOIN first_seen fs ON fs.device_id = te.device_id
		WHERE ` + where + `
		GROUP BY d ORDER BY d`
	rows, err := tx.Query(c.Context(), sql, args...)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	result := []map[string]interface{}{}
	byDate := map[string]map[string]interface{}{}
	for rows.Next() {
		var d time.Time
		var activeDevices, activeUsers, newDevices, sessions, races, registrations int
		if err := rows.Scan(&d, &activeDevices, &activeUsers, &newDevices, &sessions, &races, &registrations); err != nil {
			return nil, apperrors.ErrInternal
		}
		dateStr := d.Format("2006-01-02")
		item := map[string]interface{}{
			"date": dateStr, "active_devices": activeDevices, "active_users": activeUsers,
			"new_devices": newDevices, "sessions": sessions, "avg_session_s": 0,
			"races": races, "registrations": registrations,
		}
		result = append(result, item)
		byDate[dateStr] = item
	}
	if err := rows.Err(); err != nil {
		return nil, apperrors.ErrInternal
	}

	avgSQL := `SELECT date(received_at + interval '7 hours') AS d, avg((props->>'duration_s')::numeric)
		FROM telemetry_events
		WHERE name = 'session_end' AND props->>'duration_s' ~ '^[0-9]+(\.[0-9]+)?$' AND ` + where + `
		GROUP BY d`
	avgRows, err := tx.Query(c.Context(), avgSQL, args...)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer avgRows.Close()
	for avgRows.Next() {
		var d time.Time
		var avgS float64
		if err := avgRows.Scan(&d, &avgS); err != nil {
			return nil, apperrors.ErrInternal
		}
		if item, ok := byDate[d.Format("2006-01-02")]; ok {
			item["avg_session_s"] = int(avgS)
		}
	}
	if err := avgRows.Err(); err != nil {
		return nil, apperrors.ErrInternal
	}
	return result, nil
}

// queryTelemetryRetention: d1/d7 = tỉ lệ thiết bị "mới" (lần xuất hiện đầu tiên rơi trong
// [from,to]) còn hoạt động đúng 1/7 ngày sau first_day — KHÔNG áp dụng filter build/embed_host/
// device_class (cohort tính trên toàn bộ lịch sử thiết bị, không gắn với 1 lát cắt build/host).
func queryTelemetryRetention(c *fiber.Ctx, tx pgx.Tx, fromStr, toStr string) (map[string]interface{}, *apperrors.AppError) {
	sql := `
		WITH first_seen AS (
			SELECT device_id, min(date(received_at + interval '7 hours')) AS first_day FROM telemetry_events GROUP BY device_id
		),
		cohort AS (
			SELECT device_id, first_day FROM first_seen WHERE first_day >= $1::date AND first_day <= $2::date
		),
		activity AS (
			SELECT DISTINCT device_id, date(received_at + interval '7 hours') AS d FROM telemetry_events
		)
		SELECT
			count(*) AS cohort_size,
			count(*) FILTER (WHERE EXISTS (SELECT 1 FROM activity a WHERE a.device_id = c.device_id AND a.d = c.first_day + 1)) AS d1,
			count(*) FILTER (WHERE EXISTS (SELECT 1 FROM activity a WHERE a.device_id = c.device_id AND a.d = c.first_day + 7)) AS d7
		FROM cohort c`
	var cohortSize, d1, d7 int
	if err := tx.QueryRow(c.Context(), sql, fromStr, toStr).Scan(&cohortSize, &d1, &d7); err != nil {
		return nil, apperrors.ErrInternal
	}
	if cohortSize == 0 {
		return map[string]interface{}{"d1": 0.0, "d7": 0.0}, nil
	}
	return map[string]interface{}{
		"d1": roundTo2(float64(d1) / float64(cohortSize)),
		"d7": roundTo2(float64(d7) / float64(cohortSize)),
	}, nil
}

// queryTelemetryFunnel: đếm TỔNG SỐ sự kiện (không phải thiết bị duy nhất) qua từng mốc — đơn
// giản và khớp với ví dụ của order doc (session_start trong funnel = sessions trong daily).
func queryTelemetryFunnel(c *fiber.Ctx, tx pgx.Tx, f telemetryFilter) (map[string]interface{}, *apperrors.AppError) {
	where, args := f.whereClause(1)
	sql := `SELECT
		count(*) FILTER (WHERE name = 'session_start') AS session_start,
		count(*) FILTER (WHERE name = 'load_done') AS load_done,
		count(*) FILTER (WHERE name = 'race_start') AS race_start,
		count(*) FILTER (WHERE name = 'race_end' AND props->>'result' = 'win') AS race_end_win,
		count(*) FILTER (WHERE name = 'auth_done') AS auth_done
	FROM telemetry_events WHERE ` + where
	var sessionStart, loadDone, raceStart, raceEndWin, authDone int
	if err := tx.QueryRow(c.Context(), sql, args...).Scan(&sessionStart, &loadDone, &raceStart, &raceEndWin, &authDone); err != nil {
		return nil, apperrors.ErrInternal
	}
	return map[string]interface{}{
		"session_start": sessionStart, "load_done": loadDone, "race_start": raceStart,
		"race_end_win": raceEndWin, "auth_done": authDone,
	}, nil
}

// queryTelemetryRacesByMap gộp 2 truy vấn (race_start theo map cho "starts", race_end theo map
// cho wins/wreck/bust/fuel/quit/avg_time_ms) ở tầng Go — map_id là props tự do của client, không
// có bảng tra cứu riêng để JOIN trong 1 câu SQL.
func queryTelemetryRacesByMap(c *fiber.Ctx, tx pgx.Tx, f telemetryFilter) ([]map[string]interface{}, *apperrors.AppError) {
	where, args := f.whereClause(1)

	starts := map[string]int{}
	startRows, err := tx.Query(c.Context(), `SELECT props->>'map_id', count(*) FROM telemetry_events WHERE name = 'race_start' AND props->>'map_id' IS NOT NULL AND `+where+` GROUP BY 1`, args...)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	for startRows.Next() {
		var mapID string
		var n int
		if err := startRows.Scan(&mapID, &n); err != nil {
			startRows.Close()
			return nil, apperrors.ErrInternal
		}
		starts[mapID] = n
	}
	if err := startRows.Err(); err != nil {
		startRows.Close()
		return nil, apperrors.ErrInternal
	}
	startRows.Close()

	type mapStat struct {
		wins, wreck, bust, fuel, quit int
		avgTimeMs                     float64
	}
	ends := map[string]mapStat{}
	endRows, err := tx.Query(c.Context(), `
		SELECT props->>'map_id',
			count(*) FILTER (WHERE props->>'result' = 'win'),
			count(*) FILTER (WHERE props->>'result' = 'wreck'),
			count(*) FILTER (WHERE props->>'result' = 'bust'),
			count(*) FILTER (WHERE props->>'result' = 'fuel'),
			count(*) FILTER (WHERE props->>'result' = 'quit'),
			COALESCE(avg((props->>'time_ms')::numeric), 0)
		FROM telemetry_events WHERE name = 'race_end' AND props->>'map_id' IS NOT NULL AND `+where+` GROUP BY 1`, args...)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	for endRows.Next() {
		var mapID string
		var st mapStat
		if err := endRows.Scan(&mapID, &st.wins, &st.wreck, &st.bust, &st.fuel, &st.quit, &st.avgTimeMs); err != nil {
			endRows.Close()
			return nil, apperrors.ErrInternal
		}
		ends[mapID] = st
	}
	if err := endRows.Err(); err != nil {
		endRows.Close()
		return nil, apperrors.ErrInternal
	}
	endRows.Close()

	seen := map[string]bool{}
	order := make([]string, 0, len(starts)+len(ends))
	for mapID := range starts {
		seen[mapID] = true
		order = append(order, mapID)
	}
	for mapID := range ends {
		if !seen[mapID] {
			seen[mapID] = true
			order = append(order, mapID)
		}
	}
	sort.Slice(order, func(i, j int) bool { return starts[order[i]] > starts[order[j]] })

	result := make([]map[string]interface{}, 0, len(order))
	for _, mapID := range order {
		st := ends[mapID]
		result = append(result, map[string]interface{}{
			"map_id": mapID, "starts": starts[mapID], "wins": st.wins, "wreck": st.wreck,
			"bust": st.bust, "fuel": st.fuel, "quit": st.quit, "avg_time_ms": int(st.avgTimeMs),
		})
	}
	return result, nil
}

// queryTelemetryItemAgg dùng chung cho top_items_bought (eventName="shop_buy") và shop_blocked
// (eventName="shop_blocked") — cùng khuôn {item_code, count}, top 10.
func queryTelemetryItemAgg(c *fiber.Ctx, tx pgx.Tx, f telemetryFilter, eventName string) ([]map[string]interface{}, *apperrors.AppError) {
	where, args := f.whereClause(1)
	idx := len(args) + 1
	sql := fmt.Sprintf(`SELECT props->>'item_code', count(*) FROM telemetry_events
		WHERE name = $%d AND props->>'item_code' IS NOT NULL AND %s
		GROUP BY 1 ORDER BY 2 DESC LIMIT 10`, idx, where)
	args = append(args, eventName)

	rows, err := tx.Query(c.Context(), sql, args...)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()
	result := []map[string]interface{}{}
	for rows.Next() {
		var itemCode string
		var n int
		if err := rows.Scan(&itemCode, &n); err != nil {
			return nil, apperrors.ErrInternal
		}
		result = append(result, map[string]interface{}{"item_code": itemCode, "count": n})
	}
	if err := rows.Err(); err != nil {
		return nil, apperrors.ErrInternal
	}
	return result, nil
}

// queryTelemetryPerf gộp theo (device_class, quality) từ perf_sample. hitch_rate = "số lần giật
// trung bình mỗi phút đua" (mục 4 order doc) — perf_sample cố định gửi mỗi 30 GIÂY khi đang đua
// (mục 6), nên xấp xỉ mỗi-phút = trung bình hitches mỗi mẫu × 2.
func queryTelemetryPerf(c *fiber.Ctx, tx pgx.Tx, f telemetryFilter) ([]map[string]interface{}, *apperrors.AppError) {
	where, args := f.whereClause(1)
	sql := `
		SELECT device_class, COALESCE(quality, 'unknown'),
			count(*),
			COALESCE(avg((props->>'fps_avg')::numeric), 0),
			COALESCE(avg((props->>'fps_p5')::numeric), 0),
			COALESCE(avg((props->>'hitches')::numeric), 0) * 2
		FROM telemetry_events
		WHERE name = 'perf_sample' AND ` + where + `
		GROUP BY device_class, quality
		ORDER BY 3 DESC`
	rows, err := tx.Query(c.Context(), sql, args...)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()
	result := []map[string]interface{}{}
	for rows.Next() {
		var deviceClass, quality string
		var samples int
		var fpsAvg, fpsP5, hitchRate float64
		if err := rows.Scan(&deviceClass, &quality, &samples, &fpsAvg, &fpsP5, &hitchRate); err != nil {
			return nil, apperrors.ErrInternal
		}
		result = append(result, map[string]interface{}{
			"device_class": deviceClass, "quality": quality, "samples": samples,
			"fps_avg": roundTo2(fpsAvg), "fps_p5": roundTo2(fpsP5), "hitch_rate": roundTo2(hitchRate),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, apperrors.ErrInternal
	}
	return result, nil
}

// queryTelemetryErrors gộp js_error + api_error (api_error không có props.message nên ghép
// path+code làm "message" hiển thị).
func queryTelemetryErrors(c *fiber.Ctx, tx pgx.Tx, f telemetryFilter) ([]map[string]interface{}, *apperrors.AppError) {
	where, args := f.whereClause(1)
	sql := `
		SELECT COALESCE(props->>'message', (props->>'path') || ' ' || (props->>'code')) AS message,
			build, count(*) AS n, count(DISTINCT device_id) AS devices, max(received_at) AS last_seen
		FROM telemetry_events
		WHERE name IN ('js_error', 'api_error') AND ` + where + `
		GROUP BY message, build
		ORDER BY n DESC LIMIT 20`
	rows, err := tx.Query(c.Context(), sql, args...)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()
	result := []map[string]interface{}{}
	for rows.Next() {
		var message, build string
		var n, devices int
		var lastSeen time.Time
		if err := rows.Scan(&message, &build, &n, &devices, &lastSeen); err != nil {
			return nil, apperrors.ErrInternal
		}
		result = append(result, map[string]interface{}{
			"message": message, "build": build, "count": n, "devices": devices, "last_seen": lastSeen,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, apperrors.ErrInternal
	}
	return result, nil
}

// queryTelemetryByEmbedHost: số session_start theo site nhúng ("direct" = trang gốc).
func queryTelemetryByEmbedHost(c *fiber.Ctx, tx pgx.Tx, f telemetryFilter) ([]map[string]interface{}, *apperrors.AppError) {
	where, args := f.whereClause(1)
	sql := `
		SELECT COALESCE(NULLIF(embed_host, ''), 'direct') AS host, count(*) AS n
		FROM telemetry_events
		WHERE name = 'session_start' AND ` + where + `
		GROUP BY host ORDER BY n DESC`
	rows, err := tx.Query(c.Context(), sql, args...)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()
	result := []map[string]interface{}{}
	for rows.Next() {
		var host string
		var n int
		if err := rows.Scan(&host, &n); err != nil {
			return nil, apperrors.ErrInternal
		}
		result = append(result, map[string]interface{}{"embed_host": host, "sessions": n})
	}
	if err := rows.Err(); err != nil {
		return nil, apperrors.ErrInternal
	}
	return result, nil
}
