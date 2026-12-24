// passport.go — Nhóm "Hộ chiếu & Con dấu" (API #27-#34): GET_PASSPORT_SUMMARY, LIST_MY_STAMPS,
// CLAIM_STAMP (API quan trọng nhất sản phẩm theo order doc), GET_STAMP_DETAIL, UPDATE_STAMP_STYLE,
// GET_EXTREME_POINTS, LIST_VISITED_PLACES, LIST_BADGES (GĐ2 — trả rỗng, chỉ giữ chỗ).
//
// Ghi chú thiết kế quan trọng (cần người dùng xác nhận):
//  1. KHÔNG có nguồn dữ liệu đa giác ranh giới hành chính thật (xem catalog.go GET_BOUNDARY_PACK)
//     — CLAIM_STAMP vì vậy KHÔNG thể kiểm tra "lat/lng nằm trong đa giác điểm đến" như order doc
//     mô tả; bước này được BỎ QUA có chủ đích (không bao giờ trả STAMPA_STAMP_OUT_OF_BOUNDS),
//     chỉ còn giữ nguyên các kiểm tra khác (độ chính xác GPS, chống giả mạo tốc độ di chuyển,
//     is_mock_location). Đây là một giới hạn MVP đã biết, không phải lỗi bỏ sót.
//  2. Giới hạn "10 lần check-in thủ công/ngày" dùng CHUNG 1 bộ đếm giữa CLAIM_STAMP
//     (method=manual_checkin) và CREATE_CHECKIN (trips.go) — tính trực tiếp bằng COUNT trên DB
//     (không dùng Redis riêng) vì HandlerFunc chỉ nhận tx, không có Redis client.
//  3. Chống giả mạo tốc độ: so điểm claim/checkin GẦN NHẤT của user (passport_stamps ∪
//     trip_checkins) — tốc độ ngụ ý > 1000 km/h (nhanh hơn mọi chuyến bay thương mại) bị coi là
//     đáng ngờ. Ngưỡng này cố ý rộng rãi để không chặn nhầm hành khách bay quốc tế.
package stampaapp

import (
	"context"
	"math"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_PASSPORT_SUMMARY", HTTPMethod: "GET", RoutePath: "/passport/summary",
		Description: "Tổng quan tab Hộ chiếu: headline stamped/total, covered_regions, thống kê, điểm cực.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		BusinessErrors: []workspaces.BusinessError{{Code: "STAMPA_COUNTRY_REQUIRED", HTTPStatus: 400, Message: "Vui lòng chọn quốc gia hoặc cập nhật quốc gia gốc."}},
		Handler:        handleGetPassportSummary,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "LIST_MY_STAMPS", HTTPMethod: "GET", RoutePath: "/passport/stamps",
		Description: "Lưới con dấu theo phạm vi quốc gia (tỉnh) hoặc thế giới (quốc gia).",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		Handler: handleListMyStamps,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "CLAIM_STAMP", HTTPMethod: "POST", RoutePath: "/passport/stamps/claim",
		Description: "Đóng dấu 1 điểm đến — API quan trọng nhất sản phẩm.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "client_claim_id", In: "body", Type: "string", Required: true},
			{Name: "destination_slug", In: "body", Type: "string", Required: true},
			{Name: "country", In: "body", Type: "string", Required: true},
			{Name: "stamped_at", In: "body", Type: "string", Required: true},
			// lat/lng/accuracy_m KHÔNG Required ở đây — method=past_visit (issue stamppaapp#4,
			// mục 13) đóng dấu cho nơi đã đi trước đây, không có vị trí lúc đóng dấu thật.
			// handleClaimStamp tự bắt buộc 3 field này cho mọi method KHÁC past_visit.
			{Name: "lat", In: "body", Type: "number"},
			{Name: "lng", In: "body", Type: "number"},
			{Name: "accuracy_m", In: "body", Type: "number"},
			{Name: "method", In: "body", Type: "string", Required: true, Enum: []string{"gps_auto", "manual_checkin", "photo_import", "past_visit"}},
			{Name: "trip_id", In: "body", Type: "string"},
			{Name: "is_mock_location", In: "body", Type: "boolean"},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "STAMPA_GPS_INACCURATE", HTTPStatus: 422, Message: "Độ chính xác GPS không đủ để đóng dấu."},
			{Code: "STAMPA_LOCATION_SUSPICIOUS", HTTPStatus: 403, Message: "Vị trí đáng ngờ (giả lập GPS hoặc tốc độ di chuyển bất thường)."},
			{Code: "STAMPA_MANUAL_CHECKIN_LIMIT", HTTPStatus: 429, Message: "Đã vượt quá 10 lần check-in thủ công hôm nay."},
			{Code: "STAMPA_DESTINATION_UNKNOWN", HTTPStatus: 404, Message: "Không tìm thấy điểm đến này trong danh mục."},
			{Code: "STAMPA_STAMP_DATE_INVALID", HTTPStatus: 422, Message: "Ngày đóng dấu không hợp lệ."},
		},
		Handler: handleClaimStamp,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_STAMP_DETAIL", HTTPMethod: "GET", RoutePath: "/passport/stamps/detail",
		Description: "Chi tiết 1 con dấu đã đóng: ngày, phương thức, khuôn, ảnh bìa, các chuyến đi liên quan.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		BusinessErrors: []workspaces.BusinessError{{Code: "STAMPA_STAMP_NOT_FOUND", HTTPStatus: 404, Message: "Bạn chưa đóng dấu điểm đến này."}},
		Handler:        handleGetStampDetail,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "UPDATE_STAMP_STYLE", HTTPMethod: "PATCH", RoutePath: "/passport/stamps",
		Description: "Đổi khuôn dấu và/hoặc ảnh bìa cho 1 điểm đến đã đóng dấu.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "destination_slug", In: "body", Type: "string", Required: true},
			{Name: "country", In: "body", Type: "string", Required: true},
			{Name: "frame", In: "body", Type: "string", Enum: []string{"rec", "C", "R", "O", "G"}},
			{Name: "cover_photo_id", In: "body", Type: "string"},
			{Name: "stamped_at", In: "body", Type: "string"},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "STAMPA_STAMP_NOT_FOUND", HTTPStatus: 404, Message: "Bạn chưa đóng dấu điểm đến này."},
			{Code: "STAMPA_PHOTO_NOT_OWNED", HTTPStatus: 403, Message: "Ảnh này không thuộc hộ chiếu của bạn."},
			{Code: "STAMPA_STAMP_DATE_INVALID", HTTPStatus: 422, Message: "Ngày đóng dấu không hợp lệ."},
			{Code: "STAMPA_STAMP_DATE_LOCKED", HTTPStatus: 403, Message: "Không đổi được ngày của con dấu đóng bằng GPS hoặc từ ảnh."},
		},
		Handler: handleUpdateStampStyle,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "DELETE_STAMP", HTTPMethod: "DELETE", RoutePath: "/passport/stamps",
		Description: "Xoá con dấu đóng nhầm (issue stamppaapp#4 mục 15) — không xoá chuyến đi/ảnh/check-in liên quan.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		BusinessErrors: []workspaces.BusinessError{
			{Code: "STAMPA_STAMP_NOT_FOUND", HTTPStatus: 404, Message: "Bạn chưa đóng dấu điểm đến này."},
		},
		Handler: handleDeleteStamp,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_EXTREME_POINTS", HTTPMethod: "GET", RoutePath: "/passport/extreme-points",
		Description: "4 điểm cực của 1 quốc gia kèm trạng thái đã/chưa chạm tới của user.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		BusinessErrors: []workspaces.BusinessError{{Code: "STAMPA_EXTREME_NOT_AVAILABLE", HTTPStatus: 404, Message: "Chưa có dữ liệu điểm cực cho quốc gia này."}},
		Handler:        handleGetExtremePoints,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "LIST_VISITED_PLACES", HTTPMethod: "GET", RoutePath: "/passport/places",
		Description: "Danh sách địa điểm đã ghé thăm, nhóm theo loại.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		Handler: handleListVisitedPlaces,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "LIST_BADGES", HTTPMethod: "GET", RoutePath: "/passport/badges",
		Description: "Huy hiệu dài hạn + tiến độ (GĐ2 — hiện trả danh sách rỗng, bảng DB đã sẵn sàng).",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		Handler: handleListBadges,
	})
}

func handleGetPassportSummary(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	scope := c.Query("scope")
	country := upperASCII(c.Query("country"))

	if scope == "country" && country == "" {
		var homeCountry *string
		_ = tx.QueryRow(ctx, `SELECT home_country FROM users WHERE id = $1`, userID).Scan(&homeCountry)
		if homeCountry == nil || *homeCountry == "" {
			return nil, apperrors.New(400, "STAMPA_COUNTRY_REQUIRED", "Vui lòng chọn quốc gia hoặc cập nhật quốc gia gốc.")
		}
		country = upperASCII(*homeCountry)
	}

	var stamped, total int
	var stampedSlugs []string
	coveredRegions := []interface{}{}

	if scope == "world" {
		_ = tx.QueryRow(ctx, `
			SELECT COUNT(DISTINCT ps.country) FROM passport_stamps ps
			JOIN destinations_catalog d ON d.country = ps.country AND d.slug = ps.destination_slug AND d.is_country = true
			WHERE ps.user_id = $1`, userID).Scan(&stamped)
		_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM countries_catalog`).Scan(&total)

		rows, err := tx.Query(ctx, `
			SELECT r.code,
			       (SELECT COUNT(DISTINCT c.iso) FROM countries_catalog c WHERE c.region_code = r.code),
			       (SELECT COUNT(DISTINCT ps.country) FROM passport_stamps ps
			          JOIN destinations_catalog d ON d.country = ps.country AND d.slug = ps.destination_slug AND d.is_country = true
			          JOIN countries_catalog c2 ON c2.iso = ps.country
			          WHERE ps.user_id = $1 AND c2.region_code = r.code)
			FROM regions_catalog r ORDER BY r.code`, userID)
		if err == nil {
			for rows.Next() {
				var code string
				var regionTotal, regionStamped int
				if rows.Scan(&code, &regionTotal, &regionStamped) == nil {
					coveredRegions = append(coveredRegions, map[string]interface{}{"code": code, "stamped": regionStamped, "total": regionTotal})
				}
			}
			rows.Close()
		}

		slugRows, err := tx.Query(ctx, `
			SELECT ps.destination_slug FROM passport_stamps ps
			JOIN destinations_catalog d ON d.country = ps.country AND d.slug = ps.destination_slug AND d.is_country = true
			WHERE ps.user_id = $1 ORDER BY ps.destination_slug`, userID)
		if err == nil {
			for slugRows.Next() {
				var s string
				if slugRows.Scan(&s) == nil {
					stampedSlugs = append(stampedSlugs, s)
				}
			}
			slugRows.Close()
		}
	} else {
		_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM passport_stamps WHERE user_id = $1 AND country = $2`, userID, country).Scan(&stamped)
		_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM destinations_catalog WHERE country = $1 AND is_country = false`, country).Scan(&total)

		if country == "VN" {
			rows, err := tx.Query(ctx, `
				SELECT vr.code,
				       (SELECT COUNT(*) FROM destinations_catalog d WHERE d.country='VN' AND d.vn_region = vr.code),
				       (SELECT COUNT(*) FROM passport_stamps ps JOIN destinations_catalog d ON d.country=ps.country AND d.slug=ps.destination_slug
				          WHERE ps.user_id=$1 AND d.country='VN' AND d.vn_region = vr.code)
				FROM vn_regions_catalog vr ORDER BY vr.code`, userID)
			if err == nil {
				for rows.Next() {
					var code string
					var regionTotal, regionStamped int
					if rows.Scan(&code, &regionTotal, &regionStamped) == nil {
						coveredRegions = append(coveredRegions, map[string]interface{}{"code": code, "stamped": regionStamped, "total": regionTotal})
					}
				}
				rows.Close()
			}
		}

		slugRows, err := tx.Query(ctx, `SELECT destination_slug FROM passport_stamps WHERE user_id = $1 AND country = $2 ORDER BY destination_slug`, userID, country)
		if err == nil {
			for slugRows.Next() {
				var s string
				if slugRows.Scan(&s) == nil {
					stampedSlugs = append(stampedSlugs, s)
				}
			}
			slugRows.Close()
		}
	}

	percent := 0.0
	if total > 0 {
		percent = math.Round(float64(stamped)/float64(total)*1000) / 10
	}
	label := "Đang khám phá"
	if total > 0 {
		label = itoaInt(stamped) + "/" + itoaInt(total)
	}

	var distanceM int64
	var movingSeconds int64
	var tripsCount int
	_ = tx.QueryRow(ctx, `SELECT COALESCE(SUM(distance_m),0), COALESCE(SUM(moving_seconds),0), COUNT(*) FROM trips WHERE user_id = $1 AND deleted_at IS NULL`, userID).
		Scan(&distanceM, &movingSeconds, &tripsCount)
	var landmarksCount, likesReceived int
	_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM passport_stamps WHERE user_id = $1`, userID).Scan(&landmarksCount)
	_ = tx.QueryRow(ctx, `SELECT COALESCE(SUM(likes_count),0) FROM trips WHERE user_id = $1 AND deleted_at IS NULL`, userID).Scan(&likesReceived)

	var extremeTouched, extremeTotal int
	if country != "" {
		extremeTouched, extremeTotal = extremePointsProgress(ctx, tx, userID, country)
	}

	var lastStamp interface{}
	var lastSlug string
	var lastStampedAt time.Time
	if err := tx.QueryRow(ctx, `SELECT destination_slug, stamped_at FROM passport_stamps WHERE user_id = $1 ORDER BY stamped_at DESC LIMIT 1`, userID).
		Scan(&lastSlug, &lastStampedAt); err == nil {
		lastStamp = map[string]interface{}{"slug": lastSlug, "stamped_at": lastStampedAt}
	}

	if stampedSlugs == nil {
		stampedSlugs = []string{}
	}

	return map[string]interface{}{
		"scope": scope, "country": nullableString(country),
		"headline":        map[string]interface{}{"stamped": stamped, "total": total, "percent": percent, "label": label},
		"covered_regions": coveredRegions,
		"stamped_slugs":   stampedSlugs,
		"stats": map[string]interface{}{
			"distance_km": float64(distanceM) / 1000, "moving_seconds": movingSeconds, "trips_count": tripsCount,
			"landmarks_count": landmarksCount, "likes_received": likesReceived,
		},
		"quick": map[string]interface{}{
			"collection":     map[string]interface{}{"stamped": stamped, "total": total},
			"extreme_points": map[string]interface{}{"touched": extremeTouched, "total": extremeTotal},
		},
		"last_stamp": lastStamp,
	}, nil
}

func itoaInt(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func handleListMyStamps(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	scope := c.Query("scope")
	country := upperASCII(c.Query("country"))
	status := c.Query("status")
	if status == "" {
		status = "all"
	}
	region := c.Query("region")

	type row struct {
		slug, name, frame, frameReason string
	}
	var rows []row

	if scope == "world" {
		q := `SELECT iso, name, recommended_frame FROM countries_catalog c WHERE ($1 = '' OR c.region_code = $1) ORDER BY name`
		dbRows, err := tx.Query(ctx, q, region)
		if err != nil {
			return nil, apperrors.ErrInternal
		}
		for dbRows.Next() {
			var r row
			if dbRows.Scan(&r.slug, &r.name, &r.frame) == nil {
				r.slug = lowerASCII(r.slug) + "-country"
				rows = append(rows, r)
			}
		}
		dbRows.Close()
	} else {
		var regionFilter string
		if country == "VN" {
			regionFilter = region
		}
		q := `SELECT slug, name, recommended_frame FROM destinations_catalog WHERE country = $1 AND is_country = false AND ($2 = '' OR vn_region = $2) ORDER BY name`
		dbRows, err := tx.Query(ctx, q, country, regionFilter)
		if err != nil {
			return nil, apperrors.ErrInternal
		}
		for dbRows.Next() {
			var r row
			if dbRows.Scan(&r.slug, &r.name, &r.frame) == nil {
				rows = append(rows, r)
			}
		}
		dbRows.Close()
	}

	stampedScope := country
	if scope == "world" {
		stampedScope = ""
	}
	stampedBySlug := map[string]struct {
		stampedAt    time.Time
		frame        string
		coverPhotoID *string
		tripsCount   int
	}{}
	var stampRows pgx.Rows
	var err error
	if scope == "world" {
		stampRows, err = tx.Query(ctx, `
			SELECT destination_slug, stamped_at, frame, cover_photo_id, (CASE WHEN trip_id IS NOT NULL THEN 1 ELSE 0 END)
			FROM passport_stamps WHERE user_id = $1`, userID)
	} else {
		stampRows, err = tx.Query(ctx, `
			SELECT destination_slug, stamped_at, frame, cover_photo_id, (CASE WHEN trip_id IS NOT NULL THEN 1 ELSE 0 END)
			FROM passport_stamps WHERE user_id = $1 AND country = $2`, userID, stampedScope)
	}
	if err == nil {
		for stampRows.Next() {
			var slug, frame string
			var stampedAt time.Time
			var coverPhotoID *string
			var tripsCount int
			if stampRows.Scan(&slug, &stampedAt, &frame, &coverPhotoID, &tripsCount) == nil {
				stampedBySlug[slug] = struct {
					stampedAt    time.Time
					frame        string
					coverPhotoID *string
					tripsCount   int
				}{stampedAt, frame, coverPhotoID, tripsCount}
			}
		}
		stampRows.Close()
	}

	allCount, stampedCount := 0, 0
	items := []interface{}{}
	for _, r := range rows {
		allCount++
		st, isStamped := stampedBySlug[r.slug]
		itemStatus := "unvisited"
		if isStamped {
			itemStatus = "stamped"
			stampedCount++
		}
		if status == "stamped" && !isStamped {
			continue
		}
		if status == "unvisited" && isStamped {
			continue
		}
		frame := r.frame
		var stampedAt interface{}
		var coverURL interface{}
		tripsCount := 0
		if isStamped {
			frame = st.frame
			stampedAt = st.stampedAt
			tripsCount = st.tripsCount
			if st.coverPhotoID != nil {
				coverURL = resolveMediaURL(c, ctx, tx, st.coverPhotoID)
			}
		} else {
			stampedAt = nil
		}
		items = append(items, map[string]interface{}{
			"slug": r.slug, "name": r.name, "status": itemStatus, "stamped_at": stampedAt,
			"frame": frame, "variant": "primary", "cover_photo_url": coverURL, "trips_count": tripsCount,
		})
	}

	return map[string]interface{}{
		"counts": map[string]interface{}{"all": allCount, "stamped": stampedCount, "unvisited": allCount - stampedCount},
		"items":  items,
	}, nil
}

func handleClaimStamp(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)

	clientClaimID := stringField(body, "client_claim_id")
	slug := stringField(body, "destination_slug")
	country := upperASCII(stringField(body, "country"))
	stampedAt := parseTimeOrNow(stringField(body, "stamped_at"))
	method := stringField(body, "method")
	tripID := stringField(body, "trip_id")
	isMockLocation := boolFieldDefault(body, "is_mock_location", false)

	var lat, lng, accuracyM *float64
	if v, ok := numberField(body, "lat"); ok {
		lat = &v
	}
	if v, ok := numberField(body, "lng"); ok {
		lng = &v
	}
	if v, ok := numberField(body, "accuracy_m"); ok {
		accuracyM = &v
	}
	// lat/lng/accuracy_m không Required ở RequestSchema (người đóng dấu "đã từng đến đây" —
	// method=past_visit — không có vị trí lúc đóng dấu thật), nên bắt buộc thủ công ở đây cho
	// mọi method KHÁC past_visit, thay vì khai báo tĩnh được.
	if method != "past_visit" && (lat == nil || lng == nil || accuracyM == nil) {
		return nil, apperrors.ErrInvalidParameters
	}

	return performStampClaim(ctx, tx, userID, clientClaimID, slug, country, stampedAt, lat, lng, accuracyM, method, tripID, isMockLocation)
}

// performStampClaim chứa toàn bộ nghiệp vụ CLAIM_STAMP thật — tách riêng khỏi handler để
// CREATE_CHECKIN (trips.go) có thể tự-động đóng dấu theo đúng 1 đường logic duy nhất khi
// check-in thủ công rơi vào 1 điểm đến chưa đóng dấu, thay vì chép lại.
func performStampClaim(ctx context.Context, tx pgx.Tx, userID, clientClaimID, slug, country string, stampedAt time.Time, lat, lng, accuracyM *float64, method, tripID string, isMockLocation bool) (map[string]interface{}, *apperrors.AppError) {
	tripIDArg := nullableString(tripID)
	var recommendedFrame string
	if err := tx.QueryRow(ctx, `SELECT recommended_frame FROM destinations_catalog WHERE country = $1 AND slug = $2`, country, slug).Scan(&recommendedFrame); err != nil {
		return nil, apperrors.New(404, "STAMPA_DESTINATION_UNKNOWN", "Không tìm thấy điểm đến này trong danh mục.")
	}

	// Idempotency theo client_claim_id: đã thấy claim này trước đó -> trả lại đúng kết quả cũ,
	// không ghi thêm.
	var existing struct {
		slug, country, frame, method string
		stampedAt                    time.Time
	}
	if err := tx.QueryRow(ctx, `SELECT destination_slug, country, frame, method, stamped_at FROM passport_stamps WHERE user_id = $1 AND client_claim_id = $2`, userID, clientClaimID).
		Scan(&existing.slug, &existing.country, &existing.frame, &existing.method, &existing.stampedAt); err == nil {
		return claimStampResponse(ctx, tx, userID, existing.slug, existing.country, existing.frame, existing.method, existing.stampedAt, true), nil
	}

	// Chặn ngày đóng dấu ở tương lai — cho lệch 24h vì múi giờ thiết bị. Áp dụng cho mọi
	// method (không riêng past_visit): dù GPS/ảnh cũng không có lý do hợp lệ nào để đóng dấu
	// cho một thời điểm chưa tới.
	if isFutureStampDate(stampedAt) {
		return nil, apperrors.New(422, "STAMPA_STAMP_DATE_INVALID", "Ngày đóng dấu không hợp lệ.")
	}

	if isMockLocation {
		return nil, apperrors.New(403, "STAMPA_LOCATION_SUSPICIOUS", "Vị trí đáng ngờ (phát hiện giả lập GPS).")
	}

	if method != "past_visit" {
		maxAccuracy := 1000.0
		if method == "manual_checkin" {
			maxAccuracy = 3000.0
		}
		if method != "photo_import" && *accuracyM > maxAccuracy {
			return nil, apperrors.New(422, "STAMPA_GPS_INACCURATE", "Độ chính xác GPS không đủ để đóng dấu.")
		}

		if method == "manual_checkin" {
			count, err := manualCheckinCountToday(ctx, tx, userID)
			if err == nil && count >= 10 {
				return nil, apperrors.New(429, "STAMPA_MANUAL_CHECKIN_LIMIT", "Đã vượt quá 10 lần check-in thủ công hôm nay.")
			}
		}

		// past_visit không có vị trí thật (khai lại ngày đã đi) nên không đưa vào so sánh tốc
		// độ — cả ở đây lẫn trong dữ liệu checkImplausibleSpeed dùng để so cho các claim SAU này
		// (xem WHERE method != 'past_visit' trong hàm đó).
		if suspicious := checkImplausibleSpeed(ctx, tx, userID, *lat, *lng, stampedAt); suspicious {
			return nil, apperrors.New(403, "STAMPA_LOCATION_SUSPICIOUS", "Tốc độ di chuyển giữa 2 lần đóng dấu gần nhau bất thường.")
		}
	}

	alreadyStamped := false
	var finalFrame string
	wasNewCountry := false
	var prevCountryCount int
	_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM passport_stamps WHERE user_id = $1 AND country = $2`, userID, country).Scan(&prevCountryCount)

	tag, err := tx.Exec(ctx, `
		INSERT INTO passport_stamps (user_id, destination_slug, country, stamped_at, method, frame, lat, lng, trip_id, client_claim_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (user_id, destination_slug, country) DO NOTHING`,
		userID, slug, country, stampedAt, method, recommendedFrame, lat, lng, tripIDArg, nullableString(clientClaimID))
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	if tag.RowsAffected() == 0 {
		alreadyStamped = true
		// Trả lại stamped_at của lần đóng dấu GỐC (DB), không phải stamped_at của request
		// trùng lặp này — người dùng xem lại "đã đóng dấu từ bao giờ", không phải "vừa gửi gì".
		_ = tx.QueryRow(ctx, `SELECT frame, stamped_at FROM passport_stamps WHERE user_id = $1 AND destination_slug = $2 AND country = $3`, userID, slug, country).
			Scan(&finalFrame, &stampedAt)
	} else {
		finalFrame = recommendedFrame
		wasNewCountry = prevCountryCount == 0
	}

	resp := claimStampResponse(ctx, tx, userID, slug, country, finalFrame, method, stampedAt, alreadyStamped)
	resp["is_new_country"] = wasNewCountry
	return resp, nil
}

func claimStampResponse(ctx context.Context, tx pgx.Tx, userID, slug, country, frame, method string, stampedAt time.Time, alreadyStamped bool) map[string]interface{} {
	var destTotal, stampedInCountry int
	_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM destinations_catalog WHERE country = $1 AND is_country = false`, country).Scan(&destTotal)
	_ = tx.QueryRow(ctx, `
		SELECT COUNT(*) FROM passport_stamps ps JOIN destinations_catalog d ON d.country = ps.country AND d.slug = ps.destination_slug
		WHERE ps.user_id = $1 AND ps.country = $2 AND d.is_country = false`, userID, country).Scan(&stampedInCountry)
	remaining := destTotal - stampedInCountry
	if remaining < 0 {
		remaining = 0
	}

	var landmarkVi, name string
	_ = tx.QueryRow(ctx, `SELECT name, COALESCE(landmark_vi,'') FROM destinations_catalog WHERE country=$1 AND slug=$2`, country, slug).Scan(&name, &landmarkVi)
	microcopy := "Đã đóng dấu " + name + "!"
	if landmarkVi != "" {
		microcopy = landmarkVi
	}

	return map[string]interface{}{
		"stamp":                map[string]interface{}{"slug": slug, "country": country, "stamped_at": stampedAt, "frame": frame, "method": method},
		"already_stamped":      alreadyStamped,
		"is_new_country":       false,
		"remaining_in_country": remaining,
		"microcopy":            microcopy,
		"share_card_hint":      map[string]interface{}{"headline": name, "distance_km": 0},
		"unlocked_badges":      []interface{}{},
	}
}

// isFutureStampDate chặn ngày đóng dấu ở tương lai — cho lệch 24h vì múi giờ thiết bị.
// Dùng chung bởi CLAIM_STAMP và UPDATE_STAMP_STYLE (sửa ngày).
func isFutureStampDate(t time.Time) bool {
	return t.After(time.Now().Add(24 * time.Hour))
}

// stampDateEditableMethods: chỉ các dấu KHÔNG do GPS/ảnh tự xác định thời điểm mới cho sửa
// ngày (issue stamppaapp#4 mục 14) — gps_auto/photo_import ghi nhận đúng lúc nó xảy ra, không
// có lý do hợp lệ để người dùng tự đổi.
var stampDateEditableMethods = map[string]bool{"past_visit": true, "manual_checkin": true, "guest_import": true}

func manualCheckinCountToday(ctx context.Context, tx pgx.Tx, userID string) (int, error) {
	var count int
	err := tx.QueryRow(ctx, `
		SELECT
			(SELECT COUNT(*) FROM passport_stamps WHERE user_id = $1 AND method = 'manual_checkin' AND created_at >= date_trunc('day', NOW()))
			+ (SELECT COUNT(*) FROM trip_checkins WHERE user_id = $1 AND created_at >= date_trunc('day', NOW()))`, userID).Scan(&count)
	return count, err
}

// checkImplausibleSpeed so vị trí claim/checkin GẦN NHẤT của user với vị trí claim mới — tốc độ
// ngụ ý quá cao (>1000 km/h) bị coi là giả mạo. Không có dữ liệu trước đó -> luôn hợp lệ.
func checkImplausibleSpeed(ctx context.Context, tx pgx.Tx, userID string, lat, lng float64, stampedAt time.Time) bool {
	// Loại cả method='past_visit' lẫn các dòng lat/lng NULL (issue stamppaapp#5 — guest_import
	// không có toạ độ) khỏi vị trí gần nhất: cả hai đều không phải vị trí GPS thật, đưa vào so
	// sánh tốc độ sẽ làm dấu GPS thật ngay sau đó bị chặn nhầm. trip_checkins.lat/lng luôn
	// NOT NULL nên không cần lọc ở nhánh đó.
	rows, err := tx.Query(ctx, `
		SELECT lat, lng, stamped_at AS t FROM passport_stamps WHERE user_id = $1 AND method != 'past_visit' AND lat IS NOT NULL AND lng IS NOT NULL
		UNION ALL
		SELECT lat, lng, at AS t FROM trip_checkins WHERE user_id = $1
		ORDER BY t DESC LIMIT 1`, userID)
	if err != nil {
		return false
	}
	defer rows.Close()
	if !rows.Next() {
		return false
	}
	var prevLat, prevLng float64
	var prevT time.Time
	if err := rows.Scan(&prevLat, &prevLng, &prevT); err != nil {
		return false
	}
	elapsedHours := math.Abs(stampedAt.Sub(prevT).Hours())
	if elapsedHours < (1.0 / 3600) {
		elapsedHours = 1.0 / 3600
	}
	distanceKm := haversineKm(prevLat, prevLng, lat, lng)
	speedKmh := distanceKm / elapsedHours
	return speedKmh > 1000
}

func handleGetStampDetail(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	slug := c.Query("destination_slug")
	country := upperASCII(c.Query("country"))

	var stampedAt time.Time
	var method, frame string
	var coverPhotoID *string
	var tripID *string
	err := tx.QueryRow(ctx, `SELECT stamped_at, method, frame, cover_photo_id, trip_id FROM passport_stamps WHERE user_id = $1 AND destination_slug = $2 AND country = $3`,
		userID, slug, country).Scan(&stampedAt, &method, &frame, &coverPhotoID, &tripID)
	if err != nil {
		return nil, apperrors.New(404, "STAMPA_STAMP_NOT_FOUND", "Bạn chưa đóng dấu điểm đến này.")
	}

	var name, landmarkVi string
	_ = tx.QueryRow(ctx, `SELECT name, COALESCE(landmark_vi,'') FROM destinations_catalog WHERE country=$1 AND slug=$2`, country, slug).Scan(&name, &landmarkVi)

	trips := []interface{}{}
	visitsCount := 1
	if tripID != nil {
		var title string
		var startedAt time.Time
		var endedAt *time.Time
		var distanceM int64
		var coverPhoto *string
		if tx.QueryRow(ctx, `SELECT title, started_at, ended_at, distance_m, cover_photo_id FROM trips WHERE id = $1`, *tripID).
			Scan(&title, &startedAt, &endedAt, &distanceM, &coverPhoto) == nil {
			days := 1
			if endedAt != nil {
				days = int(endedAt.Sub(startedAt).Hours()/24) + 1
			}
			trips = append(trips, map[string]interface{}{
				"trip_id": *tripID, "title": title, "started_at": startedAt, "days": days,
				"distance_km": float64(distanceM) / 1000, "cover_url": resolveMediaURL(c, ctx, tx, coverPhoto),
			})
		}
	}

	coverURL := resolveMediaURL(c, ctx, tx, coverPhotoID)

	return map[string]interface{}{
		"slug": slug, "name": name, "stamped_at": stampedAt, "method": method, "frame": frame, "variant": "primary",
		"cover_photo_url": coverURL, "landmark_vi": landmarkVi, "trips": trips, "visits_count": visitsCount,
	}, nil
}

func handleUpdateStampStyle(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	slug := stringField(body, "destination_slug")
	country := upperASCII(stringField(body, "country"))
	frame := stringField(body, "frame")
	coverPhotoRaw, hasCoverPhoto := body["cover_photo_id"]
	stampedAtRaw, hasStampedAt := body["stamped_at"]

	var existingFrame, existingMethod string
	var existingStampedAt time.Time
	if err := tx.QueryRow(ctx, `SELECT frame, method, stamped_at FROM passport_stamps WHERE user_id = $1 AND destination_slug = $2 AND country = $3`, userID, slug, country).
		Scan(&existingFrame, &existingMethod, &existingStampedAt); err != nil {
		return nil, apperrors.New(404, "STAMPA_STAMP_NOT_FOUND", "Bạn chưa đóng dấu điểm đến này.")
	}

	newFrame := existingFrame
	if frame != "" {
		if frame == "rec" {
			_ = tx.QueryRow(ctx, `SELECT recommended_frame FROM destinations_catalog WHERE country = $1 AND slug = $2`, country, slug).Scan(&newFrame)
		} else {
			newFrame = frame
		}
	}

	// Sửa ngày đóng dấu (issue stamppaapp#4 mục 14) — chỉ cho các method không tự xác định
	// thời điểm bằng GPS/ảnh (xem stampDateEditableMethods).
	newStampedAt := existingStampedAt
	if hasStampedAt && stampedAtRaw != nil && stampedAtRaw != "" {
		if !stampDateEditableMethods[existingMethod] {
			return nil, apperrors.New(403, "STAMPA_STAMP_DATE_LOCKED", "Không đổi được ngày của con dấu đóng bằng GPS hoặc từ ảnh.")
		}
		parsed := parseTimeOrNow(stringField(body, "stamped_at"))
		if isFutureStampDate(parsed) {
			return nil, apperrors.New(422, "STAMPA_STAMP_DATE_INVALID", "Ngày đóng dấu không hợp lệ.")
		}
		newStampedAt = parsed
	}

	var coverPhotoID interface{} = nil
	setCover := false
	if hasCoverPhoto {
		setCover = true
		if coverPhotoRaw == nil {
			coverPhotoID = nil
		} else if s, ok := coverPhotoRaw.(string); ok && s != "" {
			var ownerID string
			if err := tx.QueryRow(ctx, `SELECT owner_user_id FROM media WHERE id = $1`, s).Scan(&ownerID); err != nil || ownerID != userID {
				return nil, apperrors.New(403, "STAMPA_PHOTO_NOT_OWNED", "Ảnh này không thuộc hộ chiếu của bạn.")
			}
			coverPhotoID = s
		}
	}

	if setCover {
		_, _ = tx.Exec(ctx, `UPDATE passport_stamps SET frame = $4, stamped_at = $5, cover_photo_id = $6 WHERE user_id=$1 AND destination_slug=$2 AND country=$3`,
			userID, slug, country, newFrame, newStampedAt, coverPhotoID)
	} else {
		_, _ = tx.Exec(ctx, `UPDATE passport_stamps SET frame = $4, stamped_at = $5 WHERE user_id=$1 AND destination_slug=$2 AND country=$3`,
			userID, slug, country, newFrame, newStampedAt)
	}

	var coverURL interface{}
	if s, ok := coverPhotoID.(string); ok {
		coverURL = resolveMediaURL(c, ctx, tx, &s)
	}
	return map[string]interface{}{"slug": slug, "frame": newFrame, "stamped_at": newStampedAt, "cover_photo_url": coverURL}, nil
}

func handleDeleteStamp(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	slug := c.Query("destination_slug")
	country := upperASCII(c.Query("country"))

	// Chỉ xoá con dấu — KHÔNG đụng tới chuyến đi/ảnh/check-in liên quan (issue stamppaapp#4
	// mục 15), nên không cần cascade gì thêm ở đây.
	tag, err := tx.Exec(ctx, `DELETE FROM passport_stamps WHERE user_id = $1 AND destination_slug = $2 AND country = $3`, userID, slug, country)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	if tag.RowsAffected() == 0 {
		return nil, apperrors.New(404, "STAMPA_STAMP_NOT_FOUND", "Bạn chưa đóng dấu điểm đến này.")
	}
	return map[string]interface{}{"deleted": true}, nil
}

func handleGetExtremePoints(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	country := upperASCII(c.Query("country"))

	rows, err := tx.Query(ctx, `SELECT code, name, province_slug, lat, lng FROM extreme_points WHERE country = $1 ORDER BY code`, country)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	type pt struct {
		code, name, provinceSlug string
		lat, lng                 float64
	}
	var points []pt
	for rows.Next() {
		var p pt
		if rows.Scan(&p.code, &p.name, &p.provinceSlug, &p.lat, &p.lng) == nil {
			points = append(points, p)
		}
	}
	if len(points) == 0 {
		return nil, apperrors.New(404, "STAMPA_EXTREME_NOT_AVAILABLE", "Chưa có dữ liệu điểm cực cho quốc gia này.")
	}

	userPoints, _ := loadUserLocationEvents(ctx, tx, userID)

	out := make([]interface{}, 0, len(points))
	touched := 0
	for _, p := range points {
		isTouched := false
		var touchedAt interface{}
		for _, up := range userPoints {
			if haversineKm(p.lat, p.lng, up.lat, up.lng)*1000 <= 300 {
				isTouched = true
				touchedAt = up.at
				break
			}
		}
		if isTouched {
			touched++
		}
		out = append(out, map[string]interface{}{
			"code": p.code, "name": p.name, "province_slug": p.provinceSlug, "lat": p.lat, "lng": p.lng,
			"touched": isTouched, "touched_at": touchedAt, "photo_url": nil,
		})
	}

	return map[string]interface{}{"country": country, "points": out, "touched": touched, "total": len(points)}, nil
}

type locationEvent struct {
	lat, lng float64
	at       time.Time
}

// loadUserLocationEvents gom mọi toạ độ GPS của user (trip_points + trip_checkins +
// passport_stamps) dùng cho kiểm tra "đã chạm điểm cực" (bán kính 300m). Giới hạn 5000 điểm
// gần nhất để tránh quét toàn bộ lịch sử GPS của user có nhiều chuyến đi dài.
func loadUserLocationEvents(ctx context.Context, tx pgx.Tx, userID string) ([]locationEvent, error) {
	rows, err := tx.Query(ctx, `
		(SELECT tp.lat, tp.lng, to_timestamp(tp.t / 1000.0) AS at FROM trip_points tp
		   JOIN trips t ON t.id = tp.trip_id WHERE t.user_id = $1)
		UNION ALL
		(SELECT lat, lng, at FROM trip_checkins WHERE user_id = $1)
		UNION ALL
		(SELECT lat, lng, stamped_at AS at FROM passport_stamps WHERE user_id = $1)
		ORDER BY at DESC LIMIT 5000`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []locationEvent
	for rows.Next() {
		var e locationEvent
		if rows.Scan(&e.lat, &e.lng, &e.at) == nil {
			out = append(out, e)
		}
	}
	return out, nil
}

// extremePointsProgress trả (touched, total) cho quick.extreme_points ở GET_PASSPORT_SUMMARY —
// im lặng trả (0,0) nếu quốc gia chưa có seed dữ liệu điểm cực (không coi là lỗi ở summary).
func extremePointsProgress(ctx context.Context, tx pgx.Tx, userID, country string) (int, int) {
	rows, err := tx.Query(ctx, `SELECT lat, lng FROM extreme_points WHERE country = $1`, country)
	if err != nil {
		return 0, 0
	}
	defer rows.Close()
	type ll struct{ lat, lng float64 }
	var points []ll
	for rows.Next() {
		var p ll
		if rows.Scan(&p.lat, &p.lng) == nil {
			points = append(points, p)
		}
	}
	if len(points) == 0 {
		return 0, 0
	}
	userPoints, _ := loadUserLocationEvents(ctx, tx, userID)
	touched := 0
	for _, p := range points {
		for _, up := range userPoints {
			if haversineKm(p.lat, p.lng, up.lat, up.lng)*1000 <= 300 {
				touched++
				break
			}
		}
	}
	return touched, len(points)
}

func handleListVisitedPlaces(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	country := upperASCII(c.Query("country"))
	placeType := c.Query("type")
	cursor := parseCursorTime(c)
	limit := queryIntDefault(c, "limit", 50, 1, 100)

	rows, err := tx.Query(ctx, `
		SELECT p.place_id, p.name, p.country, COALESCE(pt.code,''), COALESCE(pt.name_vi,''),
		       COUNT(ch.id), MAX(ch.at)
		FROM trip_checkins ch
		JOIN places_catalog p ON p.place_id = ch.place_id
		LEFT JOIN place_types_catalog pt ON pt.code = p.type_code
		WHERE ch.user_id = $1 AND ($2 = '' OR p.country = $2) AND ($3 = '' OR pt.code = $3)
		GROUP BY p.place_id, p.name, p.country, pt.code, pt.name_vi
		HAVING $4::timestamptz IS NULL OR MAX(ch.at) < $4
		ORDER BY MAX(ch.at) DESC LIMIT $5`, userID, country, placeType, cursor, limit)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	groups := map[string]*struct {
		typeName string
		items    []interface{}
	}{}
	var order []string
	var lastVisit time.Time
	count := 0
	for rows.Next() {
		var placeID, name, placeCountry, typeCode, typeName string
		var visits int
		var lastVisitAt time.Time
		if err := rows.Scan(&placeID, &name, &placeCountry, &typeCode, &typeName, &visits, &lastVisitAt); err != nil {
			continue
		}
		count++
		lastVisit = lastVisitAt
		g, ok := groups[typeCode]
		if !ok {
			g = &struct {
				typeName string
				items    []interface{}
			}{typeName: typeName}
			groups[typeCode] = g
			order = append(order, typeCode)
		}
		g.items = append(g.items, map[string]interface{}{
			"place_id": placeID, "name": name, "province": nil, "country": placeCountry,
			"visits": visits, "last_visit_at": lastVisitAt,
		})
	}

	out := make([]interface{}, 0, len(order))
	for _, code := range order {
		g := groups[code]
		out = append(out, map[string]interface{}{"type": code, "type_name": g.typeName, "items": g.items})
	}
	var nextCursor interface{}
	if count == limit {
		nextCursor = cursorFromTime(lastVisit)
	}
	return map[string]interface{}{"groups": out, "next_cursor": nextCursor}, nil
}

func handleListBadges(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	rows, err := tx.Query(c.Context(), `
		SELECT b.code, b.name, COALESCE(ub.progress,0), b.target, (ub.unlocked_at IS NOT NULL), ub.unlocked_at, b.icon_url
		FROM badges b LEFT JOIN user_badges ub ON ub.badge_code = b.code AND ub.user_id = $1
		ORDER BY b.code`, userID)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()
	badges := []interface{}{}
	for rows.Next() {
		var code, name string
		var progress, target int
		var unlocked bool
		var unlockedAt *time.Time
		var iconURL *string
		if rows.Scan(&code, &name, &progress, &target, &unlocked, &unlockedAt, &iconURL) == nil {
			badges = append(badges, map[string]interface{}{
				"code": code, "name": name, "progress": progress, "target": target,
				"unlocked": unlocked, "unlocked_at": unlockedAt, "icon_url": iconURL,
			})
		}
	}
	return map[string]interface{}{"badges": badges}, nil
}
