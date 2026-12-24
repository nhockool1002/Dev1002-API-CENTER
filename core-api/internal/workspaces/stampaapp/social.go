// social.go — Nhóm "Hồ sơ & Theo dõi" (API #11-#18): GET_MY_PROFILE, UPDATE_MY_PROFILE,
// GET_PUBLIC_PROFILE, FOLLOW_USER, UNFOLLOW_USER, LIST_FOLLOWS, BLOCK_USER, REPORT_CONTENT.
package stampaapp

import (
	"context"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_MY_PROFILE", HTTPMethod: "GET", RoutePath: "/me",
		Description: "Hồ sơ của chính user đang đăng nhập, kèm tóm tắt hộ chiếu.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		Handler: handleGetMyProfile,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "UPDATE_MY_PROFILE", HTTPMethod: "PATCH", RoutePath: "/me",
		Description: "Sửa hồ sơ: tên hiển thị, username, bio, ảnh đại diện, quốc gia gốc.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "display_name", In: "body", Type: "string", MinLength: 1, MaxLength: 50},
			{Name: "username", In: "body", Type: "string", MinLength: 3, MaxLength: 30},
			{Name: "bio", In: "body", Type: "string", MaxLength: 160},
			{Name: "avatar_media_id", In: "body", Type: "string"},
			{Name: "home_country", In: "body", Type: "string", MinLength: 2, MaxLength: 2},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "STAMPA_USERNAME_TAKEN", HTTPStatus: 409, Message: "Username đã có người dùng."},
			{Code: "STAMPA_USERNAME_INVALID", HTTPStatus: 422, Message: "Username không hợp lệ."},
		},
		Handler: handleUpdateMyProfile,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_PUBLIC_PROFILE", HTTPMethod: "GET", RoutePath: "/users/profile",
		Description: "Xem hồ sơ công khai của người dùng khác.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "user_id", In: "query", Type: "string"},
			{Name: "username", In: "query", Type: "string"},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "STAMPA_USER_NOT_FOUND", HTTPStatus: 404, Message: "Không tìm thấy người dùng."},
			{Code: "STAMPA_USER_BLOCKED", HTTPStatus: 403, Message: "Không thể xem hồ sơ này."},
		},
		Handler: handleGetPublicProfile,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "FOLLOW_USER", HTTPMethod: "POST", RoutePath: "/users/follow",
		Description: "Theo dõi 1 người dùng.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{{Name: "user_id", In: "body", Type: "string", Required: true}},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "STAMPA_FOLLOW_SELF", HTTPStatus: 400, Message: "Không thể theo dõi chính mình."},
			{Code: "STAMPA_USER_BLOCKED", HTTPStatus: 403, Message: "Không thể theo dõi người dùng này."},
			{Code: "STAMPA_FOLLOW_LIMIT", HTTPStatus: 429, Message: "Đã đạt giới hạn theo dõi."},
		},
		Handler: handleFollowUser,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "UNFOLLOW_USER", HTTPMethod: "DELETE", RoutePath: "/users/follow",
		Description: "Bỏ theo dõi 1 người dùng.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{{Name: "user_id", In: "body", Type: "string", Required: true}},
		Handler:       handleUnfollowUser,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "LIST_FOLLOWS", HTTPMethod: "GET", RoutePath: "/users/follows",
		Description: "Danh sách follower/following của 1 người dùng.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "user_id", In: "query", Type: "string", Required: true},
			{Name: "type", In: "query", Type: "string", Required: true, Enum: []string{"followers", "following"}},
			{Name: "cursor", In: "query", Type: "string"},
			{Name: "limit", In: "query", Type: "number"},
		},
		BusinessErrors: []workspaces.BusinessError{{Code: "STAMPA_USER_NOT_FOUND", HTTPStatus: 404, Message: "Không tìm thấy người dùng."}},
		Handler:        handleListFollows,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "BLOCK_USER", HTTPMethod: "POST", RoutePath: "/users/block",
		Description: "Chặn/bỏ chặn 1 người dùng.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "user_id", In: "body", Type: "string", Required: true},
			{Name: "blocked", In: "body", Type: "boolean", Required: true},
		},
		BusinessErrors: []workspaces.BusinessError{{Code: "STAMPA_BLOCK_SELF", HTTPStatus: 400, Message: "Không thể chặn chính mình."}},
		Handler:        handleBlockUser,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "REPORT_CONTENT", HTTPMethod: "POST", RoutePath: "/reports",
		Description: "Báo cáo nội dung vi phạm.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "target_type", In: "body", Type: "string", Required: true, Enum: []string{"trip", "photo", "comment", "user"}},
			{Name: "target_id", In: "body", Type: "string", Required: true},
			{Name: "reason", In: "body", Type: "string", Required: true, Enum: []string{"spam", "inappropriate", "harassment", "privacy", "other"}},
			{Name: "detail", In: "body", Type: "string", MaxLength: 500},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "STAMPA_TARGET_NOT_FOUND", HTTPStatus: 404, Message: "Không tìm thấy nội dung này."},
			{Code: "STAMPA_REPORT_DUPLICATE", HTTPStatus: 409, Message: "Bạn đã báo cáo nội dung này rồi."},
		},
		Handler: handleReportContent,
	})
}

const autoHideReportThreshold = 3

func handleGetMyProfile(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	return loadFullProfile(c, tx, userID, userID)
}

func handleUpdateMyProfile(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	ctx := c.Context()

	sets := []string{}
	args := []interface{}{userID}
	addSet := func(col string, val interface{}) {
		args = append(args, val)
		sets = append(sets, col+" = $"+itoa(len(args)))
	}

	if v, ok := body["display_name"]; ok {
		addSet("display_name", v)
	}
	if v, ok := body["bio"]; ok {
		addSet("bio", v)
	}
	if v, ok := body["home_country"]; ok {
		addSet("home_country", upperASCII(stringField(body, "home_country")))
		_ = v
	}
	if v, ok := body["avatar_media_id"]; ok {
		mediaID := stringField(body, "avatar_media_id")
		var ownerID string
		if err := tx.QueryRow(ctx, `SELECT owner_user_id FROM media WHERE id = $1`, mediaID).Scan(&ownerID); err != nil || ownerID != userID {
			return nil, apperrors.New(403, "STAMPA_PHOTO_NOT_OWNED", "Ảnh này không thuộc về bạn.")
		}
		addSet("avatar_media_id", mediaID)
		_ = v
	}
	if rawUsername, ok := body["username"]; ok {
		username := stringField(body, "username")
		_ = rawUsername
		lower := lowerASCII(username)
		if !usernameRegex.MatchString(lower) {
			return nil, apperrors.New(422, "STAMPA_USERNAME_INVALID", "Username không hợp lệ.")
		}
		var exists string
		err := tx.QueryRow(ctx, `SELECT id FROM users WHERE username_lower = $1 AND id != $2`, lower, userID).Scan(&exists)
		if err == nil {
			return nil, apperrors.New(409, "STAMPA_USERNAME_TAKEN", "Username đã có người dùng.")
		}
		addSet("username", username)
		addSet("username_lower", lower)
	}

	if len(sets) > 0 {
		query := "UPDATE users SET " + joinComma(sets) + ", updated_at = NOW() WHERE id = $1"
		if _, err := tx.Exec(ctx, query, args...); err != nil {
			if workspaces.IsUniqueViolation(err) {
				return nil, apperrors.New(409, "STAMPA_USERNAME_TAKEN", "Username đã có người dùng.")
			}
			return nil, apperrors.ErrInternal
		}
	}

	profile, aerr := loadFullProfile(c, tx, userID, userID)
	if aerr != nil {
		return nil, aerr
	}
	return map[string]interface{}{"user": profile}, nil
}

func loadFullProfile(c *fiber.Ctx, tx pgx.Tx, viewerID, userID string) (map[string]interface{}, *apperrors.AppError) {
	ctx := c.Context()
	var username, displayName, bio, homeCountry *string
	var avatarMediaID *string
	var followersCount, followingCount int
	var isPro bool
	var createdAt time.Time
	err := tx.QueryRow(ctx, `
		SELECT username, display_name, bio, home_country, avatar_media_id, followers_count, following_count, is_pro, created_at
		FROM users WHERE id = $1`, userID).
		Scan(&username, &displayName, &bio, &homeCountry, &avatarMediaID, &followersCount, &followingCount, &isPro, &createdAt)
	if err != nil {
		return nil, apperrors.New(404, "STAMPA_USER_NOT_FOUND", "Không tìm thấy người dùng.")
	}

	mini := passportMini(ctx, tx, userID)

	return map[string]interface{}{
		"user_id": userID, "username": username, "display_name": displayName, "bio": bio,
		"avatar_url": avatarURLFor(c, ctx, tx, avatarMediaID), "home_country": homeCountry,
		"followers_count": followersCount, "following_count": followingCount, "is_pro": isPro,
		"passport_mini": mini, "created_at": createdAt,
	}, nil
}

// passportMini tính tóm tắt hộ chiếu hiển thị trên hồ sơ (GET_MY_PROFILE/GET_PUBLIC_PROFILE) —
// LUÔN tính từ danh mục catalog thật (destinations_catalog), không hard-code số tỉnh (xem ghi
// chú #27 GET_PASSPORT_SUMMARY trong order doc: tổng số phải lấy từ catalog đang nạp).
func passportMini(ctx context.Context, tx pgx.Tx, userID string) map[string]interface{} {
	var vnStamped, vnTotal, countriesStamped int
	var totalDistanceM int64
	_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM passport_stamps WHERE user_id = $1 AND country = 'VN'`, userID).Scan(&vnStamped)
	_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM destinations_catalog WHERE country = 'VN' AND is_country = false`).Scan(&vnTotal)
	_ = tx.QueryRow(ctx, `SELECT COUNT(DISTINCT country) FROM passport_stamps WHERE user_id = $1`, userID).Scan(&countriesStamped)
	_ = tx.QueryRow(ctx, `SELECT COALESCE(SUM(distance_m),0) FROM trips WHERE user_id = $1 AND deleted_at IS NULL`, userID).Scan(&totalDistanceM)
	return map[string]interface{}{
		"vn_stamped": vnStamped, "vn_total": vnTotal, "countries_stamped": countriesStamped,
		"total_distance_km": float64(totalDistanceM) / 1000,
	}
}

func avatarURLFor(c *fiber.Ctx, ctx context.Context, tx pgx.Tx, mediaID *string) interface{} {
	return resolveMediaURL(c, ctx, tx, mediaID)
}

func handleGetPublicProfile(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	viewerID := currentUserID(c)
	targetUserID := c.Query("user_id")
	ctx := c.Context()
	if targetUserID == "" {
		username := lowerASCII(c.Query("username"))
		if err := tx.QueryRow(ctx, `SELECT id FROM users WHERE username_lower = $1`, username).Scan(&targetUserID); err != nil {
			return nil, apperrors.New(404, "STAMPA_USER_NOT_FOUND", "Không tìm thấy người dùng.")
		}
	}

	if isBlockedEitherWayReal(ctx, tx, viewerID, targetUserID) {
		return nil, apperrors.New(403, "STAMPA_USER_BLOCKED", "Không thể xem hồ sơ này.")
	}

	profile, aerr := loadFullProfile(c, tx, viewerID, targetUserID)
	if aerr != nil {
		return nil, aerr
	}
	var isFollowing, followsMe bool
	_ = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM follows WHERE follower_id=$1 AND followee_id=$2)`, viewerID, targetUserID).Scan(&isFollowing)
	_ = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM follows WHERE follower_id=$1 AND followee_id=$2)`, targetUserID, viewerID).Scan(&followsMe)
	profile["is_following"] = isFollowing
	profile["follows_me"] = followsMe
	profile["is_blocked"] = false
	profile["recent_trips"] = listRecentPublicTrips(ctx, tx, viewerID, targetUserID, isFollowing && followsMe)
	return profile, nil
}

// listRecentPublicTrips trả tối đa 5 chuyến gần nhất của ownerID mà viewerID có quyền xem:
// public (đã qua publish_at), hoặc friends-only nếu 2 bên theo dõi lẫn nhau (mutual).
func listRecentPublicTrips(ctx context.Context, tx pgx.Tx, viewerID, ownerID string, mutual bool) []interface{} {
	visibilities := []string{"public"}
	if mutual || viewerID == ownerID {
		visibilities = append(visibilities, "friends")
	}
	if viewerID == ownerID {
		visibilities = append(visibilities, "private")
	}
	rows, err := tx.Query(ctx, `
		SELECT id, title, cover_photo_id, distance_m,
		       EXTRACT(DAY FROM COALESCE(ended_at, NOW()) - started_at)::int + 1,
		       likes_count
		FROM trips
		WHERE user_id = $1 AND deleted_at IS NULL AND hidden_at IS NULL
		  AND visibility = ANY($2) AND (visibility != 'public' OR publish_at IS NULL OR publish_at <= NOW())
		ORDER BY started_at DESC LIMIT 5`, ownerID, visibilities)
	if err != nil {
		return []interface{}{}
	}
	defer rows.Close()
	out := []interface{}{}
	for rows.Next() {
		var id, title string
		var coverPhotoID *string
		var distanceM int64
		var days, likes int
		if err := rows.Scan(&id, &title, &coverPhotoID, &distanceM, &days, &likes); err != nil {
			continue
		}
		out = append(out, map[string]interface{}{
			"trip_id": id, "title": title, "cover_url": coverPhotoID, "days": days,
			"distance_km": float64(distanceM) / 1000, "likes_count": likes,
		})
	}
	return out
}

func joinComma(parts []string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += ", "
		}
		out += p
	}
	return out
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	buf := [20]byte{}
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

func lowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

func handleFollowUser(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	targetID := stringField(body, "user_id")
	ctx := c.Context()
	if targetID == userID {
		return nil, apperrors.New(400, "STAMPA_FOLLOW_SELF", "Không thể theo dõi chính mình.")
	}
	if isBlockedEitherWayReal(ctx, tx, userID, targetID) {
		return nil, apperrors.New(403, "STAMPA_USER_BLOCKED", "Không thể theo dõi người dùng này.")
	}
	var count int
	_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM follows WHERE follower_id = $1`, userID).Scan(&count)
	if count >= 5000 {
		return nil, apperrors.New(429, "STAMPA_FOLLOW_LIMIT", "Đã đạt giới hạn theo dõi.")
	}

	tag, err := tx.Exec(ctx, `INSERT INTO follows (follower_id, followee_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, userID, targetID)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	if tag.RowsAffected() > 0 {
		if _, err := tx.Exec(ctx, `UPDATE users SET following_count = following_count + 1 WHERE id = $1`, userID); err != nil {
			return nil, apperrors.ErrInternal
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET followers_count = followers_count + 1 WHERE id = $1`, targetID); err != nil {
			return nil, apperrors.ErrInternal
		}
		if err := createNotification(ctx, tx, targetID, "follow", userID, "user", userID, ""); err != nil {
			return nil, apperrors.ErrInternal
		}
	}

	var followersCount int
	_ = tx.QueryRow(ctx, `SELECT followers_count FROM users WHERE id = $1`, targetID).Scan(&followersCount)
	return map[string]interface{}{"is_following": true, "followers_count": followersCount}, nil
}

func handleUnfollowUser(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	targetID := stringField(body, "user_id")
	ctx := c.Context()

	tag, err := tx.Exec(ctx, `DELETE FROM follows WHERE follower_id = $1 AND followee_id = $2`, userID, targetID)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	if tag.RowsAffected() > 0 {
		_, _ = tx.Exec(ctx, `UPDATE users SET following_count = GREATEST(following_count - 1, 0) WHERE id = $1`, userID)
		_, _ = tx.Exec(ctx, `UPDATE users SET followers_count = GREATEST(followers_count - 1, 0) WHERE id = $1`, targetID)
	}
	var followersCount int
	_ = tx.QueryRow(ctx, `SELECT followers_count FROM users WHERE id = $1`, targetID).Scan(&followersCount)
	return map[string]interface{}{"is_following": false, "followers_count": followersCount}, nil
}

func handleListFollows(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	viewerID := currentUserID(c)
	targetID := c.Query("user_id")
	listType := c.Query("type")
	limit := queryIntDefault(c, "limit", 20, 1, 50)
	cursor := parseCursorTime(c)
	ctx := c.Context()

	// is_following lấy qua EXISTS subquery ngay trong SELECT (không query riêng từng dòng
	// trong lúc rows của query ngoài còn mở — pgx không hỗ trợ 2 Rows mở song song trên cùng
	// 1 tx/connection, query lồng kiểu đó âm thầm trả rỗng chứ không báo lỗi rõ ràng).
	var query string
	if listType == "following" {
		query = `
			SELECT u.id, u.username, u.display_name, u.avatar_media_id, f.created_at,
			       EXISTS(SELECT 1 FROM follows vf WHERE vf.follower_id=$4 AND vf.followee_id=u.id)
			FROM follows f JOIN users u ON u.id = f.followee_id
			WHERE f.follower_id = $1 AND ($2::timestamptz IS NULL OR f.created_at < $2)
			ORDER BY f.created_at DESC LIMIT $3`
	} else {
		query = `
			SELECT u.id, u.username, u.display_name, u.avatar_media_id, f.created_at,
			       EXISTS(SELECT 1 FROM follows vf WHERE vf.follower_id=$4 AND vf.followee_id=u.id)
			FROM follows f JOIN users u ON u.id = f.follower_id
			WHERE f.followee_id = $1 AND ($2::timestamptz IS NULL OR f.created_at < $2)
			ORDER BY f.created_at DESC LIMIT $3`
	}
	rows, err := tx.Query(ctx, query, targetID, cursor, limit, viewerID)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	items := []map[string]interface{}{}
	var lastCreated time.Time
	for rows.Next() {
		var id string
		var username, displayName, avatarMediaID *string
		var createdAt time.Time
		var isFollowing bool
		if err := rows.Scan(&id, &username, &displayName, &avatarMediaID, &createdAt, &isFollowing); err != nil {
			return nil, apperrors.ErrInternal
		}
		items = append(items, map[string]interface{}{
			"user_id": id, "username": username, "display_name": displayName,
			"avatar_url": avatarURLFor(c, ctx, tx, avatarMediaID), "is_following": isFollowing,
		})
		lastCreated = createdAt
	}
	var nextCursor interface{}
	if len(items) == limit {
		nextCursor = cursorFromTime(lastCreated)
	}
	return map[string]interface{}{"items": items, "next_cursor": nextCursor}, nil
}

func handleBlockUser(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	targetID := stringField(body, "user_id")
	blocked := boolFieldDefault(body, "blocked", true)
	ctx := c.Context()
	if targetID == userID {
		return nil, apperrors.New(400, "STAMPA_BLOCK_SELF", "Không thể chặn chính mình.")
	}

	if blocked {
		if _, err := tx.Exec(ctx, `INSERT INTO blocks (blocker_id, blocked_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, userID, targetID); err != nil {
			return nil, apperrors.ErrInternal
		}
		// Chặn tự huỷ theo dõi 2 chiều.
		if tag, err := tx.Exec(ctx, `DELETE FROM follows WHERE (follower_id=$1 AND followee_id=$2) OR (follower_id=$2 AND followee_id=$1)`, userID, targetID); err == nil && tag.RowsAffected() > 0 {
			_, _ = tx.Exec(ctx, `UPDATE users SET following_count = GREATEST(following_count-1,0) WHERE id IN ($1,$2)`, userID, targetID)
			_, _ = tx.Exec(ctx, `UPDATE users SET followers_count = GREATEST(followers_count-1,0) WHERE id IN ($1,$2)`, userID, targetID)
		}
	} else {
		if _, err := tx.Exec(ctx, `DELETE FROM blocks WHERE blocker_id = $1 AND blocked_id = $2`, userID, targetID); err != nil {
			return nil, apperrors.ErrInternal
		}
	}
	return map[string]interface{}{"user_id": targetID, "blocked": blocked}, nil
}

func handleReportContent(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	targetType := stringField(body, "target_type")
	targetID := stringField(body, "target_id")
	reason := stringField(body, "reason")
	detail := stringField(body, "detail")
	ctx := c.Context()

	if !targetExists(ctx, tx, targetType, targetID) {
		return nil, apperrors.New(404, "STAMPA_TARGET_NOT_FOUND", "Không tìm thấy nội dung này.")
	}

	var reportID string
	err := tx.QueryRow(ctx, `
		INSERT INTO reports (reporter_id, target_type, target_id, reason, detail) VALUES ($1,$2,$3,$4,NULLIF($5,''))
		RETURNING id`, userID, targetType, targetID, reason, detail).Scan(&reportID)
	if err != nil {
		if workspaces.IsUniqueViolation(err) {
			return nil, apperrors.New(409, "STAMPA_REPORT_DUPLICATE", "Bạn đã báo cáo nội dung này rồi.")
		}
		return nil, apperrors.ErrInternal
	}

	var distinctReporters int
	_ = tx.QueryRow(ctx, `SELECT COUNT(DISTINCT reporter_id) FROM reports WHERE target_type = $1 AND target_id = $2`, targetType, targetID).Scan(&distinctReporters)
	if distinctReporters >= autoHideReportThreshold {
		switch targetType {
		case "trip":
			_, _ = tx.Exec(ctx, `UPDATE trips SET hidden_at = COALESCE(hidden_at, NOW()) WHERE id = $1`, targetID)
		case "comment":
			_, _ = tx.Exec(ctx, `UPDATE trip_comments SET hidden_at = COALESCE(hidden_at, NOW()) WHERE id = $1`, targetID)
		}
	}

	return map[string]interface{}{"report_id": reportID, "status": "received"}, nil
}

func targetExists(ctx context.Context, tx pgx.Tx, targetType, targetID string) bool {
	var exists bool
	var query string
	switch targetType {
	case "trip":
		query = `SELECT EXISTS(SELECT 1 FROM trips WHERE id = $1 AND deleted_at IS NULL)`
	case "comment":
		query = `SELECT EXISTS(SELECT 1 FROM trip_comments WHERE id = $1 AND deleted_at IS NULL)`
	case "user":
		query = `SELECT EXISTS(SELECT 1 FROM users WHERE id = $1)`
	case "photo":
		query = `SELECT EXISTS(SELECT 1 FROM trip_photos WHERE id = $1)`
	default:
		return false
	}
	_ = tx.QueryRow(ctx, query, targetID).Scan(&exists)
	return exists
}

func isBlockedEitherWayReal(ctx context.Context, tx pgx.Tx, a, b string) bool {
	var exists bool
	_ = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM blocks WHERE (blocker_id=$1 AND blocked_id=$2) OR (blocker_id=$2 AND blocked_id=$1))`, a, b).Scan(&exists)
	return exists
}

func createNotification(ctx context.Context, tx pgx.Tx, recipientID, notifType, actorID, targetType, targetID, text string) error {
	if recipientID == actorID {
		return nil // không tự thông báo cho chính mình
	}
	// actor_user_id là UUID, không được bọc NULLIF($3,'') như 3 cột text còn lại — ép Postgres
	// suy kiểu $3 theo literal '' (text) thay vì theo cột đích, báo lỗi "actor_user_id is of
	// type uuid but expression is of type text" (phát hiện khi test FOLLOW_USER cho issue #4).
	// actorID ở đây không bao giờ rỗng (xem các lời gọi hàm này), nên không cần NULLIF.
	_, err := tx.Exec(ctx, `
		INSERT INTO notifications (recipient_user_id, type, actor_user_id, target_type, target_id, text)
		VALUES ($1,$2,$3::uuid,NULLIF($4,''),NULLIF($5,''),NULLIF($6,''))`,
		recipientID, notifType, actorID, targetType, targetID, text)
	return err
}
