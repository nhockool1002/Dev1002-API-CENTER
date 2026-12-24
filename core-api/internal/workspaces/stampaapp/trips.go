// trips.go — Nhóm "Hành trình & GPS" (API #35-#43): START_TRIP, SYNC_TRIP_POINTS, UPDATE_TRIP,
// FINISH_TRIP, LIST_MY_TRIPS, GET_TRIP_DETAIL, DELETE_TRIP, GET_MAP_OVERVIEW, CREATE_CHECKIN.
//
// Ghi chú thiết kế (cần người dùng xác nhận các lựa chọn thực dụng dưới đây):
//  1. SYNC_TRIP_POINTS: điểm có bước nhảy tốc độ phi thực tế (>250km/h — ngưỡng NOISE, khác
//     ngưỡng chống giả mạo 1000km/h của CLAIM_STAMP) vẫn được LƯU đầy đủ (phục vụ replay/lịch
//     sử) nhưng KHÔNG cộng vào distance_m/moving_seconds tích luỹ. "dropped_points" trong response
//     chỉ đếm điểm sai định dạng cơ bản (lat/lng ngoài khoảng hợp lệ) bị bỏ hẳn, không đếm điểm
//     nhiễu tốc độ (vẫn lưu).
//  2. FINISH_TRIP: days/place-detection TRONG GET_TRIP_DETAIL được tính đơn giản (gom theo ngày
//     lịch ở timezone của trip + cụm ảnh theo toạ độ làm tròn), KHÔNG có thuật toán phát hiện
//     "địa điểm" (place detection) thật — ngoài phạm vi MVP vì cần dữ liệu POI dày đặc hơn
//     places_catalog hiện có.
//  3. DELETE_TRIP keep_stamps=false: 1 stamp được coi là "chỉ có bằng chứng từ trip này" nếu
//     passport_stamps.trip_id = trip đang xoá VÀ không có trip_checkin nào khác (trip khác hoặc
//     không gắn trip) của user rơi vào cùng điểm đến đó (qua places_catalog.destination_slug) —
//     đây là xấp xỉ hợp lý nhất có thể với schema hiện tại (passport_stamps vốn chỉ lưu được 1
//     trip_id/stamp do UNIQUE(user_id,destination_slug,country), không có bảng đa-bằng-chứng).
//  4. GET_MAP_OVERVIEW/GET_TRIP_DETAIL lọc bbox bằng kiểm tra "có điểm nào của route nằm trong
//     bbox" (không phải phép giao đa giác chuẩn) — đủ dùng cho MVP, không chính xác 100% ở biên.
package stampaapp

import (
	"context"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "START_TRIP", HTTPMethod: "POST", RoutePath: "/trips",
		Description: "Bắt đầu ghi nhận 1 chuyến đi (offline-first, idempotent theo client_trip_id).",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "client_trip_id", In: "body", Type: "string", Required: true},
			{Name: "title", In: "body", Type: "string", MaxLength: 80},
			{Name: "started_at", In: "body", Type: "string", Required: true},
			{Name: "visibility", In: "body", Type: "string", Enum: []string{"private", "friends", "public"}},
			{Name: "transport", In: "body", Type: "string", Enum: []string{"motorbike", "car", "walk", "bike", "mixed"}},
		},
		BusinessErrors: []workspaces.BusinessError{{Code: "STAMPA_TRIP_ALREADY_RECORDING", HTTPStatus: 409, Message: "Bạn đang có 1 chuyến khác đang ghi nhận."}},
		Handler:        handleStartTrip,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "SYNC_TRIP_POINTS", HTTPMethod: "POST", RoutePath: "/trips/points",
		Description: "Đồng bộ hàng loạt điểm GPS theo batch (seq) — idempotent theo (trip_id,seq).",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "trip_id", In: "body", Type: "string", Required: true},
			{Name: "seq", In: "body", Type: "number", Required: true},
			{Name: "points", In: "body", Type: "array", Required: true},
			{Name: "is_paused_segment", In: "body", Type: "boolean"},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "STAMPA_TRIP_NOT_FOUND", HTTPStatus: 404, Message: "Không tìm thấy chuyến đi."},
			{Code: "STAMPA_TRIP_CLOSED", HTTPStatus: 409, Message: "Chuyến đi đã kết thúc quá 24h, không nhận điểm mới."},
			{Code: "STAMPA_POINTS_TOO_LARGE", HTTPStatus: 413, Message: "Batch quá lớn (tối đa 2000 điểm)."},
		},
		Handler: handleSyncTripPoints,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "UPDATE_TRIP", HTTPMethod: "PATCH", RoutePath: "/trips",
		Description: "Sửa tiêu đề/mô tả/quyền riêng tư/ảnh bìa, tạm dừng hoặc tiếp tục ghi nhận.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "trip_id", In: "body", Type: "string", Required: true},
			{Name: "title", In: "body", Type: "string", MinLength: 1, MaxLength: 80},
			{Name: "description", In: "body", Type: "string", MaxLength: 2000},
			{Name: "visibility", In: "body", Type: "string", Enum: []string{"private", "friends", "public"}},
			{Name: "cover_photo_id", In: "body", Type: "string"},
			{Name: "status", In: "body", Type: "string", Enum: []string{"recording", "paused"}},
		},
		BusinessErrors: []workspaces.BusinessError{{Code: "STAMPA_TRIP_NOT_FOUND", HTTPStatus: 404, Message: "Không tìm thấy chuyến đi."}},
		Handler:        handleUpdateTrip,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "FINISH_TRIP", HTTPMethod: "POST", RoutePath: "/trips/finish",
		Description: "Kết thúc chuyến đi, chốt số liệu và polyline nhiều mức zoom.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "trip_id", In: "body", Type: "string", Required: true},
			{Name: "ended_at", In: "body", Type: "string", Required: true},
			{Name: "last_seq", In: "body", Type: "number", Required: true},
			{Name: "timezone", In: "body", Type: "string", Required: true},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "STAMPA_TRIP_NOT_FOUND", HTTPStatus: 404, Message: "Không tìm thấy chuyến đi."},
			{Code: "STAMPA_TRIP_ALREADY_FINISHED", HTTPStatus: 409, Message: "Chuyến đi đã được kết thúc trước đó."},
		},
		Handler: handleFinishTrip,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "LIST_MY_TRIPS", HTTPMethod: "GET", RoutePath: "/trips",
		Description: "Danh sách chuyến đi của chính mình.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		Handler: handleListMyTrips,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_TRIP_DETAIL", HTTPMethod: "GET", RoutePath: "/trips/detail",
		Description: "Chi tiết 1 chuyến đi: route nhiều mức zoom, timeline theo ngày, con dấu đã đóng.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		BusinessErrors: []workspaces.BusinessError{
			{Code: "STAMPA_TRIP_NOT_FOUND", HTTPStatus: 404, Message: "Chuyến đi không tồn tại hoặc đã bị xoá."},
			{Code: "STAMPA_TRIP_FORBIDDEN", HTTPStatus: 403, Message: "Bạn không có quyền xem chuyến đi này."},
		},
		Handler: handleGetTripDetail,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "DELETE_TRIP", HTTPMethod: "DELETE", RoutePath: "/trips",
		Description: "Xoá 1 chuyến đi (và điểm GPS/ảnh/like/comment liên quan).",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "trip_id", In: "body", Type: "string", Required: true},
			{Name: "keep_stamps", In: "body", Type: "boolean"},
		},
		BusinessErrors: []workspaces.BusinessError{{Code: "STAMPA_TRIP_NOT_FOUND", HTTPStatus: 404, Message: "Không tìm thấy chuyến đi."}},
		Handler:        handleDeleteTrip,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_MAP_OVERVIEW", HTTPMethod: "GET", RoutePath: "/map/overview",
		Description: "Dữ liệu bản đồ tổng quan: route rút gọn trong viewport + cụm ảnh.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		BusinessErrors: []workspaces.BusinessError{{Code: "STAMPA_BBOX_INVALID", HTTPStatus: 400, Message: "bbox không hợp lệ."}},
		Handler:        handleGetMapOverview,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "CREATE_CHECKIN", HTTPMethod: "POST", RoutePath: "/trips/checkins",
		Description: "Check-in thủ công tại vị trí hiện tại hoặc tại 1 địa điểm trong danh mục.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "client_checkin_id", In: "body", Type: "string", Required: true},
			{Name: "trip_id", In: "body", Type: "string"},
			{Name: "place_id", In: "body", Type: "string"},
			{Name: "lat", In: "body", Type: "number", Required: true},
			{Name: "lng", In: "body", Type: "number", Required: true},
			{Name: "accuracy_m", In: "body", Type: "number", Required: true},
			{Name: "at", In: "body", Type: "string", Required: true},
			{Name: "note", In: "body", Type: "string", MaxLength: 280},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "STAMPA_CHECKIN_TOO_FAR", HTTPStatus: 422, Message: "Vị trí quá xa địa điểm đã chọn."},
			{Code: "STAMPA_MANUAL_CHECKIN_LIMIT", HTTPStatus: 429, Message: "Đã vượt quá 10 lần check-in thủ công hôm nay."},
		},
		Handler: handleCreateCheckin,
	})
}

func handleStartTrip(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	clientTripID := stringField(body, "client_trip_id")

	var existingID, existingStatus string
	var existingStartedAt time.Time
	if err := tx.QueryRow(ctx, `SELECT id, status, started_at FROM trips WHERE user_id = $1 AND client_trip_id = $2`, userID, clientTripID).
		Scan(&existingID, &existingStatus, &existingStartedAt); err == nil {
		return map[string]interface{}{"trip_id": existingID, "client_trip_id": clientTripID, "status": existingStatus, "started_at": existingStartedAt}, nil
	}

	var recordingCount int
	_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM trips WHERE user_id = $1 AND status = 'recording'`, userID).Scan(&recordingCount)
	if recordingCount > 0 {
		return nil, apperrors.New(409, "STAMPA_TRIP_ALREADY_RECORDING", "Bạn đang có 1 chuyến khác đang ghi nhận.")
	}

	title := stringField(body, "title")
	startedAt := parseTimeOrNow(stringField(body, "started_at"))
	if title == "" {
		title = "Hành trình " + startedAt.Format("02/01/2006")
	}
	visibility := stringField(body, "visibility")
	if visibility == "" {
		_ = tx.QueryRow(ctx, `SELECT default_trip_visibility FROM user_settings WHERE user_id = $1`, userID).Scan(&visibility)
		if visibility == "" {
			visibility = "private"
		}
	}
	transport := nullableString(stringField(body, "transport"))

	var publishAt interface{}
	if visibility != "private" {
		publishAt = computePublishAt(ctx, tx, userID, visibility)
	}

	var tripID string
	err := tx.QueryRow(ctx, `
		INSERT INTO trips (user_id, client_trip_id, title, status, started_at, visibility, transport, publish_at)
		VALUES ($1,$2,$3,'recording',$4,$5,$6,$7) RETURNING id`,
		userID, clientTripID, title, startedAt, visibility, transport, publishAt).Scan(&tripID)
	if err != nil {
		return nil, apperrors.ErrInternal
	}

	return map[string]interface{}{"trip_id": tripID, "client_trip_id": clientTripID, "status": "recording", "started_at": startedAt}, nil
}

// computePublishAt = NOW() + publish_delay_hours của user (chỉ áp dụng cho visibility=public;
// friends hiển thị ngay vì rủi ro lộ vị trí thấp hơn nhiều so với công khai).
func computePublishAt(ctx context.Context, tx pgx.Tx, userID, visibility string) time.Time {
	if visibility != "public" {
		return time.Now()
	}
	var delayHours int
	_ = tx.QueryRow(ctx, `SELECT publish_delay_hours FROM user_settings WHERE user_id = $1`, userID).Scan(&delayHours)
	return time.Now().Add(time.Duration(delayHours) * time.Hour)
}

func handleSyncTripPoints(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	tripID := stringField(body, "trip_id")
	seqF, _ := numberField(body, "seq")
	seq := int(seqF)
	isPausedSegment := boolFieldDefault(body, "is_paused_segment", false)
	pointsRaw, _ := body["points"].([]interface{})
	if len(pointsRaw) > 2000 {
		return nil, apperrors.New(413, "STAMPA_POINTS_TOO_LARGE", "Batch quá lớn (tối đa 2000 điểm).")
	}

	var status string
	var endedAt *time.Time
	var distanceM, movingSeconds int64
	var maxAltM *int
	var lastSeq int
	err := tx.QueryRow(ctx, `SELECT status, ended_at, distance_m, moving_seconds, max_alt_m, last_seq FROM trips WHERE id = $1 AND user_id = $2`, tripID, userID).
		Scan(&status, &endedAt, &distanceM, &movingSeconds, &maxAltM, &lastSeq)
	if err != nil {
		return nil, apperrors.New(404, "STAMPA_TRIP_NOT_FOUND", "Không tìm thấy chuyến đi.")
	}
	if status == "finished" && endedAt != nil && time.Since(*endedAt) > 24*time.Hour {
		return nil, apperrors.New(409, "STAMPA_TRIP_CLOSED", "Chuyến đi đã kết thúc quá 24h, không nhận điểm mới.")
	}

	// Idempotent theo (trip_id,seq): batch đã từng nhận trước đó -> bỏ qua êm, trả lại tổng hiện tại.
	var alreadyHas bool
	_ = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM trip_points WHERE trip_id = $1 AND seq = $2)`, tripID, seq).Scan(&alreadyHas)
	if alreadyHas {
		return syncTripPointsResponse(ctx, tx, tripID, distanceM, movingSeconds, maxAltM, maxInt(lastSeq, seq)), nil
	}

	type point struct {
		t                  int64
		lat, lng           float64
		altM, accM, speed  *float64
		valid              bool
	}
	points := make([]point, 0, len(pointsRaw))
	dropped := 0
	for _, raw := range pointsRaw {
		m, ok := raw.(map[string]interface{})
		if !ok {
			dropped++
			continue
		}
		tF, _ := numberField(m, "t")
		lat, _ := numberField(m, "lat")
		lng, _ := numberField(m, "lng")
		if lat < -90 || lat > 90 || lng < -180 || lng > 180 {
			dropped++
			continue
		}
		p := point{t: int64(tF), lat: lat, lng: lng, valid: true}
		if v, ok := numberField(m, "alt_m"); ok {
			p.altM = &v
		}
		if v, ok := numberField(m, "acc_m"); ok {
			p.accM = &v
		}
		if v, ok := numberField(m, "speed_mps"); ok {
			p.speed = &v
		}
		points = append(points, p)
	}

	// Điểm NỐI từ batch TRƯỚC (seq nhỏ hơn) để tính khoảng cách liên tục qua ranh giới batch —
	// nếu không có bước này, mỗi batch chỉ tính khoảng cách NỘI BỘ của chính nó và luôn bỏ sót
	// đoạn giữa điểm cuối batch trước với điểm đầu batch này (lỗi thật, đã phát hiện khi test).
	var bridge *point
	if seq > 0 {
		var bp point
		if err := tx.QueryRow(ctx, `
			SELECT t, lat, lng FROM trip_points WHERE trip_id = $1 AND seq < $2 ORDER BY seq DESC, idx DESC LIMIT 1`, tripID, seq).
			Scan(&bp.t, &bp.lat, &bp.lng); err == nil {
			bridge = &bp
		}
	}

	rowsSrc := make([][]interface{}, 0, len(points))
	var addedDistanceM float64
	var addedMovingSeconds float64
	for idx, p := range points {
		rowsSrc = append(rowsSrc, []interface{}{tripID, seq, idx, p.t, p.lat, p.lng, p.altM, p.accM, p.speed, isPausedSegment})
		if p.altM != nil {
			altInt := int(*p.altM)
			if maxAltM == nil || altInt > *maxAltM {
				maxAltM = &altInt
			}
		}
		var prev *point
		if idx > 0 {
			prev = &points[idx-1]
		} else {
			prev = bridge
		}
		if prev != nil && !isPausedSegment {
			dKm := haversineKm(prev.lat, prev.lng, p.lat, p.lng)
			dtSeconds := float64(p.t-prev.t) / 1000
			if dtSeconds > 0 {
				speedKmh := dKm / (dtSeconds / 3600)
				if speedKmh <= 250 { // ngưỡng lọc nhiễu GPS, điểm vẫn được lưu ở trên dù bị loại khỏi tổng
					addedDistanceM += dKm * 1000
					addedMovingSeconds += dtSeconds
				}
			}
		}
	}

	if len(rowsSrc) > 0 {
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"trip_points"},
			[]string{"trip_id", "seq", "idx", "t", "lat", "lng", "alt_m", "acc_m", "speed_mps", "is_paused_segment"},
			pgx.CopyFromRows(rowsSrc)); err != nil {
			return nil, apperrors.ErrInternal
		}
	}

	distanceM += int64(addedDistanceM)
	movingSeconds += int64(addedMovingSeconds)
	newLastSeq := maxInt(lastSeq, seq)
	_, err = tx.Exec(ctx, `UPDATE trips SET distance_m = $2, moving_seconds = $3, max_alt_m = $4, last_seq = $5, updated_at = NOW() WHERE id = $1`,
		tripID, distanceM, movingSeconds, maxAltM, newLastSeq)
	if err != nil {
		return nil, apperrors.ErrInternal
	}

	resp := syncTripPointsResponse(ctx, tx, tripID, distanceM, movingSeconds, maxAltM, newLastSeq)
	resp["accepted_points"] = len(rowsSrc)
	resp["dropped_points"] = dropped
	return resp, nil
}

func syncTripPointsResponse(ctx context.Context, tx pgx.Tx, tripID string, distanceM, movingSeconds int64, maxAltM *int, lastSeq int) map[string]interface{} {
	avgSpeedKmh := 0.0
	if movingSeconds > 0 {
		avgSpeedKmh = (float64(distanceM) / 1000) / (float64(movingSeconds) / 3600)
	}
	return map[string]interface{}{
		"trip_id": tripID, "accepted_points": 0, "dropped_points": 0, "last_seq": lastSeq,
		"totals": map[string]interface{}{
			"distance_m": distanceM, "moving_seconds": movingSeconds, "max_alt_m": maxAltM, "avg_speed_kmh": avgSpeedKmh,
		},
	}
}

func handleUpdateTrip(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	tripID := stringField(body, "trip_id")

	var currentVisibility, currentStatus string
	if err := tx.QueryRow(ctx, `SELECT visibility, status FROM trips WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL`, tripID, userID).
		Scan(&currentVisibility, &currentStatus); err != nil {
		return nil, apperrors.New(404, "STAMPA_TRIP_NOT_FOUND", "Không tìm thấy chuyến đi.")
	}

	sets := []string{}
	args := []interface{}{tripID, userID}
	addSet := func(col string, val interface{}) {
		args = append(args, val)
		sets = append(sets, col+" = $"+itoaInt(len(args)))
	}

	if v, ok := body["title"].(string); ok && v != "" {
		addSet("title", v)
	}
	if v, ok := body["description"].(string); ok {
		addSet("description", v)
	}
	newVisibility := currentVisibility
	if v, ok := body["visibility"].(string); ok && v != "" {
		newVisibility = v
		addSet("visibility", v)
		if v != currentVisibility {
			addSet("publish_at", computePublishAt(ctx, tx, userID, v))
		}
	}
	if v, ok := body["cover_photo_id"].(string); ok && v != "" {
		var ownerID string
		if err := tx.QueryRow(ctx, `SELECT owner_user_id FROM media WHERE id = $1`, v).Scan(&ownerID); err == nil && ownerID == userID {
			addSet("cover_photo_id", v)
		}
	}
	if v, ok := body["status"].(string); ok && (v == "recording" || v == "paused") && currentStatus != "finished" {
		addSet("status", v)
	}

	if len(sets) > 0 {
		query := "UPDATE trips SET " + strings.Join(sets, ", ") + ", updated_at = NOW() WHERE id = $1 AND user_id = $2"
		if _, err := tx.Exec(ctx, query, args...); err != nil {
			return nil, apperrors.ErrInternal
		}
	}

	if newVisibility != currentVisibility && newVisibility != "private" {
		_ = recomputeRoutePreview(ctx, tx, tripID, userID)
	}

	var title, visibility, status string
	var publishAt *time.Time
	_ = tx.QueryRow(ctx, `SELECT title, visibility, status, publish_at FROM trips WHERE id = $1`, tripID).Scan(&title, &visibility, &status, &publishAt)
	return map[string]interface{}{"trip": map[string]interface{}{"trip_id": tripID, "title": title, "visibility": visibility, "status": status, "publish_at": publishAt}}, nil
}

func handleFinishTrip(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	tripID := stringField(body, "trip_id")
	endedAt := parseTimeOrNow(stringField(body, "ended_at"))
	lastSeqF, _ := numberField(body, "last_seq")
	clientLastSeq := int(lastSeqF)
	timezone := stringField(body, "timezone")

	var status string
	var startedAt time.Time
	var distanceM, movingSeconds int64
	if err := tx.QueryRow(ctx, `SELECT status, started_at, distance_m, moving_seconds FROM trips WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL`, tripID, userID).
		Scan(&status, &startedAt, &distanceM, &movingSeconds); err != nil {
		return nil, apperrors.New(404, "STAMPA_TRIP_NOT_FOUND", "Không tìm thấy chuyến đi.")
	}
	if status == "finished" {
		return nil, apperrors.New(409, "STAMPA_TRIP_ALREADY_FINISHED", "Chuyến đi đã được kết thúc trước đó.")
	}

	missingSeqs := []interface{}{}
	if clientLastSeq >= 0 {
		rows, err := tx.Query(ctx, `
			SELECT s FROM generate_series(0, $2) AS s
			WHERE NOT EXISTS (SELECT 1 FROM trip_points WHERE trip_id = $1 AND seq = s)`, tripID, clientLastSeq)
		if err == nil {
			for rows.Next() {
				var s int
				if rows.Scan(&s) == nil {
					missingSeqs = append(missingSeqs, s)
				}
			}
			rows.Close()
		}
	}

	if _, err := tx.Exec(ctx, `UPDATE trips SET status='finished', ended_at=$2, timezone=$3, updated_at=NOW() WHERE id=$1`, tripID, endedAt, timezone); err != nil {
		return nil, apperrors.ErrInternal
	}
	_ = recomputeRoutePreview(ctx, tx, tripID, userID)
	route := detailedRouteFor(ctx, tx, tripID, userID, false)
	z6, _ := jsonMarshalAny(route["z6"])
	z10, _ := jsonMarshalAny(route["z10"])
	z14, _ := jsonMarshalAny(route["z14"])
	_, _ = tx.Exec(ctx, `UPDATE trips SET route_z6=$2, route_z10=$3, route_z14=$4 WHERE id=$1`, tripID, z6, z10, z14)

	var newStamps []string
	rows, err := tx.Query(ctx, `SELECT destination_slug FROM passport_stamps WHERE trip_id = $1 ORDER BY stamped_at`, tripID)
	if err == nil {
		for rows.Next() {
			var s string
			if rows.Scan(&s) == nil {
				newStamps = append(newStamps, s)
			}
		}
		rows.Close()
	}
	if newStamps == nil {
		newStamps = []string{}
	}

	var photosCount int
	_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM trip_photos WHERE trip_id = $1`, tripID).Scan(&photosCount)

	days := int(endedAt.Sub(startedAt).Hours()/24) + 1
	if days < 1 {
		days = 1
	}

	return map[string]interface{}{
		"trip_id": tripID, "status": "finished", "missing_seqs": missingSeqs,
		"summary": map[string]interface{}{
			"distance_km": float64(distanceM) / 1000, "moving_seconds": movingSeconds, "days": days,
			"provinces": newStamps, "new_stamps": newStamps, "photos": photosCount,
		},
	}, nil
}

func handleListMyTrips(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	status := c.Query("status")
	if status == "" {
		status = "all"
	}
	country := upperASCII(c.Query("country"))
	cursor := parseCursorTime(c)
	limit := queryIntDefault(c, "limit", 20, 1, 50)

	rows, err := tx.Query(ctx, `
		SELECT t.id, t.title, t.status, t.visibility, t.started_at, t.ended_at, t.distance_m, t.cover_photo_id,
		       t.route_preview, t.likes_count, t.comments_count,
		       (SELECT COUNT(*) FROM trip_photos tp WHERE tp.trip_id = t.id),
		       (SELECT COALESCE(array_agg(ps.destination_slug), ARRAY[]::text[]) FROM passport_stamps ps WHERE ps.trip_id = t.id)
		FROM trips t
		WHERE t.user_id = $1 AND t.deleted_at IS NULL
		  AND ($2 = 'all' OR t.status = $2)
		  AND ($3 = '' OR EXISTS (SELECT 1 FROM passport_stamps ps2 WHERE ps2.trip_id = t.id AND ps2.country = $3))
		  AND ($4::timestamptz IS NULL OR t.started_at < $4)
		ORDER BY t.started_at DESC LIMIT $5`, userID, status, country, cursor, limit)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	items := []interface{}{}
	var lastStarted time.Time
	for rows.Next() {
		var id, title, tripStatus, visibility string
		var startedAt time.Time
		var endedAt *time.Time
		var distanceM int64
		var coverPhotoID *string
		var routePreview []byte
		var likesCount, commentsCount, photosCount int
		var stamps []string
		if err := rows.Scan(&id, &title, &tripStatus, &visibility, &startedAt, &endedAt, &distanceM, &coverPhotoID,
			&routePreview, &likesCount, &commentsCount, &photosCount, &stamps); err != nil {
			continue
		}
		days := 1
		if endedAt != nil {
			days = int(endedAt.Sub(startedAt).Hours()/24) + 1
		}
		lastStarted = startedAt
		items = append(items, map[string]interface{}{
			"trip_id": id, "title": title, "status": tripStatus, "visibility": visibility,
			"started_at": startedAt, "ended_at": endedAt, "days": days, "distance_km": float64(distanceM) / 1000,
			"photos_count": photosCount, "cover_url": resolveMediaURL(c, ctx, tx, coverPhotoID), "route_preview": jsonRawToAny(routePreview),
			"stamps": stamps, "likes_count": likesCount, "comments_count": commentsCount,
		})
	}
	var nextCursor interface{}
	if len(items) == limit {
		nextCursor = cursorFromTime(lastStarted)
	}
	return map[string]interface{}{"items": items, "next_cursor": nextCursor}, nil
}

func handleGetTripDetail(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	viewerID := currentUserID(c)
	tripID := c.Query("trip_id")
	detail := c.Query("detail")
	if detail == "" {
		detail = "full"
	}

	var ownerID, title, description, visibility, status string
	var startedAt time.Time
	var endedAt *time.Time
	var distanceM, movingSeconds int64
	var maxAltM *int
	var likesCount, commentsCount int
	err := tx.QueryRow(ctx, `
		SELECT user_id, title, COALESCE(description,''), visibility, status, started_at, ended_at, distance_m, moving_seconds, max_alt_m, likes_count, comments_count
		FROM trips WHERE id = $1 AND deleted_at IS NULL`, tripID).
		Scan(&ownerID, &title, &description, &visibility, &status, &startedAt, &endedAt, &distanceM, &movingSeconds, &maxAltM, &likesCount, &commentsCount)
	if err != nil {
		return nil, apperrors.New(404, "STAMPA_TRIP_NOT_FOUND", "Chuyến đi không tồn tại hoặc đã bị xoá.")
	}

	isMine := ownerID == viewerID
	if !isMine {
		if visibility == "private" {
			return nil, apperrors.New(403, "STAMPA_TRIP_FORBIDDEN", "Bạn không có quyền xem chuyến đi này.")
		}
		if visibility == "friends" {
			if !isBlockedEitherWayReal(ctx, tx, viewerID, ownerID) {
				var mutual bool
				_ = tx.QueryRow(ctx, `
					SELECT EXISTS(SELECT 1 FROM follows WHERE follower_id=$1 AND followee_id=$2)
					       AND EXISTS(SELECT 1 FROM follows WHERE follower_id=$2 AND followee_id=$1)`, viewerID, ownerID).Scan(&mutual)
				if !mutual {
					return nil, apperrors.New(403, "STAMPA_TRIP_FORBIDDEN", "Bạn không có quyền xem chuyến đi này.")
				}
			} else {
				return nil, apperrors.New(403, "STAMPA_TRIP_FORBIDDEN", "Bạn không có quyền xem chuyến đi này.")
			}
		}
		var publishAt *time.Time
		_ = tx.QueryRow(ctx, `SELECT publish_at FROM trips WHERE id = $1`, tripID).Scan(&publishAt)
		if publishAt != nil && publishAt.After(time.Now()) {
			return nil, apperrors.New(403, "STAMPA_TRIP_FORBIDDEN", "Chuyến đi này chưa công khai.")
		}
	}

	var ownerDisplayName *string
	var ownerAvatarMediaID *string
	_ = tx.QueryRow(ctx, `SELECT display_name, avatar_media_id FROM users WHERE id = $1`, ownerID).Scan(&ownerDisplayName, &ownerAvatarMediaID)

	stamps := []interface{}{}
	rows, err := tx.Query(ctx, `SELECT destination_slug, country, stamped_at FROM passport_stamps WHERE trip_id = $1 ORDER BY stamped_at`, tripID)
	if err == nil {
		for rows.Next() {
			var slug, ctry string
			var stampedAt time.Time
			if rows.Scan(&slug, &ctry, &stampedAt) == nil {
				stamps = append(stamps, map[string]interface{}{"slug": slug, "country": ctry, "stamped_at": stampedAt})
			}
		}
		rows.Close()
	}

	redact := !isMine
	route := detailedRouteFor(ctx, tx, tripID, ownerID, redact)

	var replayTrack interface{}
	if detail == "replay" {
		replayTrack = buildReplayTrack(ctx, tx, tripID, ownerID, redact)
	}

	days := buildDayTimeline(c, ctx, tx, tripID, ownerID, startedAt, endedAt, redact)

	var likedByMe bool
	_ = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM trip_likes WHERE trip_id=$1 AND user_id=$2)`, tripID, viewerID).Scan(&likedByMe)

	var photosCount int
	_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM trip_photos WHERE trip_id = $1`, tripID).Scan(&photosCount)

	return map[string]interface{}{
		"trip": map[string]interface{}{
			"trip_id": tripID,
			"owner":   map[string]interface{}{"user_id": ownerID, "display_name": ownerDisplayName, "avatar_url": avatarURLFor(c, ctx, tx, ownerAvatarMediaID)},
			"title": title, "description": description, "visibility": visibility, "status": status,
			"started_at": startedAt, "ended_at": endedAt,
			"stats": map[string]interface{}{
				"distance_km": float64(distanceM) / 1000, "moving_seconds": movingSeconds, "max_alt_m": maxAltM, "photos": photosCount,
			},
			"stamps": stamps, "route": route, "replay_track": replayTrack, "days": days,
			"likes_count": likesCount, "comments_count": commentsCount, "liked_by_me": likedByMe, "is_mine": isMine,
		},
	}, nil
}

func buildReplayTrack(ctx context.Context, tx pgx.Tx, tripID, ownerID string, redact bool) []interface{} {
	rows, err := tx.Query(ctx, `SELECT t, lat, lng, alt_m FROM trip_points WHERE trip_id = $1 ORDER BY seq, idx`, tripID)
	if err != nil {
		return []interface{}{}
	}
	defer rows.Close()
	var hz homeZone
	if redact {
		hz = loadHomeZone(ctx, tx, ownerID)
	}
	out := []interface{}{}
	for rows.Next() {
		var t int64
		var lat, lng float64
		var altM *float64
		if rows.Scan(&t, &lat, &lng, &altM) != nil {
			continue
		}
		if hz.insideZone(lat, lng) {
			continue
		}
		out = append(out, []interface{}{t, lat, lng, altM})
	}
	return out
}

// buildDayTimeline gom ảnh theo cụm toạ độ làm tròn cho mỗi ngày lịch của chuyến đi — KHÔNG có
// thuật toán phát hiện địa điểm thật (xem ghi chú đầu file), places luôn trả rỗng.
func buildDayTimeline(c *fiber.Ctx, ctx context.Context, tx pgx.Tx, tripID, ownerID string, startedAt time.Time, endedAt *time.Time, redact bool) []interface{} {
	end := time.Now()
	if endedAt != nil {
		end = *endedAt
	}
	totalDays := int(end.Sub(startedAt).Hours()/24) + 1
	if totalDays < 1 {
		totalDays = 1
	}
	if totalDays > 60 {
		totalDays = 60
	}

	var hz homeZone
	if redact {
		hz = loadHomeZone(ctx, tx, ownerID)
	}

	type clusterPhoto struct {
		id, mediaID string
		takenAt     time.Time
		lat, lng    float64
		caption     *string
	}
	type cluster struct {
		lat, lng    float64
		count       int
		coverMediaID string
		ids         []string
		photos      []clusterPhoto
	}
	dayCluster := map[int]map[string]*cluster{}
	// Lấy thêm caption để trả kèm trong photos[] (issue #4 mục 3 — app cần ảnh từng cái, không
	// chỉ 1 cover_url/cụm, để hiện được từng ảnh trong photo_clusters).
	rows, err := tx.Query(ctx, `SELECT id, media_id, taken_at, lat, lng, caption FROM trip_photos WHERE trip_id = $1 ORDER BY taken_at`, tripID)
	if err == nil {
		for rows.Next() {
			var id, mediaID string
			var takenAt time.Time
			var lat, lng *float64
			var caption *string
			if rows.Scan(&id, &mediaID, &takenAt, &lat, &lng, &caption) != nil {
				continue
			}
			dayIdx := int(takenAt.Sub(startedAt).Hours() / 24)
			if dayIdx < 0 {
				dayIdx = 0
			}
			if lat == nil || lng == nil {
				continue
			}
			if hz.insideZone(*lat, *lng) {
				continue
			}
			key := strconv.FormatFloat(math.Round(*lat*100)/100, 'f', 2, 64) + "," + strconv.FormatFloat(math.Round(*lng*100)/100, 'f', 2, 64)
			byKey, ok := dayCluster[dayIdx]
			if !ok {
				byKey = map[string]*cluster{}
				dayCluster[dayIdx] = byKey
			}
			cl, ok := byKey[key]
			if !ok {
				cl = &cluster{lat: *lat, lng: *lng, coverMediaID: mediaID}
				byKey[key] = cl
			}
			cl.count++
			cl.ids = append(cl.ids, id)
			cl.photos = append(cl.photos, clusterPhoto{id: id, mediaID: mediaID, takenAt: takenAt, lat: *lat, lng: *lng, caption: caption})
		}
		rows.Close()
	}

	// Khoảng cách THEO NGÀY tính trực tiếp từ trip_points (issue stamppaapp#5 mục "Địa điểm") —
	// không còn chia đều distance_m của cả chuyến cho số ngày. Lặp lại đúng thuật toán đã dùng
	// khi tích luỹ distance_m lúc SYNC_TRIP_POINTS (haversine giữa 2 điểm liên tiếp, bỏ qua
	// is_paused_segment, lọc nhiễu tốc độ > 250km/h) để số theo ngày cộng dồn đúng bằng
	// distance_km tổng của trips.distance_m.
	dayDistanceM := map[int]float64{}
	{
		type tp struct {
			t        int64
			lat, lng float64
			paused   bool
		}
		var prev *tp
		rows, err := tx.Query(ctx, `SELECT t, lat, lng, is_paused_segment FROM trip_points WHERE trip_id = $1 ORDER BY seq, idx`, tripID)
		if err == nil {
			for rows.Next() {
				var p tp
				if rows.Scan(&p.t, &p.lat, &p.lng, &p.paused) != nil {
					continue
				}
				if prev != nil && !p.paused {
					dKm := haversineKm(prev.lat, prev.lng, p.lat, p.lng)
					dtSeconds := float64(p.t-prev.t) / 1000
					if dtSeconds > 0 {
						speedKmh := dKm / (dtSeconds / 3600)
						if speedKmh <= 250 {
							dayIdx := int(time.UnixMilli(prev.t).Sub(startedAt).Hours() / 24)
							if dayIdx < 0 {
								dayIdx = 0
							}
							dayDistanceM[dayIdx] += dKm * 1000
						}
					}
				}
				pCopy := p
				prev = &pCopy
			}
			rows.Close()
		}
	}

	// Địa điểm đã check-in trong ngày (issue stamppaapp#5) — nối trip_checkins với
	// places_catalog; check-in không gắn place_id (vị trí tự do) không có tên/loại nên bỏ qua.
	type placeEntry struct {
		placeID, name, typeCode string
		lat, lng                *float64
		at                      time.Time
	}
	dayPlaces := map[int][]placeEntry{}
	{
		rows, err := tx.Query(ctx, `
			SELECT tc.place_id, pc.name, COALESCE(pc.type_code,''), pc.lat, pc.lng, tc.at
			FROM trip_checkins tc JOIN places_catalog pc ON pc.place_id = tc.place_id
			WHERE tc.trip_id = $1 ORDER BY tc.at`, tripID)
		if err == nil {
			for rows.Next() {
				var pe placeEntry
				if rows.Scan(&pe.placeID, &pe.name, &pe.typeCode, &pe.lat, &pe.lng, &pe.at) != nil {
					continue
				}
				if pe.lat != nil && pe.lng != nil && hz.insideZone(*pe.lat, *pe.lng) {
					continue
				}
				dayIdx := int(pe.at.Sub(startedAt).Hours() / 24)
				if dayIdx < 0 {
					dayIdx = 0
				}
				dayPlaces[dayIdx] = append(dayPlaces[dayIdx], pe)
			}
			rows.Close()
		}
	}

	out := make([]interface{}, 0, totalDays)
	for d := 0; d < totalDays; d++ {
		date := startedAt.AddDate(0, 0, d)
		clusters := []interface{}{}
		for _, cl := range dayCluster[d] {
			photos := make([]interface{}, 0, len(cl.photos))
			for _, p := range cl.photos {
				photos = append(photos, map[string]interface{}{
					"photo_id": p.id, "url": resolveMediaURL(c, ctx, tx, &p.mediaID), "taken_at": p.takenAt,
					"lat": p.lat, "lng": p.lng, "caption": p.caption,
				})
			}
			clusters = append(clusters, map[string]interface{}{
				"lat": cl.lat, "lng": cl.lng, "count": cl.count,
				"cover_url": resolveMediaURL(c, ctx, tx, &cl.coverMediaID), "photo_ids": cl.ids, "photos": photos,
			})
		}
		places := make([]interface{}, 0, len(dayPlaces[d]))
		for _, pe := range dayPlaces[d] {
			places = append(places, map[string]interface{}{
				"place_id": pe.placeID, "name": pe.name, "type": pe.typeCode,
				"lat": pe.lat, "lng": pe.lng, "at": pe.at,
			})
		}
		out = append(out, map[string]interface{}{
			"day": d + 1, "date": date.Format("2006-01-02"), "distance_km": dayDistanceM[d] / 1000,
			"places": places, "photo_clusters": clusters,
		})
	}
	return out
}

func handleDeleteTrip(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	tripID := stringField(body, "trip_id")
	keepStamps := boolFieldDefault(body, "keep_stamps", true)

	var exists bool
	_ = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM trips WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL)`, tripID, userID).Scan(&exists)
	if !exists {
		return nil, apperrors.New(404, "STAMPA_TRIP_NOT_FOUND", "Không tìm thấy chuyến đi.")
	}

	removedStamps := []string{}
	if !keepStamps {
		rows, err := tx.Query(ctx, `
			SELECT ps.destination_slug, ps.country FROM passport_stamps ps WHERE ps.user_id = $1 AND ps.trip_id = $2`, userID, tripID)
		var candidates [][2]string
		if err == nil {
			for rows.Next() {
				var slug, country string
				if rows.Scan(&slug, &country) == nil {
					candidates = append(candidates, [2]string{slug, country})
				}
			}
			rows.Close()
		}
		for _, cand := range candidates {
			slug, country := cand[0], cand[1]
			var hasOtherEvidence bool
			_ = tx.QueryRow(ctx, `
				SELECT EXISTS(
					SELECT 1 FROM trip_checkins ch JOIN places_catalog p ON p.place_id = ch.place_id
					WHERE ch.user_id = $1 AND p.country = $2 AND p.destination_slug = $3 AND (ch.trip_id IS DISTINCT FROM $4)
				)`, userID, country, slug, tripID).Scan(&hasOtherEvidence)
			if !hasOtherEvidence {
				if _, err := tx.Exec(ctx, `DELETE FROM passport_stamps WHERE user_id=$1 AND destination_slug=$2 AND country=$3`, userID, slug, country); err == nil {
					removedStamps = append(removedStamps, slug)
				}
			}
		}
	}
	// Mọi stamp trip_id=X còn lại (được giữ) không được trỏ tới 1 trip sắp xoá nữa.
	_, _ = tx.Exec(ctx, `UPDATE passport_stamps SET trip_id = NULL WHERE trip_id = $1`, tripID)

	if _, err := tx.Exec(ctx, `DELETE FROM trips WHERE id = $1 AND user_id = $2`, tripID, userID); err != nil {
		return nil, apperrors.ErrInternal
	}

	return map[string]interface{}{"deleted": true, "removed_stamps": removedStamps}, nil
}

func handleGetMapOverview(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	bboxStr := c.Query("bbox")
	filterTripID := c.Query("trip_id")

	parts := strings.Split(bboxStr, ",")
	if len(parts) != 4 {
		return nil, apperrors.New(400, "STAMPA_BBOX_INVALID", "bbox không hợp lệ.")
	}
	var bbox [4]float64
	for i, p := range parts {
		v, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil {
			return nil, apperrors.New(400, "STAMPA_BBOX_INVALID", "bbox không hợp lệ.")
		}
		bbox[i] = v
	}
	minLng, minLat, maxLng, maxLat := bbox[0], bbox[1], bbox[2], bbox[3]

	q := `SELECT id, route_preview FROM trips WHERE user_id = $1 AND deleted_at IS NULL AND route_preview IS NOT NULL`
	args := []interface{}{userID}
	if filterTripID != "" {
		q += ` AND id = $2`
		args = append(args, filterTripID)
	}
	rows, err := tx.Query(ctx, q, args...)
	if err != nil {
		return nil, apperrors.ErrInternal
	}

	routes := []interface{}{}
	for rows.Next() {
		var id string
		var routePreview []byte
		if rows.Scan(&id, &routePreview) != nil {
			continue
		}
		pts, _ := jsonRawToAny(routePreview).([]interface{})
		inBbox := false
		for _, raw := range pts {
			pair, ok := raw.([]interface{})
			if !ok || len(pair) < 2 {
				continue
			}
			lat, _ := pair[0].(float64)
			lng, _ := pair[1].(float64)
			if lat >= minLat && lat <= maxLat && lng >= minLng && lng <= maxLng {
				inBbox = true
				break
			}
		}
		if inBbox {
			routes = append(routes, map[string]interface{}{"trip_id": id, "polyline": pts, "color_hint": "#2E5885"})
		}
	}
	rows.Close()

	photoClusters := []interface{}{}
	// Lấy thêm media_id của ảnh đầu tiên trong cụm để trả cover_url thật (issue #4 mục 3 —
	// trước đây cover_url luôn nil vì query này chưa từng SELECT media_id).
	photoRows, err := tx.Query(ctx, `
		SELECT tp.trip_id, tp.lat, tp.lng, tp.media_id FROM trip_photos tp JOIN trips t ON t.id = tp.trip_id
		WHERE t.user_id = $1 AND tp.lat BETWEEN $2 AND $3 AND tp.lng BETWEEN $4 AND $5`,
		userID, minLat, maxLat, minLng, maxLng)
	if err == nil {
		clusterMap := map[string]*struct {
			lat, lng, count float64
			tripID          string
			coverMediaID    string
		}{}
		for photoRows.Next() {
			var tripID, mediaID string
			var lat, lng *float64
			if photoRows.Scan(&tripID, &lat, &lng, &mediaID) != nil || lat == nil || lng == nil {
				continue
			}
			key := strconv.FormatFloat(math.Round(*lat*100)/100, 'f', 2, 64) + "," + strconv.FormatFloat(math.Round(*lng*100)/100, 'f', 2, 64)
			cl, ok := clusterMap[key]
			if !ok {
				cl = &struct {
					lat, lng, count float64
					tripID          string
					coverMediaID    string
				}{lat: *lat, lng: *lng, tripID: tripID, coverMediaID: mediaID}
				clusterMap[key] = cl
			}
			cl.count++
		}
		photoRows.Close()
		for _, cl := range clusterMap {
			photoClusters = append(photoClusters, map[string]interface{}{
				"lat": cl.lat, "lng": cl.lng, "count": int(cl.count), "cover_url": resolveMediaURL(c, ctx, tx, &cl.coverMediaID), "trip_id": cl.tripID,
			})
		}
	}

	return map[string]interface{}{"routes": routes, "photo_clusters": photoClusters}, nil
}

func handleCreateCheckin(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	clientCheckinID := stringField(body, "client_checkin_id")
	tripID := stringField(body, "trip_id")
	placeID := stringField(body, "place_id")
	lat, _ := numberField(body, "lat")
	lng, _ := numberField(body, "lng")
	at := parseTimeOrNow(stringField(body, "at"))
	note := nullableString(stringField(body, "note"))

	var existingID string
	if err := tx.QueryRow(ctx, `SELECT id FROM trip_checkins WHERE user_id = $1 AND client_checkin_id = $2`, userID, clientCheckinID).Scan(&existingID); err == nil {
		return map[string]interface{}{"checkin_id": existingID, "place": nil, "stamp_result": nil}, nil
	}

	var placeName string
	var placeCountry, destSlug *string
	var placeLat, placeLng *float64
	if placeID != "" {
		if err := tx.QueryRow(ctx, `SELECT name, country, destination_slug, lat, lng FROM places_catalog WHERE place_id = $1`, placeID).
			Scan(&placeName, &placeCountry, &destSlug, &placeLat, &placeLng); err == nil {
			if placeLat != nil && placeLng != nil && haversineKm(*placeLat, *placeLng, lat, lng) > 1 {
				return nil, apperrors.New(422, "STAMPA_CHECKIN_TOO_FAR", "Vị trí quá xa địa điểm đã chọn.")
			}
		} else {
			placeID = ""
		}
	}

	count, err := manualCheckinCountToday(ctx, tx, userID)
	if err == nil && count >= 10 {
		return nil, apperrors.New(429, "STAMPA_MANUAL_CHECKIN_LIMIT", "Đã vượt quá 10 lần check-in thủ công hôm nay.")
	}

	var checkinID string
	err = tx.QueryRow(ctx, `
		INSERT INTO trip_checkins (user_id, client_checkin_id, trip_id, place_id, lat, lng, accuracy_m, at, note)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`,
		userID, clientCheckinID, nullableString(tripID), nullableString(placeID), lat, lng,
		func() interface{} { v, _ := numberField(body, "accuracy_m"); return v }(), at, note).Scan(&checkinID)
	if err != nil {
		return nil, apperrors.ErrInternal
	}

	var placeResp interface{}
	if placeID != "" {
		var visits int
		_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM trip_checkins WHERE place_id = $1`, placeID).Scan(&visits)
		placeResp = map[string]interface{}{"place_id": placeID, "name": placeName, "visits": visits}
	}

	var stampResult interface{}
	if placeID != "" && destSlug != nil && placeCountry != nil {
		zeroAccuracy := 0.0
		resp, aerr := performStampClaim(ctx, tx, userID, clientCheckinID+":auto-stamp", *destSlug, *placeCountry, at, &lat, &lng, &zeroAccuracy, "manual_checkin", tripID, false)
		if aerr == nil {
			stampResult = map[string]interface{}{
				"stamped": true, "slug": *destSlug, "already_stamped": resp["already_stamped"], "microcopy": resp["microcopy"],
			}
		}
	}

	return map[string]interface{}{"checkin_id": checkinID, "place": placeResp, "stamp_result": stampResult}, nil
}
