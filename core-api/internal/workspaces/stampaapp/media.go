// media.go — Nhóm "Ảnh & Media" (API #44-#46 MVP; #47 IMPORT_TRIP_FROM_PHOTOS là GĐ2, bỏ qua —
// cần kho draft tạm 24h mà chưa có hạ tầng worker xử lý EXIF hàng loạt phía server).
//
// Ghi chú thiết kế (giới hạn đã biết, cần người dùng xác nhận):
//  1. KHÔNG có pipeline xử lý ảnh thật (resize/thumbnail, đọc & xoá EXIF) trong backend này —
//     repo chưa có thư viện xử lý ảnh nào được dùng ở nơi khác. Vì vậy thumb_keys (3 kích cỡ)
//     và exif_stripped_key hiện TRỎ VỀ CÙNG storage_key gốc (client tải lên là dùng được ngay),
//     KHÔNG có bước resize/strip EXIF thật nào chạy phía server. Đây là giới hạn MVP đã biết,
//     không phải lỗi bỏ sót — cần 1 worker ảnh (vd. libvips/imaging) để làm đúng như order doc.
//  2. ATTACH_TRIP_PHOTOS located_by=nearest_track: ghép theo trip_points.t gần taken_at nhất
//     (sai số có thể lớn nếu trip thưa điểm) — không có thuật toán nội suy phức tạp hơn.
package stampaapp

import (
	"context"
	"math"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/storage"
	"dev1002-api-center/core-api/internal/workspaces"
)

var allowedMediaContentTypes = map[string]bool{"image/jpeg": true, "image/heic": true, "image/png": true, "image/webp": true}

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "REQUEST_MEDIA_UPLOAD", HTTPMethod: "POST", RoutePath: "/media/upload-url",
		Description: "Xin URL tải ảnh trực tiếp lên kho lưu trữ (presigned PUT, hết hạn 900s).",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "purpose", In: "body", Type: "string", Required: true, Enum: []string{"trip_photo", "avatar"}},
			{Name: "content_type", In: "body", Type: "string", Required: true, Enum: []string{"image/jpeg", "image/heic", "image/png", "image/webp"}},
			{Name: "size_bytes", In: "body", Type: "number", Required: true},
			{Name: "sha256", In: "body", Type: "string", MinLength: 64, MaxLength: 64},
			{Name: "count", In: "body", Type: "number"},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "STAMPA_MEDIA_TOO_LARGE", HTTPStatus: 413, Message: "Ảnh quá lớn."},
			{Code: "STAMPA_MEDIA_TYPE_UNSUPPORTED", HTTPStatus: 415, Message: "Định dạng ảnh không được hỗ trợ."},
			{Code: "STAMPA_PHOTO_QUOTA", HTTPStatus: 402, Message: "Đã vượt quá giới hạn số ảnh/chuyến đi của gói miễn phí."},
		},
		Handler: handleRequestMediaUpload,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "ATTACH_TRIP_PHOTOS", HTTPMethod: "POST", RoutePath: "/trips/photos",
		Description: "Gắn ảnh đã tải lên vào 1 chuyến đi, kèm toạ độ/thời gian chụp.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "trip_id", In: "body", Type: "string", Required: true},
			{Name: "photos", In: "body", Type: "array", Required: true},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "STAMPA_MEDIA_NOT_READY", HTTPStatus: 409, Message: "Ảnh chưa tải lên xong hoặc không thuộc về bạn."},
			{Code: "STAMPA_TRIP_NOT_FOUND", HTTPStatus: 404, Message: "Không tìm thấy chuyến đi."},
		},
		Handler: handleAttachTripPhotos,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "DELETE_TRIP_PHOTO", HTTPMethod: "DELETE", RoutePath: "/trips/photos",
		Description: "Xoá 1 hoặc nhiều ảnh khỏi chuyến đi.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "trip_id", In: "body", Type: "string", Required: true},
			{Name: "photo_ids", In: "body", Type: "array", Required: true},
		},
		BusinessErrors: []workspaces.BusinessError{{Code: "STAMPA_PHOTO_NOT_OWNED", HTTPStatus: 403, Message: "Ảnh không thuộc về bạn."}},
		Handler:        handleDeleteTripPhoto,
	})
}

// resolveMediaURL đổi media_id (khoá bảng media) thành presigned GET URL (hết hạn 1h). Dùng
// cho MỌI avatar_url/cover_url/photo url đang trả về media_id thô (issue #4 mục 3 trên
// stamppaapp) — ảnh người dùng tải lên không công khai và không có domain CDN cố định như ảnh
// con dấu SVG (xem config.go stamp_cdn_base, asset công khai, KHÔNG đi qua hàm này).
func resolveMediaURL(c *fiber.Ctx, ctx context.Context, tx pgx.Tx, mediaID *string) interface{} {
	if mediaID == nil || *mediaID == "" {
		return nil
	}
	var storageKey string
	if err := tx.QueryRow(ctx, `SELECT storage_key FROM media WHERE id = $1`, *mediaID).Scan(&storageKey); err != nil {
		return nil
	}
	return resolveStorageKeyURL(c, ctx, tx, storageKey)
}

// resolveStorageKeyURL presign thẳng 1 storage_key đã biết sẵn (không cần tra bảng media) —
// dùng khi đã có storage_key trong tay (vd. ATTACH_TRIP_PHOTOS vừa ghi xong).
func resolveStorageKeyURL(c *fiber.Ctx, ctx context.Context, tx pgx.Tx, storageKey string) interface{} {
	if storageKey == "" {
		return nil
	}
	set, err := workspaces.Storage().LoadTx(ctx, tx)
	if err != nil {
		return nil
	}
	url, err := storageSignGet(c, set, storageKey)
	if err != nil {
		return nil
	}
	return url
}

func isProUser(ctx context.Context, tx pgx.Tx, userID string) bool {
	var status string
	_ = tx.QueryRow(ctx, `SELECT status FROM pro_subscriptions WHERE user_id = $1`, userID).Scan(&status)
	return status == "trial" || status == "active" || status == "grace_period"
}

func handleRequestMediaUpload(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	purpose := stringField(body, "purpose")
	contentType := stringField(body, "content_type")
	sizeBytesF, _ := numberField(body, "size_bytes")
	sizeBytes := int64(sizeBytesF)
	sha256 := nullableString(stringField(body, "sha256"))
	countF, hasCount := numberField(body, "count")
	count := 1
	if hasCount {
		count = int(countF)
	}
	if count < 1 {
		count = 1
	}
	if count > 50 {
		count = 50
	}

	if !allowedMediaContentTypes[contentType] {
		return nil, apperrors.New(415, "STAMPA_MEDIA_TYPE_UNSUPPORTED", "Định dạng ảnh không được hỗ trợ.")
	}
	maxBytes := int64(12 * 1024 * 1024)
	if isProUser(ctx, tx, userID) {
		maxBytes = 20 * 1024 * 1024
	}
	if sizeBytes > maxBytes {
		return nil, apperrors.New(413, "STAMPA_MEDIA_TOO_LARGE", "Ảnh quá lớn.")
	}

	set, err := workspaces.Storage().LoadTx(ctx, tx)
	if err != nil {
		return nil, apperrors.New(503, "STORAGE_NOT_CONFIGURED", "Hệ thống chưa cấu hình kết nối lưu trữ.")
	}

	uploads := make([]interface{}, 0, count)
	for i := 0; i < count; i++ {
		mediaIDHex, err := generateRandomHex(16)
		if err != nil {
			return nil, apperrors.ErrInternal
		}
		storageKey := mediaStorageKey(userID, mediaIDHex, "")
		var mediaID string
		err = tx.QueryRow(ctx, `
			INSERT INTO media (owner_user_id, purpose, content_type, size_bytes, sha256, status, storage_key, presign_expires_at)
			VALUES ($1,$2,$3,$4,$5,'pending',$6,$7) RETURNING id`,
			userID, purpose, contentType, sizeBytes, sha256, storageKey, time.Now().Add(15*time.Minute)).Scan(&mediaID)
		if err != nil {
			return nil, apperrors.ErrInternal
		}
		uploadURL, err := storageSignPut(c, set, storageKey, contentType, 15*time.Minute)
		if err != nil {
			return nil, apperrors.ErrInternal
		}
		uploads = append(uploads, map[string]interface{}{
			"media_id": mediaID, "upload_url": uploadURL, "method": "PUT",
			"headers": map[string]interface{}{"Content-Type": contentType}, "expires_in": 900,
		})
	}

	return map[string]interface{}{"uploads": uploads}, nil
}

func handleAttachTripPhotos(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	tripID := stringField(body, "trip_id")
	photosRaw, _ := body["photos"].([]interface{})

	var ownerID string
	var startedAt time.Time
	if err := tx.QueryRow(ctx, `SELECT user_id, started_at FROM trips WHERE id = $1 AND deleted_at IS NULL`, tripID).Scan(&ownerID, &startedAt); err != nil || ownerID != userID {
		return nil, apperrors.New(404, "STAMPA_TRIP_NOT_FOUND", "Không tìm thấy chuyến đi.")
	}

	var existingCount int
	_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM trip_photos WHERE trip_id = $1`, tripID).Scan(&existingCount)
	quota := 50
	unlimited := isProUser(ctx, tx, userID)

	attached := []interface{}{}
	failed := []interface{}{}
	for _, raw := range photosRaw {
		m, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		mediaID := stringField(m, "media_id")
		if !unlimited && existingCount >= quota {
			failed = append(failed, map[string]interface{}{"media_id": mediaID, "reason": "STAMPA_PHOTO_QUOTA"})
			continue
		}

		var ownerUserID, status, storageKey string
		if err := tx.QueryRow(ctx, `SELECT owner_user_id, status, storage_key FROM media WHERE id = $1`, mediaID).Scan(&ownerUserID, &status, &storageKey); err != nil || ownerUserID != userID {
			failed = append(failed, map[string]interface{}{"media_id": mediaID, "reason": "STAMPA_MEDIA_NOT_READY"})
			continue
		}
		if status == "pending" {
			// Trước đây chuyển pending -> uploaded không kiểm tra file có thật trên R2 không
			// (issue #4 mục 5) — client có thể gọi ATTACH_TRIP_PHOTOS trước khi PUT presigned
			// URL xong (hoặc PUT thất bại) và ảnh sẽ bị coi là "đã gắn" dù chưa hề tồn tại.
			set, serr := workspaces.Storage().LoadTx(ctx, tx)
			if serr != nil {
				failed = append(failed, map[string]interface{}{"media_id": mediaID, "reason": "STAMPA_MEDIA_NOT_READY"})
				continue
			}
			exists, herr := storage.HeadObject(ctx, set, storageKey)
			if herr != nil || !exists {
				failed = append(failed, map[string]interface{}{"media_id": mediaID, "reason": "STAMPA_MEDIA_NOT_READY"})
				continue
			}
			// Chưa có pipeline resize/xoá EXIF thật (xem ghi chú đầu file) — gán tạm
			// exif_stripped_key/thumb_keys trỏ về cùng storage_key gốc để các API đọc ảnh
			// công khai (GET_PLACE_DETAIL...) không còn bỏ qua ảnh vì cột này là NULL.
			thumbKeysJSON, _ := jsonMarshalAny(map[string]string{"small": storageKey, "medium": storageKey, "large": storageKey})
			_, _ = tx.Exec(ctx, `UPDATE media SET status = 'uploaded', exif_stripped_key = $2, thumb_keys = $3::jsonb
				WHERE id = $1`, mediaID, storageKey, thumbKeysJSON)
		}

		takenAt := parseTimeOrNow(stringField(m, "taken_at"))
		var lat, lng *float64
		locatedBy := "none"
		if v, ok := numberField(m, "lat"); ok {
			lat = &v
			locatedBy = "device_gps"
		}
		if v, ok := numberField(m, "lng"); ok {
			lng = &v
		}
		if lat == nil || lng == nil {
			if nLat, nLng, found := nearestTrackPoint(ctx, tx, tripID, takenAt); found {
				lat, lng = &nLat, &nLng
				locatedBy = "nearest_track"
			}
		}
		caption := nullableString(stringField(m, "caption"))
		dayIndex := int(takenAt.Sub(startedAt).Hours() / 24)
		if dayIndex < 0 {
			dayIndex = 0
		}

		var photoID string
		if err := tx.QueryRow(ctx, `
			INSERT INTO trip_photos (trip_id, media_id, taken_at, lat, lng, located_by, caption, day_index)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`,
			tripID, mediaID, takenAt, lat, lng, locatedBy, caption, dayIndex).Scan(&photoID); err != nil {
			failed = append(failed, map[string]interface{}{"media_id": mediaID, "reason": "STAMPA_MEDIA_NOT_READY"})
			continue
		}
		existingCount++
		attached = append(attached, map[string]interface{}{
			"photo_id": photoID, "media_id": mediaID, "thumb_url": resolveStorageKeyURL(c, ctx, tx, storageKey), "day": dayIndex + 1,
			"lat": lat, "lng": lng, "located_by": locatedBy,
		})
	}

	return map[string]interface{}{"attached": attached, "failed": failed}, nil
}

// nearestTrackPoint tìm điểm GPS của trip gần thời điểm chụp ảnh NHẤT (theo t) khi ảnh không
// có toạ độ riêng — xấp xỉ đơn giản, không nội suy giữa 2 điểm.
func nearestTrackPoint(ctx context.Context, tx pgx.Tx, tripID string, takenAt time.Time) (float64, float64, bool) {
	targetMs := takenAt.UnixMilli()
	rows, err := tx.Query(ctx, `SELECT t, lat, lng FROM trip_points WHERE trip_id = $1 ORDER BY seq, idx`, tripID)
	if err != nil {
		return 0, 0, false
	}
	defer rows.Close()
	found := false
	var bestLat, bestLng float64
	bestDiff := math.MaxInt64
	for rows.Next() {
		var t int64
		var lat, lng float64
		if rows.Scan(&t, &lat, &lng) != nil {
			continue
		}
		diff := int(math.Abs(float64(t - targetMs)))
		if diff < bestDiff {
			bestDiff = diff
			bestLat, bestLng = lat, lng
			found = true
		}
	}
	return bestLat, bestLng, found
}

func handleDeleteTripPhoto(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)
	tripID := stringField(body, "trip_id")
	photoIDsRaw, _ := body["photo_ids"].([]interface{})

	var ownerID string
	if err := tx.QueryRow(ctx, `SELECT user_id FROM trips WHERE id = $1`, tripID).Scan(&ownerID); err != nil || ownerID != userID {
		return nil, apperrors.New(403, "STAMPA_PHOTO_NOT_OWNED", "Ảnh không thuộc về bạn.")
	}

	deleted := []interface{}{}
	for _, raw := range photoIDsRaw {
		photoID, ok := raw.(string)
		if !ok {
			continue
		}
		tag, err := tx.Exec(ctx, `DELETE FROM trip_photos WHERE id = $1 AND trip_id = $2`, photoID, tripID)
		if err == nil && tag.RowsAffected() > 0 {
			deleted = append(deleted, photoID)
		}
	}

	return map[string]interface{}{"deleted": deleted}, nil
}
