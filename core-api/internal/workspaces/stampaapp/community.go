// community.go — Nhóm "Cộng đồng & Thông báo" (API #55-#62): GET_COMMUNITY_FEED, LIKE_TRIP,
// LIST_TRIP_COMMENTS, ADD_TRIP_COMMENT, DELETE_TRIP_COMMENT, LIST_NOTIFICATIONS,
// MARK_NOTIFICATIONS_READ, LOG_SHARE_EVENT.
//
// Ghi chú thiết kế (giới hạn đã biết):
//  1. ADD_TRIP_COMMENT: KHÔNG có bộ lọc tục tĩu VI/EN thật trong repo (đã xác nhận không có hạ
//     tầng kiểm duyệt nội dung nào sẵn có) — STAMPA_CONTENT_REJECTED được khai báo để tương thích
//     ngược nhưng KHÔNG BAO GIỜ được trả về trong code hiện tại. Giống hệt lựa chọn đã ghi nhận ở
//     UPDATE_TRIP (trips.go).
//  2. Fan-out push thật (APNs/FCM) KHÔNG được triển khai — notifications chỉ ghi vào DB, không
//     gửi push. push_tokens đã có bảng (settings.go/config.go) nhưng chưa có worker gửi.
//  3. "Nội dung bị ẩn do báo cáo" ở GET_COMMUNITY_FEED lọc qua trips.hidden_at (đã có cột sẵn) —
//     không có quy trình xét duyệt report tự động nào đặt giá trị này; đây là cột để Admin thủ
//     công ẩn, feed chỉ tôn trọng cột đó khi nó đã được set.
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
		AppCode: appCode, EndpointCode: "GET_COMMUNITY_FEED", HTTPMethod: "GET", RoutePath: "/feed",
		Description: "Feed Trip Card của những người mình theo dõi.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		Handler: handleGetCommunityFeed,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "LIKE_TRIP", HTTPMethod: "POST", RoutePath: "/trips/like",
		Description: "Thích/bỏ thích 1 chuyến đi.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "trip_id", In: "body", Type: "string", Required: true},
			{Name: "liked", In: "body", Type: "boolean", Required: true},
		},
		BusinessErrors: []workspaces.BusinessError{{Code: "STAMPA_TRIP_NOT_FOUND", HTTPStatus: 404, Message: "Không tìm thấy chuyến đi hoặc bạn không có quyền xem."}},
		Handler:        handleLikeTrip,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "LIST_TRIP_COMMENTS", HTTPMethod: "GET", RoutePath: "/trips/comments",
		Description: "Danh sách bình luận của 1 chuyến đi.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		BusinessErrors: []workspaces.BusinessError{{Code: "STAMPA_TRIP_NOT_FOUND", HTTPStatus: 404, Message: "Không tìm thấy chuyến đi hoặc bạn không có quyền xem."}},
		Handler:        handleListTripComments,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "ADD_TRIP_COMMENT", HTTPMethod: "POST", RoutePath: "/trips/comments",
		Description: "Thêm bình luận vào 1 chuyến đi.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "trip_id", In: "body", Type: "string", Required: true},
			{Name: "text", In: "body", Type: "string", Required: true, MinLength: 1, MaxLength: 500},
			{Name: "client_comment_id", In: "body", Type: "string", Required: true},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "STAMPA_CONTENT_REJECTED", HTTPStatus: 422, Message: "Nội dung bình luận không phù hợp."},
			{Code: "STAMPA_COMMENT_NOT_ALLOWED", HTTPStatus: 403, Message: "Chủ chuyến đi đã tắt bình luận hoặc đã chặn bạn."},
			{Code: "STAMPA_COMMENT_RATE", HTTPStatus: 429, Message: "Bạn đang bình luận quá nhanh, vui lòng thử lại sau."},
			{Code: "STAMPA_TRIP_NOT_FOUND", HTTPStatus: 404, Message: "Không tìm thấy chuyến đi hoặc bạn không có quyền xem."},
		},
		Handler: handleAddTripComment,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "DELETE_TRIP_COMMENT", HTTPMethod: "DELETE", RoutePath: "/trips/comments",
		Description: "Xoá 1 bình luận (chủ bình luận hoặc chủ chuyến đi).",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{{Name: "comment_id", In: "body", Type: "string", Required: true}},
		BusinessErrors: []workspaces.BusinessError{{Code: "STAMPA_COMMENT_FORBIDDEN", HTTPStatus: 403, Message: "Bạn không có quyền xoá bình luận này."}},
		Handler:        handleDeleteTripComment,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "LIST_NOTIFICATIONS", HTTPMethod: "GET", RoutePath: "/notifications",
		Description: "Danh sách thông báo, kèm số lượng chưa đọc.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		Handler: handleListNotifications,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "MARK_NOTIFICATIONS_READ", HTTPMethod: "POST", RoutePath: "/notifications/read",
		Description: "Đánh dấu đã đọc 1 số thông báo hoặc tất cả.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "notification_ids", In: "body", Type: "array"},
			{Name: "all", In: "body", Type: "boolean"},
		},
		Handler: handleMarkNotificationsRead,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "LOG_SHARE_EVENT", HTTPMethod: "POST", RoutePath: "/analytics/share",
		Description: "Ghi nhận 1 lượt chia sẻ thẻ bài để đo tỉ lệ chia sẻ.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "source", In: "body", Type: "string", Required: true, Enum: []string{"stamp_unlock", "trip", "passport"}},
			{Name: "format", In: "body", Type: "string", Required: true, Enum: []string{"story_9_16", "post_1_1", "video_9_16", "video_1_1"}},
			{Name: "template", In: "body", Type: "string", Required: true, Enum: []string{"paper", "night_atlas", "photo_overlay"}},
			{Name: "channel", In: "body", Type: "string", Required: true, Enum: []string{"save_image", "instagram", "facebook", "tiktok", "other"}},
			{Name: "trip_id", In: "body", Type: "string"},
			{Name: "destination_slug", In: "body", Type: "string"},
		},
		Handler: handleLogShareEvent,
	})
}

// tripViewAccess trả về (ownerID, true) nếu viewer có quyền xem trip (chủ, hoặc public/friends
// đã qua publish_at theo đúng quy tắc đã dùng ở GET_TRIP_DETAIL), ngược lại ("", false).
func tripViewAccess(ctx context.Context, tx pgx.Tx, tripID, viewerID string) (string, bool) {
	var ownerID, visibility string
	var publishAt *time.Time
	if err := tx.QueryRow(ctx, `SELECT user_id, visibility, publish_at FROM trips WHERE id = $1 AND deleted_at IS NULL`, tripID).
		Scan(&ownerID, &visibility, &publishAt); err != nil {
		return "", false
	}
	if ownerID == viewerID {
		return ownerID, true
	}
	if visibility == "private" {
		return "", false
	}
	if isBlockedEitherWayReal(ctx, tx, viewerID, ownerID) {
		return "", false
	}
	if visibility == "friends" {
		var mutual bool
		_ = tx.QueryRow(ctx, `
			SELECT EXISTS(SELECT 1 FROM follows WHERE follower_id=$1 AND followee_id=$2)
			       AND EXISTS(SELECT 1 FROM follows WHERE follower_id=$2 AND followee_id=$1)`, viewerID, ownerID).Scan(&mutual)
		if !mutual {
			return "", false
		}
	}
	if publishAt != nil && publishAt.After(time.Now()) {
		return "", false
	}
	return ownerID, true
}

func handleGetCommunityFeed(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	cursor := parseCursorTime(c)
	limit := queryIntDefault(c, "limit", 10, 1, 30)

	rows, err := tx.Query(ctx, `
		SELECT t.id, t.title, t.cover_photo_id, t.route_preview, t.started_at, t.ended_at, t.distance_m,
		       (SELECT COUNT(*) FROM trip_photos tp WHERE tp.trip_id = t.id), t.likes_count, t.comments_count,
		       EXISTS(SELECT 1 FROM trip_likes tl WHERE tl.trip_id=t.id AND tl.user_id=$1), t.publish_at,
		       u.id, u.display_name, u.avatar_media_id,
		       (SELECT COALESCE(array_agg(ps.destination_slug), ARRAY[]::text[]) FROM passport_stamps ps WHERE ps.trip_id = t.id)
		FROM trips t JOIN users u ON u.id = t.user_id
		WHERE t.deleted_at IS NULL AND t.hidden_at IS NULL AND t.user_id IN (SELECT followee_id FROM follows WHERE follower_id = $1)
		  AND t.visibility IN ('friends','public') AND t.publish_at IS NOT NULL AND t.publish_at <= NOW()
		  AND NOT EXISTS (SELECT 1 FROM blocks b WHERE (b.blocker_id=$1 AND b.blocked_id=t.user_id) OR (b.blocker_id=t.user_id AND b.blocked_id=$1))
		  AND ($2::timestamptz IS NULL OR t.publish_at < $2)
		ORDER BY t.publish_at DESC LIMIT $3`, userID, cursor, limit)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	items := []interface{}{}
	var lastPublishAt time.Time
	for rows.Next() {
		var id, title string
		var coverPhotoID *string
		var routePreview []byte
		var startedAt time.Time
		var endedAt *time.Time
		var distanceM int64
		var photosCount, likesCount, commentsCount int
		var likedByMe bool
		var publishAt time.Time
		var authorID string
		var authorName, authorAvatar *string
		var stamps []string
		if rows.Scan(&id, &title, &coverPhotoID, &routePreview, &startedAt, &endedAt, &distanceM, &photosCount, &likesCount, &commentsCount,
			&likedByMe, &publishAt, &authorID, &authorName, &authorAvatar, &stamps) != nil {
			continue
		}
		days := 1
		if endedAt != nil {
			days = int(endedAt.Sub(startedAt).Hours()/24) + 1
		}
		lastPublishAt = publishAt
		items = append(items, map[string]interface{}{
			"type": "trip", "trip_id": id,
			"author":        map[string]interface{}{"user_id": authorID, "display_name": authorName, "avatar_url": avatarURLFor(c, ctx, tx, authorAvatar)},
			"title":         title, "cover_url": resolveMediaURL(c, ctx, tx, coverPhotoID), "route_preview": jsonRawToAny(routePreview),
			"days":          days, "distance_km": float64(distanceM) / 1000, "photos_count": photosCount,
			"new_stamps":    stamps, "likes_count": likesCount, "comments_count": commentsCount,
			"liked_by_me":   likedByMe, "published_at": publishAt,
		})
	}
	var nextCursor interface{}
	if len(items) == limit {
		nextCursor = cursorFromTime(lastPublishAt)
	}
	return map[string]interface{}{"items": items, "next_cursor": nextCursor}, nil
}

func handleLikeTrip(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	tripID := stringField(body, "trip_id")
	liked := boolFieldDefault(body, "liked", true)

	ownerID, ok := tripViewAccess(ctx, tx, tripID, userID)
	if !ok {
		return nil, apperrors.New(404, "STAMPA_TRIP_NOT_FOUND", "Không tìm thấy chuyến đi hoặc bạn không có quyền xem.")
	}

	if liked {
		tag, err := tx.Exec(ctx, `INSERT INTO trip_likes (trip_id, user_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, tripID, userID)
		if err != nil {
			return nil, apperrors.ErrInternal
		}
		if tag.RowsAffected() > 0 {
			_, _ = tx.Exec(ctx, `UPDATE trips SET likes_count = likes_count + 1 WHERE id = $1`, tripID)
			if ownerID != userID {
				_, _ = tx.Exec(ctx, `INSERT INTO notifications (recipient_user_id, type, actor_user_id, target_type, target_id, text) VALUES ($1,'like',$2,'trip',$3,'đã thích chuyến đi của bạn')`,
					ownerID, userID, tripID)
			}
		}
	} else {
		tag, err := tx.Exec(ctx, `DELETE FROM trip_likes WHERE trip_id = $1 AND user_id = $2`, tripID, userID)
		if err != nil {
			return nil, apperrors.ErrInternal
		}
		if tag.RowsAffected() > 0 {
			_, _ = tx.Exec(ctx, `UPDATE trips SET likes_count = GREATEST(likes_count - 1, 0) WHERE id = $1`, tripID)
		}
	}

	var likesCount int
	_ = tx.QueryRow(ctx, `SELECT likes_count FROM trips WHERE id = $1`, tripID).Scan(&likesCount)
	return map[string]interface{}{"trip_id": tripID, "liked": liked, "likes_count": likesCount}, nil
}

func handleListTripComments(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	tripID := c.Query("trip_id")
	cursor := parseCursorTime(c)
	limit := queryIntDefault(c, "limit", 20, 1, 50)

	if _, ok := tripViewAccess(ctx, tx, tripID, userID); !ok {
		return nil, apperrors.New(404, "STAMPA_TRIP_NOT_FOUND", "Không tìm thấy chuyến đi hoặc bạn không có quyền xem.")
	}

	rows, err := tx.Query(ctx, `
		SELECT c.id, c.text, c.created_at, u.id, u.display_name, u.avatar_media_id
		FROM trip_comments c JOIN users u ON u.id = c.author_user_id
		WHERE c.trip_id = $1 AND c.deleted_at IS NULL AND c.hidden_at IS NULL
		  AND ($2::timestamptz IS NULL OR c.created_at > $2)
		ORDER BY c.created_at ASC LIMIT $3`, tripID, cursor, limit)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	items := []interface{}{}
	var lastCreated time.Time
	for rows.Next() {
		var id, text string
		var createdAt time.Time
		var authorID string
		var authorName, authorAvatar *string
		if rows.Scan(&id, &text, &createdAt, &authorID, &authorName, &authorAvatar) != nil {
			continue
		}
		lastCreated = createdAt
		items = append(items, map[string]interface{}{
			"comment_id": id, "author": map[string]interface{}{"user_id": authorID, "display_name": authorName, "avatar_url": avatarURLFor(c, ctx, tx, authorAvatar)},
			"text": text, "created_at": createdAt, "is_mine": authorID == userID,
		})
	}
	var nextCursor interface{}
	if len(items) == limit {
		nextCursor = cursorFromTime(lastCreated)
	}
	return map[string]interface{}{"items": items, "next_cursor": nextCursor}, nil
}

func handleAddTripComment(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	tripID := stringField(body, "trip_id")
	text := stringField(body, "text")
	clientCommentID := stringField(body, "client_comment_id")

	ownerID, ok := tripViewAccess(ctx, tx, tripID, userID)
	if !ok {
		return nil, apperrors.New(404, "STAMPA_TRIP_NOT_FOUND", "Không tìm thấy chuyến đi hoặc bạn không có quyền xem.")
	}
	if isBlockedEitherWayReal(ctx, tx, userID, ownerID) {
		return nil, apperrors.New(403, "STAMPA_COMMENT_NOT_ALLOWED", "Chủ chuyến đi đã tắt bình luận hoặc đã chặn bạn.")
	}

	var existingID, existingText string
	var existingCreatedAt time.Time
	if err := tx.QueryRow(ctx, `SELECT id, text, created_at FROM trip_comments WHERE author_user_id = $1 AND client_comment_id = $2`, userID, clientCommentID).
		Scan(&existingID, &existingText, &existingCreatedAt); err == nil {
		var commentsCount int
		_ = tx.QueryRow(ctx, `SELECT comments_count FROM trips WHERE id = $1`, tripID).Scan(&commentsCount)
		return map[string]interface{}{
			"comment": map[string]interface{}{"comment_id": existingID, "text": existingText, "created_at": existingCreatedAt, "is_mine": true},
			"comments_count": commentsCount,
		}, nil
	}

	var recentCount int
	_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM trip_comments WHERE author_user_id = $1 AND created_at >= NOW() - INTERVAL '1 minute'`, userID).Scan(&recentCount)
	if recentCount >= 5 {
		return nil, apperrors.New(429, "STAMPA_COMMENT_RATE", "Bạn đang bình luận quá nhanh, vui lòng thử lại sau.")
	}

	var commentID string
	var createdAt time.Time
	if err := tx.QueryRow(ctx, `
		INSERT INTO trip_comments (trip_id, author_user_id, text, client_comment_id) VALUES ($1,$2,$3,$4) RETURNING id, created_at`,
		tripID, userID, text, clientCommentID).Scan(&commentID, &createdAt); err != nil {
		return nil, apperrors.ErrInternal
	}
	_, _ = tx.Exec(ctx, `UPDATE trips SET comments_count = comments_count + 1 WHERE id = $1`, tripID)
	if ownerID != userID {
		_, _ = tx.Exec(ctx, `INSERT INTO notifications (recipient_user_id, type, actor_user_id, target_type, target_id, text) VALUES ($1,'comment',$2,'trip',$3,'đã bình luận về chuyến đi của bạn')`,
			ownerID, userID, tripID)
	}

	var commentsCount int
	_ = tx.QueryRow(ctx, `SELECT comments_count FROM trips WHERE id = $1`, tripID).Scan(&commentsCount)
	return map[string]interface{}{
		"comment": map[string]interface{}{"comment_id": commentID, "text": text, "created_at": createdAt, "is_mine": true},
		"comments_count": commentsCount,
	}, nil
}

func handleDeleteTripComment(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	commentID := stringField(body, "comment_id")

	var tripID, authorUserID, tripOwnerID string
	if err := tx.QueryRow(ctx, `
		SELECT c.trip_id, c.author_user_id, t.user_id FROM trip_comments c JOIN trips t ON t.id = c.trip_id
		WHERE c.id = $1 AND c.deleted_at IS NULL`, commentID).Scan(&tripID, &authorUserID, &tripOwnerID); err != nil {
		return nil, apperrors.New(403, "STAMPA_COMMENT_FORBIDDEN", "Bạn không có quyền xoá bình luận này.")
	}
	if authorUserID != userID && tripOwnerID != userID {
		return nil, apperrors.New(403, "STAMPA_COMMENT_FORBIDDEN", "Bạn không có quyền xoá bình luận này.")
	}

	if _, err := tx.Exec(ctx, `UPDATE trip_comments SET deleted_at = NOW() WHERE id = $1`, commentID); err != nil {
		return nil, apperrors.ErrInternal
	}
	_, _ = tx.Exec(ctx, `UPDATE trips SET comments_count = GREATEST(comments_count - 1, 0) WHERE id = $1`, tripID)

	var commentsCount int
	_ = tx.QueryRow(ctx, `SELECT comments_count FROM trips WHERE id = $1`, tripID).Scan(&commentsCount)
	return map[string]interface{}{"deleted": true, "comments_count": commentsCount}, nil
}

func handleListNotifications(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	cursor := parseCursorTime(c)
	limit := queryIntDefault(c, "limit", 20, 1, 50)

	var unreadCount int
	_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM notifications WHERE recipient_user_id = $1 AND read_at IS NULL`, userID).Scan(&unreadCount)

	rows, err := tx.Query(ctx, `
		SELECT n.id, n.type, n.actor_user_id, u.display_name, u.avatar_media_id, n.target_type, n.target_id, n.text, n.created_at, (n.read_at IS NOT NULL)
		FROM notifications n LEFT JOIN users u ON u.id = n.actor_user_id
		WHERE n.recipient_user_id = $1 AND ($2::timestamptz IS NULL OR n.created_at < $2)
		ORDER BY n.created_at DESC LIMIT $3`, userID, cursor, limit)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	items := []interface{}{}
	var lastCreated time.Time
	for rows.Next() {
		var id, notifType string
		var actorID, actorName, actorAvatar, targetType, targetID, text *string
		var createdAt time.Time
		var read bool
		if rows.Scan(&id, &notifType, &actorID, &actorName, &actorAvatar, &targetType, &targetID, &text, &createdAt, &read) != nil {
			continue
		}
		lastCreated = createdAt
		var actor interface{}
		if actorID != nil {
			actor = map[string]interface{}{"user_id": *actorID, "display_name": actorName, "avatar_url": avatarURLFor(c, ctx, tx, actorAvatar)}
		}
		items = append(items, map[string]interface{}{
			"notification_id": id, "type": notifType, "actor": actor,
			"target": map[string]interface{}{"type": targetType, "id": targetID, "title": nil},
			"text": text, "created_at": createdAt, "read": read,
		})
	}
	var nextCursor interface{}
	if len(items) == limit {
		nextCursor = cursorFromTime(lastCreated)
	}
	return map[string]interface{}{"unread_count": unreadCount, "items": items, "next_cursor": nextCursor}, nil
}

func handleMarkNotificationsRead(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	all := boolFieldDefault(body, "all", false)
	idsRaw, _ := body["notification_ids"].([]interface{})

	if all {
		_, _ = tx.Exec(ctx, `UPDATE notifications SET read_at = NOW() WHERE recipient_user_id = $1 AND read_at IS NULL`, userID)
	} else if len(idsRaw) > 0 {
		ids := make([]string, 0, len(idsRaw))
		for _, raw := range idsRaw {
			if s, ok := raw.(string); ok {
				ids = append(ids, s)
			}
		}
		if len(ids) > 100 {
			ids = ids[:100]
		}
		_, _ = tx.Exec(ctx, `UPDATE notifications SET read_at = NOW() WHERE recipient_user_id = $1 AND id = ANY($2) AND read_at IS NULL`, userID, ids)
	}

	var unreadCount int
	_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM notifications WHERE recipient_user_id = $1 AND read_at IS NULL`, userID).Scan(&unreadCount)
	return map[string]interface{}{"unread_count": unreadCount}, nil
}

func handleLogShareEvent(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	source := stringField(body, "source")
	format := stringField(body, "format")
	template := stringField(body, "template")
	channel := stringField(body, "channel")
	tripID := nullableString(stringField(body, "trip_id"))
	destSlug := nullableString(stringField(body, "destination_slug"))

	_, err := tx.Exec(ctx, `INSERT INTO share_events (user_id, source, format, template, channel, trip_id, destination_slug) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		userID, source, format, template, channel, tripID, destSlug)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	return map[string]interface{}{"logged": true}, nil
}
