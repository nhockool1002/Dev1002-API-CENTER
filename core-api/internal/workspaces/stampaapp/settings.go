// settings.go — Nhóm "Cài đặt & Quyền riêng tư" (API #19-#21): GET_SETTINGS, UPDATE_SETTINGS,
// REGISTER_PUSH_TOKEN.
package stampaapp

import (
	"context"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_SETTINGS", HTTPMethod: "GET", RoutePath: "/me/settings",
		Description: "Cài đặt đồng bộ cloud (quyền riêng tư + giao diện + thông báo).",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		Handler: handleGetSettings,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "UPDATE_SETTINGS", HTTPMethod: "PATCH", RoutePath: "/me/settings",
		Description: "Cập nhật từng phần cài đặt; đổi home_zone/visibility sẽ tính lại ẩn danh dữ liệu công khai cũ.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "privacy", In: "body", Type: "object"},
			{Name: "appearance", In: "body", Type: "object"},
			{Name: "notifications", In: "body", Type: "object"},
		},
		BusinessErrors: []workspaces.BusinessError{{Code: "STAMPA_SETTING_INVALID", HTTPStatus: 422, Message: "Giá trị cài đặt không hợp lệ."}},
		Handler:        handleUpdateSettings,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "REGISTER_PUSH_TOKEN", HTTPMethod: "POST", RoutePath: "/devices/push-token",
		Description: "Đăng ký/cập nhật push token của thiết bị.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "device_id", In: "body", Type: "string", Required: true, MinLength: 8, MaxLength: 64},
			{Name: "push_token", In: "body", Type: "string", Required: true, MaxLength: 512},
			{Name: "platform", In: "body", Type: "string", Required: true, Enum: []string{"ios", "android"}},
			{Name: "locale", In: "body", Type: "string", Enum: []string{"vi", "en"}},
			{Name: "timezone", In: "body", Type: "string", MaxLength: 64},
		},
		Handler: handleRegisterPushToken,
	})
}

func loadSettings(ctx context.Context, tx pgx.Tx, userID string) (map[string]interface{}, *apperrors.AppError) {
	var homeZoneEnabled, stripExif, stampSound, haptic, reduceMotion, notifLikes, notifComments, notifFollowers, notifMilestones bool
	var homeZoneLat, homeZoneLng *float64
	var homeZoneRadius, publishDelay int
	var defaultVisibility, profileVisibility, theme, language string
	err := tx.QueryRow(ctx, `
		SELECT home_zone_enabled, home_zone_lat, home_zone_lng, home_zone_radius_m, publish_delay_hours,
		       strip_exif_on_public, default_trip_visibility, profile_visibility, theme, language,
		       stamp_sound, haptic, reduce_motion, notif_likes, notif_comments, notif_new_followers, notif_milestones
		FROM user_settings WHERE user_id = $1`, userID).
		Scan(&homeZoneEnabled, &homeZoneLat, &homeZoneLng, &homeZoneRadius, &publishDelay,
			&stripExif, &defaultVisibility, &profileVisibility, &theme, &language,
			&stampSound, &haptic, &reduceMotion, &notifLikes, &notifComments, &notifFollowers, &notifMilestones)
	if err != nil {
		// user_settings được tạo cùng lúc với user ở finishLogin; nếu vì lý do gì đó chưa có
		// (tài khoản cũ trước khi cột này tồn tại), tạo mặc định ngay để không lỗi 500.
		if _, insErr := tx.Exec(ctx, `INSERT INTO user_settings (user_id) VALUES ($1) ON CONFLICT DO NOTHING`, userID); insErr != nil {
			return nil, apperrors.ErrInternal
		}
		return loadSettings(ctx, tx, userID)
	}

	var homeZoneCenter interface{}
	if homeZoneLat != nil && homeZoneLng != nil {
		homeZoneCenter = map[string]interface{}{"lat": *homeZoneLat, "lng": *homeZoneLng}
	}

	return map[string]interface{}{
		"privacy": map[string]interface{}{
			"home_zone_enabled": homeZoneEnabled, "home_zone_center": homeZoneCenter,
			"home_zone_radius_m": homeZoneRadius, "publish_delay_hours": publishDelay,
			"strip_exif_on_public": stripExif, "default_trip_visibility": defaultVisibility,
			"profile_visibility": profileVisibility,
		},
		"appearance": map[string]interface{}{
			"theme": theme, "language": language, "stamp_sound": stampSound, "haptic": haptic, "reduce_motion": reduceMotion,
		},
		"notifications": map[string]interface{}{
			"likes": notifLikes, "comments": notifComments, "new_followers": notifFollowers, "milestones": notifMilestones,
		},
	}, nil
}

func handleGetSettings(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	return loadSettings(c.Context(), tx, currentUserID(c))
}

var allowedRadii = map[int]bool{500: true, 1000: true, 1500: true, 2000: true}
var allowedDelays = map[int]bool{0: true, 6: true, 24: true, 72: true}

func handleUpdateSettings(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	ctx := c.Context()

	if _, err := tx.Exec(ctx, `INSERT INTO user_settings (user_id) VALUES ($1) ON CONFLICT DO NOTHING`, userID); err != nil {
		return nil, apperrors.ErrInternal
	}

	privacyChangedZoneOrVisibility := false

	if privacy, ok := body["privacy"].(map[string]interface{}); ok {
		if v, ok := privacy["home_zone_enabled"].(bool); ok {
			if _, err := tx.Exec(ctx, `UPDATE user_settings SET home_zone_enabled = $2 WHERE user_id = $1`, userID, v); err != nil {
				return nil, apperrors.ErrInternal
			}
			privacyChangedZoneOrVisibility = true
		}
		if center, ok := privacy["home_zone_center"].(map[string]interface{}); ok {
			lat, latOK := center["lat"].(float64)
			lng, lngOK := center["lng"].(float64)
			if !latOK || !lngOK || lat < -90 || lat > 90 || lng < -180 || lng > 180 {
				return nil, apperrors.New(422, "STAMPA_SETTING_INVALID", "Toạ độ vùng nhà không hợp lệ.")
			}
			if _, err := tx.Exec(ctx, `UPDATE user_settings SET home_zone_lat = $2, home_zone_lng = $3 WHERE user_id = $1`, userID, lat, lng); err != nil {
				return nil, apperrors.ErrInternal
			}
			privacyChangedZoneOrVisibility = true
		}
		if v, ok := privacy["home_zone_radius_m"].(float64); ok {
			if !allowedRadii[int(v)] {
				return nil, apperrors.New(422, "STAMPA_SETTING_INVALID", "Bán kính vùng nhà không hợp lệ.")
			}
			if _, err := tx.Exec(ctx, `UPDATE user_settings SET home_zone_radius_m = $2 WHERE user_id = $1`, userID, int(v)); err != nil {
				return nil, apperrors.ErrInternal
			}
			privacyChangedZoneOrVisibility = true
		}
		if v, ok := privacy["publish_delay_hours"].(float64); ok {
			if !allowedDelays[int(v)] {
				return nil, apperrors.New(422, "STAMPA_SETTING_INVALID", "Độ trễ đăng không hợp lệ.")
			}
			if _, err := tx.Exec(ctx, `UPDATE user_settings SET publish_delay_hours = $2 WHERE user_id = $1`, userID, int(v)); err != nil {
				return nil, apperrors.ErrInternal
			}
		}
		if v, ok := privacy["strip_exif_on_public"].(bool); ok {
			if _, err := tx.Exec(ctx, `UPDATE user_settings SET strip_exif_on_public = $2 WHERE user_id = $1`, userID, v); err != nil {
				return nil, apperrors.ErrInternal
			}
		}
		if v, ok := privacy["default_trip_visibility"].(string); ok {
			if v != "private" && v != "friends" && v != "public" {
				return nil, apperrors.New(422, "STAMPA_SETTING_INVALID", "Chế độ hiển thị không hợp lệ.")
			}
			if _, err := tx.Exec(ctx, `UPDATE user_settings SET default_trip_visibility = $2 WHERE user_id = $1`, userID, v); err != nil {
				return nil, apperrors.ErrInternal
			}
		}
		if v, ok := privacy["profile_visibility"].(string); ok {
			if v != "public" && v != "followers" {
				return nil, apperrors.New(422, "STAMPA_SETTING_INVALID", "Chế độ hiển thị hồ sơ không hợp lệ.")
			}
			if _, err := tx.Exec(ctx, `UPDATE user_settings SET profile_visibility = $2 WHERE user_id = $1`, userID, v); err != nil {
				return nil, apperrors.ErrInternal
			}
			privacyChangedZoneOrVisibility = true
		}
	}

	if appearance, ok := body["appearance"].(map[string]interface{}); ok {
		if v, ok := appearance["theme"].(string); ok {
			if _, err := tx.Exec(ctx, `UPDATE user_settings SET theme = $2 WHERE user_id = $1`, userID, v); err != nil {
				return nil, apperrors.ErrInternal
			}
		}
		if v, ok := appearance["language"].(string); ok {
			if _, err := tx.Exec(ctx, `UPDATE user_settings SET language = $2 WHERE user_id = $1`, userID, v); err != nil {
				return nil, apperrors.ErrInternal
			}
		}
		for key, col := range map[string]string{"stamp_sound": "stamp_sound", "haptic": "haptic", "reduce_motion": "reduce_motion"} {
			if v, ok := appearance[key].(bool); ok {
				if _, err := tx.Exec(ctx, `UPDATE user_settings SET `+col+` = $2 WHERE user_id = $1`, userID, v); err != nil {
					return nil, apperrors.ErrInternal
				}
			}
		}
	}

	if notif, ok := body["notifications"].(map[string]interface{}); ok {
		for key, col := range map[string]string{"likes": "notif_likes", "comments": "notif_comments", "new_followers": "notif_new_followers", "milestones": "notif_milestones"} {
			if v, ok := notif[key].(bool); ok {
				if _, err := tx.Exec(ctx, `UPDATE user_settings SET `+col+` = $2 WHERE user_id = $1`, userID, v); err != nil {
					return nil, apperrors.ErrInternal
				}
			}
		}
	}

	if _, err := tx.Exec(ctx, `UPDATE user_settings SET updated_at = NOW() WHERE user_id = $1`, userID); err != nil {
		return nil, apperrors.ErrInternal
	}

	if privacyChangedZoneOrVisibility {
		if err := reapplyPrivacyRedaction(ctx, tx, userID); err != nil {
			return nil, apperrors.ErrInternal
		}
	}

	settings, aerr := loadSettings(ctx, tx, userID)
	if aerr != nil {
		return nil, aerr
	}
	return map[string]interface{}{"settings": settings}, nil
}

func handleRegisterPushToken(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	deviceID := stringField(body, "device_id")
	pushToken := stringField(body, "push_token")
	platform := stringField(body, "platform")
	locale := stringField(body, "locale")
	timezone := stringField(body, "timezone")

	if _, err := tx.Exec(c.Context(), `
		INSERT INTO devices (user_id, device_id, platform, push_token, locale, timezone, last_seen_at)
		VALUES ($1,$2,$3,$4,NULLIF($5,''),NULLIF($6,''),NOW())
		ON CONFLICT (device_id) DO UPDATE SET
			user_id = EXCLUDED.user_id, platform = EXCLUDED.platform, push_token = EXCLUDED.push_token,
			locale = EXCLUDED.locale, timezone = EXCLUDED.timezone, last_seen_at = NOW()`,
		userID, deviceID, platform, pushToken, locale, timezone); err != nil {
		return nil, apperrors.ErrInternal
	}
	return map[string]interface{}{"registered": true}, nil
}
