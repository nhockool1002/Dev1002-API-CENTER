// explore.go — Nhóm "Khám phá & Địa điểm" (API #48-#54): GET_EXPLORE_HOME, SEARCH,
// GET_DESTINATION_PAGE, GET_DESTINATION_GUIDE, GET_PLACE_DETAIL, TOGGLE_WISHLIST, LIST_WISHLIST.
//
// Ghi chú thiết kế:
//  1. SEARCH không dấu dùng extension `unaccent` có sẵn trong Postgres contrib (bật ở migration
//     dưới) — so khớp trực tiếp lúc truy vấn (unaccent(lower(...)) ILIKE ...), KHÔNG có cột
//     generated/GIN trigram riêng vì quy mô danh mục hiện tại (~3.7k destinations, users ít)
//     chưa cần tối ưu đó ở MVP; thêm index sau nếu cần.
//  2. wishlist.target_id cho target_type='destination' LƯU DẠNG "<COUNTRY>:<slug>" (không phải
//     slug trần) — vì destination_slug không duy nhất toàn cục (đã phát hiện ở catalog.go), PK
//     hiện tại (user_id, target_type, target_id) sẽ đụng độ nếu lưu slug trần. Đây là quy ước
//     tầng ứng dụng, không cần đổi schema (target_id vốn là VARCHAR(80) tự do, không FK).
//  3. GET_EXPLORE_HOME.featured_trips: vì chưa có cơ chế "featured" thật (ban biên tập chọn),
//     MVP lấy tạm các trip PUBLIC, đã qua publish_at, sắp theo likes_count giảm dần — placeholder
//     hợp lý, không phải thuật toán đề xuất thật.
package stampaapp

import (
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

func init() {
	workspaces.RegisterMigration(appCode, `CREATE EXTENSION IF NOT EXISTS unaccent;`)

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_EXPLORE_HOME", HTTPMethod: "GET", RoutePath: "/explore/home",
		Description: "Dữ liệu tab Khám phá: chuyến đi nổi bật, điểm đến phổ biến, chủ đề, vùng.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		Handler: handleGetExploreHome,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "SEARCH", HTTPMethod: "GET", RoutePath: "/search",
		Description: "Tìm kiếm tổng hợp: tỉnh/quốc gia, địa điểm, người dùng — không phân biệt dấu.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		BusinessErrors: []workspaces.BusinessError{{Code: "STAMPA_QUERY_TOO_SHORT", HTTPStatus: 400, Message: "Từ khoá tìm kiếm quá ngắn."}},
		Handler:        handleSearch,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_DESTINATION_PAGE", HTTPMethod: "GET", RoutePath: "/destinations/page",
		Description: "Trang 1 điểm đến: ảnh bìa, trạng thái đã đóng dấu, thống kê, bản đồ, địa điểm theo loại.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		BusinessErrors: []workspaces.BusinessError{{Code: "STAMPA_DESTINATION_NOT_FOUND", HTTPStatus: 404, Message: "Không tìm thấy điểm đến này."}},
		Handler:        handleGetDestinationPage,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_DESTINATION_GUIDE", HTTPMethod: "GET", RoutePath: "/destinations/guide",
		Description: "Cẩm nang & lịch trình gợi ý theo số ngày, kèm 5 câu hỏi thường gặp.",
		AuthLevel:   "APP_SIGN",
		BusinessErrors: []workspaces.BusinessError{{Code: "STAMPA_GUIDE_NOT_AVAILABLE", HTTPStatus: 404, Message: "Chưa có cẩm nang cho điểm đến này."}},
		Handler:        handleGetDestinationGuide,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_PLACE_DETAIL", HTTPMethod: "GET", RoutePath: "/places/detail",
		Description: "Chi tiết 1 địa điểm: ảnh cộng đồng, toạ độ, trạng thái wishlist/đã ghé thăm.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		BusinessErrors: []workspaces.BusinessError{{Code: "STAMPA_PLACE_NOT_FOUND", HTTPStatus: 404, Message: "Không tìm thấy địa điểm này."}},
		Handler:        handleGetPlaceDetail,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "TOGGLE_WISHLIST", HTTPMethod: "POST", RoutePath: "/places/wishlist",
		Description: "Lưu/bỏ lưu 1 địa điểm hoặc tỉnh vào danh sách Muốn đến.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "target_type", In: "body", Type: "string", Required: true, Enum: []string{"place", "destination"}},
			{Name: "target_id", In: "body", Type: "string", Required: true},
			{Name: "country", In: "body", Type: "string"},
			{Name: "wishlisted", In: "body", Type: "boolean", Required: true},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "STAMPA_TARGET_NOT_FOUND", HTTPStatus: 404, Message: "Không tìm thấy mục tiêu."},
			{Code: "STAMPA_WISHLIST_LIMIT", HTTPStatus: 429, Message: "Đã vượt quá 1000 mục trong danh sách Muốn đến."},
		},
		Handler: handleToggleWishlist,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "LIST_WISHLIST", HTTPMethod: "GET", RoutePath: "/places/wishlist",
		Description: "Danh sách Muốn đến của chính mình.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		Handler: handleListWishlist,
	})
}

func handleGetExploreHome(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	scope := c.Query("scope")
	if scope == "" {
		scope = "country"
	}
	country := upperASCII(c.Query("country"))
	if country == "" {
		_ = tx.QueryRow(ctx, `SELECT home_country FROM users WHERE id = $1`, userID).Scan(&country)
	}

	featured := []interface{}{}
	featuredRows, ferr := tx.Query(ctx, `
		SELECT t.id, t.title, t.cover_photo_id, t.distance_m, t.started_at, t.ended_at, t.likes_count,
		       u.id, u.display_name, u.avatar_media_id
		FROM trips t JOIN users u ON u.id = t.user_id
		WHERE t.visibility = 'public' AND t.deleted_at IS NULL AND t.publish_at IS NOT NULL AND t.publish_at <= NOW()
		  AND NOT EXISTS (SELECT 1 FROM blocks b WHERE (b.blocker_id=$1 AND b.blocked_id=t.user_id) OR (b.blocker_id=t.user_id AND b.blocked_id=$1))
		ORDER BY t.likes_count DESC LIMIT 10`, userID)
	if ferr == nil {
		for featuredRows.Next() {
			var id, title string
			var coverPhotoID *string
			var distanceM int64
			var startedAt time.Time
			var endedAt *time.Time
			var likesCount int
			var authorID string
			var authorName *string
			var authorAvatar *string
			if featuredRows.Scan(&id, &title, &coverPhotoID, &distanceM, &startedAt, &endedAt, &likesCount, &authorID, &authorName, &authorAvatar) != nil {
				continue
			}
			days := 1
			if endedAt != nil {
				days = int(endedAt.Sub(startedAt).Hours()/24) + 1
			}
			featured = append(featured, map[string]interface{}{
				"trip_id": id, "title": title, "cover_url": resolveMediaURL(c, ctx, tx, coverPhotoID), "distance_km": float64(distanceM) / 1000, "days": days,
				"author": map[string]interface{}{"user_id": authorID, "display_name": authorName, "avatar_url": avatarURLFor(c, ctx, tx, authorAvatar)},
				"likes_count": likesCount,
			})
		}
		featuredRows.Close()
	}

	popular := []interface{}{}
	destRows, err := tx.Query(ctx, `
		SELECT d.slug, d.country, d.name, (SELECT COUNT(*) FROM passport_stamps ps WHERE ps.destination_slug=d.slug AND ps.country=d.country) AS visitors,
		       EXISTS(SELECT 1 FROM passport_stamps ps2 WHERE ps2.user_id=$1 AND ps2.destination_slug=d.slug AND ps2.country=d.country)
		FROM destinations_catalog d WHERE d.country = $2 AND d.is_country = false
		ORDER BY visitors DESC LIMIT 12`, userID, country)
	if err == nil {
		for destRows.Next() {
			var slug, ctry, name string
			var visitors int
			var visited bool
			if destRows.Scan(&slug, &ctry, &name, &visitors, &visited) == nil {
				popular = append(popular, map[string]interface{}{
					"slug": slug, "country": ctry, "name": name, "photo_url": nil, "visited_by_me": visited, "visitors_count": visitors,
				})
			}
		}
		destRows.Close()
	}

	topics := []interface{}{}
	typeRows, err := tx.Query(ctx, `SELECT code, name_vi, icon, color FROM place_types_catalog ORDER BY code`)
	if err == nil {
		for typeRows.Next() {
			var code, name string
			var icon, color *string
			if typeRows.Scan(&code, &name, &icon, &color) == nil {
				topics = append(topics, map[string]interface{}{"code": code, "name": name, "icon": icon, "color": color})
			}
		}
		typeRows.Close()
	}

	regions := []interface{}{}
	if scope == "world" {
		regionRows, err := tx.Query(ctx, `
			SELECT r.code, r.name,
			       (SELECT COUNT(DISTINCT c.iso) FROM countries_catalog c WHERE c.region_code = r.code),
			       (SELECT COUNT(DISTINCT ps.country) FROM passport_stamps ps
			          JOIN destinations_catalog d2 ON d2.country=ps.country AND d2.slug=ps.destination_slug AND d2.is_country=true
			          JOIN countries_catalog c2 ON c2.iso = ps.country
			          WHERE ps.user_id=$1 AND c2.region_code = r.code)
			FROM regions_catalog r ORDER BY r.code`, userID)
		if err == nil {
			for regionRows.Next() {
				var code, name string
				var total, stamped int
				if regionRows.Scan(&code, &name, &total, &stamped) == nil {
					regions = append(regions, map[string]interface{}{"code": code, "name": name, "map_color": nil, "stamped": stamped, "total": total})
				}
			}
			regionRows.Close()
		}
	}

	return map[string]interface{}{"featured_trips": featured, "popular_destinations": popular, "topics": topics, "regions": regions}, nil
}

func handleSearch(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	q := strings.TrimSpace(c.Query("q"))
	if len([]rune(q)) < 2 {
		return nil, apperrors.New(400, "STAMPA_QUERY_TOO_SHORT", "Từ khoá tìm kiếm quá ngắn.")
	}
	typesParam := c.Query("types")
	wantTypes := map[string]bool{"destination": true, "place": true, "user": true, "trip": true}
	if typesParam != "" {
		wantTypes = map[string]bool{}
		for _, t := range strings.Split(typesParam, ",") {
			wantTypes[strings.TrimSpace(t)] = true
		}
	}
	limit := queryIntDefault(c, "limit", 10, 1, 30)
	pattern := "%" + q + "%"

	destinations := []interface{}{}
	if wantTypes["destination"] {
		rows, err := tx.Query(ctx, `
			SELECT d.slug, d.country, d.name, EXISTS(SELECT 1 FROM passport_stamps ps WHERE ps.user_id=$1 AND ps.destination_slug=d.slug AND ps.country=d.country)
			FROM destinations_catalog d
			WHERE unaccent(lower(d.name)) ILIKE unaccent(lower($2))
			ORDER BY d.name LIMIT $3`, userID, pattern, limit)
		if err == nil {
			for rows.Next() {
				var slug, ctry, name string
				var visited bool
				if rows.Scan(&slug, &ctry, &name, &visited) == nil {
					destinations = append(destinations, map[string]interface{}{"slug": slug, "country": ctry, "name": name, "visited_by_me": visited})
				}
			}
			rows.Close()
		}
	}

	places := []interface{}{}
	if wantTypes["place"] {
		rows, err := tx.Query(ctx, `
			SELECT p.place_id, p.name, COALESCE(pt.name_vi, p.type_code, ''), d.name
			FROM places_catalog p LEFT JOIN place_types_catalog pt ON pt.code = p.type_code
			LEFT JOIN destinations_catalog d ON d.country = p.country AND d.slug = p.destination_slug
			WHERE unaccent(lower(p.name)) ILIKE unaccent(lower($1))
			ORDER BY p.name LIMIT $2`, pattern, limit)
		if err == nil {
			for rows.Next() {
				var placeID, name, typeName string
				var province *string
				if rows.Scan(&placeID, &name, &typeName, &province) == nil {
					places = append(places, map[string]interface{}{"place_id": placeID, "name": name, "type": typeName, "province": province})
				}
			}
			rows.Close()
		}
	}

	users := []interface{}{}
	if wantTypes["user"] {
		rows, err := tx.Query(ctx, `
			SELECT id, username, display_name, avatar_media_id FROM users
			WHERE status = 'active' AND (unaccent(lower(COALESCE(display_name,''))) ILIKE unaccent(lower($1)) OR unaccent(lower(COALESCE(username,''))) ILIKE unaccent(lower($1)))
			ORDER BY display_name LIMIT $2`, pattern, limit)
		if err == nil {
			for rows.Next() {
				var id string
				var username, displayName, avatarMediaID *string
				if rows.Scan(&id, &username, &displayName, &avatarMediaID) == nil {
					users = append(users, map[string]interface{}{"user_id": id, "username": username, "display_name": displayName, "avatar_url": avatarURLFor(c, ctx, tx, avatarMediaID)})
				}
			}
			rows.Close()
		}
	}

	return map[string]interface{}{"destinations": destinations, "places": places, "users": users, "trips": []interface{}{}}, nil
}

func handleGetDestinationPage(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	slug := c.Query("destination_slug")
	country := upperASCII(c.Query("country"))

	var name string
	var recommendedFrame, icon string
	if err := tx.QueryRow(ctx, `SELECT name, recommended_frame, icon FROM destinations_catalog WHERE country = $1 AND slug = $2`, country, slug).
		Scan(&name, &recommendedFrame, &icon); err != nil {
		return nil, apperrors.New(404, "STAMPA_DESTINATION_NOT_FOUND", "Không tìm thấy điểm đến này.")
	}

	var heroURL, regionName, bestSeasonText *string
	var bestSeasonMonths []byte
	_ = tx.QueryRow(ctx, `SELECT hero_url, region_name, best_season_months, best_season_text FROM destination_guides WHERE country=$1 AND destination_slug=$2 ORDER BY duration LIMIT 1`, country, slug).
		Scan(&heroURL, &regionName, &bestSeasonMonths, &bestSeasonText)

	var stampedAt *time.Time
	_ = tx.QueryRow(ctx, `SELECT stamped_at FROM passport_stamps WHERE user_id=$1 AND destination_slug=$2 AND country=$3`, userID, slug, country).Scan(&stampedAt)

	var placesCount, myVisits, typesCount int
	_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM places_catalog WHERE country=$1 AND destination_slug=$2`, country, slug).Scan(&placesCount)
	_ = tx.QueryRow(ctx, `SELECT COUNT(DISTINCT type_code) FROM places_catalog WHERE country=$1 AND destination_slug=$2`, country, slug).Scan(&typesCount)
	_ = tx.QueryRow(ctx, `
		SELECT COUNT(*) FROM trip_checkins ch JOIN places_catalog p ON p.place_id = ch.place_id
		WHERE ch.user_id = $1 AND p.country = $2 AND p.destination_slug = $3`, userID, country, slug).Scan(&myVisits)

	mapPoints := []interface{}{}
	placesByType := map[string]*struct {
		typeName string
		items    []interface{}
	}{}
	var typeOrder []string
	rows, err := tx.Query(ctx, `
		SELECT p.place_id, p.name, p.lat, p.lng, COALESCE(p.type_code,''), COALESCE(pt.name_vi,''), p.photo_url, COALESCE(p.summary,''),
		       EXISTS(SELECT 1 FROM trip_checkins ch WHERE ch.user_id=$3 AND ch.place_id=p.place_id),
		       EXISTS(SELECT 1 FROM wishlist w WHERE w.user_id=$3 AND w.target_type='place' AND w.target_id=p.place_id)
		FROM places_catalog p LEFT JOIN place_types_catalog pt ON pt.code = p.type_code
		WHERE p.country = $1 AND p.destination_slug = $2 ORDER BY p.name`, country, slug, userID)
	if err == nil {
		for rows.Next() {
			var placeID, pname, typeCode, typeName string
			var lat, lng *float64
			var photoURL, summary *string
			var visited, wishlisted bool
			if rows.Scan(&placeID, &pname, &lat, &lng, &typeCode, &typeName, &photoURL, &summary, &visited, &wishlisted) != nil {
				continue
			}
			if lat != nil && lng != nil {
				mapPoints = append(mapPoints, map[string]interface{}{"place_id": placeID, "lat": *lat, "lng": *lng, "type": typeCode, "visited_by_me": visited})
			}
			g, ok := placesByType[typeCode]
			if !ok {
				g = &struct {
					typeName string
					items    []interface{}
				}{typeName: typeName}
				placesByType[typeCode] = g
				typeOrder = append(typeOrder, typeCode)
			}
			g.items = append(g.items, map[string]interface{}{
				"place_id": placeID, "name": pname, "photo_url": photoURL, "summary": summary, "visited_by_me": visited, "wishlisted": wishlisted,
			})
		}
		rows.Close()
	}
	placesByTypeOut := make([]interface{}, 0, len(typeOrder))
	for _, code := range typeOrder {
		g := placesByType[code]
		placesByTypeOut = append(placesByTypeOut, map[string]interface{}{"type": code, "type_name": g.typeName, "items": g.items})
	}

	return map[string]interface{}{
		"slug": slug, "name": name, "region_name": regionName, "hero_url": heroURL,
		"my_status":   map[string]interface{}{"stamped": stampedAt != nil, "stamped_at": stampedAt},
		"best_season": map[string]interface{}{"months": jsonRawToAny(bestSeasonMonths), "text": bestSeasonText},
		"stats":       map[string]interface{}{"places_count": placesCount, "my_visits": myVisits, "types_count": typesCount},
		"map_points":  mapPoints, "places_by_type": placesByTypeOut,
		"stamp": map[string]interface{}{"recommended_frame": recommendedFrame, "icon": icon},
	}, nil
}

func handleGetDestinationGuide(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	slug := c.Query("destination_slug")
	country := upperASCII(c.Query("country"))
	duration := c.Query("duration")
	if duration == "" {
		duration = "2d"
	}

	var itineraryRaw, faqRaw []byte
	if err := tx.QueryRow(ctx, `SELECT itinerary, faq FROM destination_guides WHERE country=$1 AND destination_slug=$2 AND duration=$3`, country, slug, duration).
		Scan(&itineraryRaw, &faqRaw); err != nil {
		return nil, apperrors.New(404, "STAMPA_GUIDE_NOT_AVAILABLE", "Chưa có cẩm nang cho điểm đến này.")
	}

	return map[string]interface{}{"duration": duration, "itinerary": jsonRawToAny(itineraryRaw), "faq": jsonRawToAny(faqRaw)}, nil
}

func handleGetPlaceDetail(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	placeID := c.Query("place_id")

	var name, typeCode, typeName string
	var province, country, summary *string
	var lat, lng *float64
	var elevationM *int
	err := tx.QueryRow(ctx, `
		SELECT p.name, COALESCE(p.type_code,''), COALESCE(pt.name_vi,''), p.destination_slug, p.country, p.summary, p.lat, p.lng, p.elevation_m
		FROM places_catalog p LEFT JOIN place_types_catalog pt ON pt.code = p.type_code WHERE p.place_id = $1`, placeID).
		Scan(&name, &typeCode, &typeName, &province, &country, &summary, &lat, &lng, &elevationM)
	if err != nil {
		return nil, apperrors.New(404, "STAMPA_PLACE_NOT_FOUND", "Không tìm thấy địa điểm này.")
	}

	var provinceName *string
	if province != nil && country != nil {
		_ = tx.QueryRow(ctx, `SELECT name FROM destinations_catalog WHERE country=$1 AND slug=$2`, *country, *province).Scan(&provinceName)
	}

	// Chỉ hiển thị ảnh PUBLIC đã qua EXIF-stripped (xem media.go — hiện exif_stripped_key trỏ
	// cùng storage_key gốc do chưa có pipeline xử lý ảnh thật, xem ghi chú đầu media.go).
	photos := []interface{}{}
	rows, err := tx.Query(ctx, `
		SELECT tp.id, m.exif_stripped_key, u.id, u.display_name
		FROM trip_photos tp
		JOIN media m ON m.id = tp.media_id
		JOIN trips t ON t.id = tp.trip_id
		JOIN users u ON u.id = t.user_id
		WHERE t.visibility = 'public' AND t.publish_at IS NOT NULL AND t.publish_at <= NOW()
		  AND EXISTS (SELECT 1 FROM trip_checkins ch WHERE ch.trip_id = t.id AND ch.place_id = $1)
		ORDER BY tp.taken_at DESC LIMIT 30`, placeID)
	if err == nil {
		for rows.Next() {
			var photoID, key, authorID string
			var authorName *string
			if rows.Scan(&photoID, &key, &authorID, &authorName) == nil {
				photos = append(photos, map[string]interface{}{
					"photo_id": photoID, "url": resolveStorageKeyURL(c, ctx, tx, key), "author": map[string]interface{}{"user_id": authorID, "display_name": authorName},
				})
			}
		}
		rows.Close()
	}

	var wishlisted bool
	_ = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM wishlist WHERE user_id=$1 AND target_type='place' AND target_id=$2)`, userID, placeID).Scan(&wishlisted)
	var visits int
	var lastVisitAt *time.Time
	_ = tx.QueryRow(ctx, `SELECT COUNT(*), MAX(at) FROM trip_checkins WHERE user_id=$1 AND place_id=$2`, userID, placeID).Scan(&visits, &lastVisitAt)
	var visitorsCount int
	_ = tx.QueryRow(ctx, `SELECT COUNT(DISTINCT user_id) FROM trip_checkins WHERE place_id=$1`, placeID).Scan(&visitorsCount)

	return map[string]interface{}{
		"place_id": placeID, "name": name, "type": typeCode, "type_name": typeName,
		"province": map[string]interface{}{"slug": province, "name": provinceName, "country": country},
		"summary":  summary, "lat": lat, "lng": lng, "elevation_m": elevationM, "photos": photos,
		"my_state":       map[string]interface{}{"wishlisted": wishlisted, "visited": visits > 0, "visits": visits, "last_visit_at": lastVisitAt},
		"visitors_count": visitorsCount,
	}, nil
}

// wishlistDestinationTargetID chuẩn hoá target_id cho target_type='destination' thành
// "<COUNTRY>:<slug>" — xem ghi chú #2 đầu file (destination_slug không duy nhất toàn cục).
func wishlistDestinationTargetID(country, slug string) string {
	return country + ":" + slug
}

func handleToggleWishlist(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	targetType := stringField(body, "target_type")
	targetID := stringField(body, "target_id")
	country := upperASCII(stringField(body, "country"))
	wishlisted := boolFieldDefault(body, "wishlisted", true)

	storedTargetID := targetID
	if targetType == "destination" {
		var exists bool
		_ = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM destinations_catalog WHERE country=$1 AND slug=$2)`, country, targetID).Scan(&exists)
		if !exists {
			return nil, apperrors.New(404, "STAMPA_TARGET_NOT_FOUND", "Không tìm thấy mục tiêu.")
		}
		storedTargetID = wishlistDestinationTargetID(country, targetID)
	} else {
		var exists bool
		_ = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM places_catalog WHERE place_id=$1)`, targetID).Scan(&exists)
		if !exists {
			return nil, apperrors.New(404, "STAMPA_TARGET_NOT_FOUND", "Không tìm thấy mục tiêu.")
		}
	}

	if wishlisted {
		var count int
		_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM wishlist WHERE user_id = $1`, userID).Scan(&count)
		if count >= 1000 {
			return nil, apperrors.New(429, "STAMPA_WISHLIST_LIMIT", "Đã vượt quá 1000 mục trong danh sách Muốn đến.")
		}
		_, err := tx.Exec(ctx, `INSERT INTO wishlist (user_id, target_type, target_id, country) VALUES ($1,$2,$3,$4) ON CONFLICT (user_id, target_type, target_id) DO NOTHING`,
			userID, targetType, storedTargetID, nullableString(country))
		if err != nil {
			return nil, apperrors.ErrInternal
		}
	} else {
		_, _ = tx.Exec(ctx, `DELETE FROM wishlist WHERE user_id=$1 AND target_type=$2 AND target_id=$3`, userID, targetType, storedTargetID)
	}

	var wishlistCount int
	if targetType == "destination" {
		_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM wishlist WHERE target_type='destination' AND target_id=$1`, storedTargetID).Scan(&wishlistCount)
	} else {
		_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM wishlist WHERE target_type='place' AND target_id=$1`, storedTargetID).Scan(&wishlistCount)
	}

	return map[string]interface{}{"target_type": targetType, "target_id": targetID, "wishlisted": wishlisted, "wishlist_count": wishlistCount}, nil
}

func handleListWishlist(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	countryFilter := upperASCII(c.Query("country"))
	cursor := parseCursorTime(c)
	limit := queryIntDefault(c, "limit", 20, 1, 50)

	rows, err := tx.Query(ctx, `
		SELECT target_type, target_id, country, created_at FROM wishlist
		WHERE user_id = $1 AND ($2 = '' OR country = $2) AND ($3::timestamptz IS NULL OR created_at < $3)
		ORDER BY created_at DESC LIMIT $4`, userID, countryFilter, cursor, limit)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	items := []interface{}{}
	var lastCreated time.Time
	for rows.Next() {
		var targetType, targetID string
		var country *string
		var createdAt time.Time
		if rows.Scan(&targetType, &targetID, &country, &createdAt) != nil {
			continue
		}
		lastCreated = createdAt
		if targetType == "destination" {
			parts := strings.SplitN(targetID, ":", 2)
			slug := targetID
			ctry := ""
			if len(parts) == 2 {
				ctry = parts[0]
				slug = parts[1]
			}
			var name string
			var visited bool
			_ = tx.QueryRow(ctx, `SELECT name, EXISTS(SELECT 1 FROM passport_stamps ps WHERE ps.user_id=$3 AND ps.country=$1 AND ps.destination_slug=$2) FROM destinations_catalog WHERE country=$1 AND slug=$2`,
				ctry, slug, userID).Scan(&name, &visited)
			items = append(items, map[string]interface{}{
				"target_type": targetType, "place_id": slug, "name": name, "province": nil, "photo_url": nil, "visited_by_me": visited, "saved_at": createdAt,
			})
		} else {
			var name string
			var photoURL *string
			var destSlug *string
			_ = tx.QueryRow(ctx, `SELECT name, photo_url, destination_slug FROM places_catalog WHERE place_id = $1`, targetID).Scan(&name, &photoURL, &destSlug)
			var visited bool
			_ = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM trip_checkins WHERE user_id=$1 AND place_id=$2)`, userID, targetID).Scan(&visited)
			items = append(items, map[string]interface{}{
				"target_type": targetType, "place_id": targetID, "name": name, "province": destSlug, "photo_url": photoURL, "visited_by_me": visited, "saved_at": createdAt,
			})
		}
	}
	var nextCursor interface{}
	if len(items) == limit {
		nextCursor = cursorFromTime(lastCreated)
	}
	return map[string]interface{}{"items": items, "next_cursor": nextCursor}, nil
}
