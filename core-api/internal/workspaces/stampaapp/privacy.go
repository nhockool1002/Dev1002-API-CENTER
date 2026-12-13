// privacy.go — hiện thực mục "Quyền riêng tư vị trí" dùng chung bởi trips.go/explore.go/
// community.go/settings.go: home-area redaction (cắt điểm GPS quanh "vùng nhà"), publish delay
// (publish_at) và tiền đề cho EXIF stripping (áp dụng thật ở media.go khi xử lý ảnh).
//
// Thiết kế: trips.route_preview (bảng trips) là bản polyline RÚT GỌN đã redact sẵn theo cài đặt
// hiện tại của CHỦ chuyến — dùng cho mọi nơi hiển thị preview nhỏ (LIST_MY_TRIPS, feed, map
// overview) kể cả khi người xem không phải chủ, nên rẻ để cache và là đúng đối tượng mà
// UPDATE_SETTINGS cần "tính lại" khi home_zone/visibility đổi (xem reapplyPrivacyRedaction).
// Route chi tiết (GET_TRIP_DETAIL) luôn tính TRỰC TIẾP từ trip_points mỗi lần đọc, áp redaction
// theo cài đặt MỚI NHẤT khi viewer != owner — không cache bản chi tiết nên không cần job riêng.
package stampaapp

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
)

type homeZone struct {
	enabled bool
	lat     float64
	lng     float64
	radiusM int
}

func loadHomeZone(ctx context.Context, tx pgx.Tx, userID string) homeZone {
	var hz homeZone
	var lat, lng *float64
	_ = tx.QueryRow(ctx, `SELECT home_zone_enabled, home_zone_lat, home_zone_lng, home_zone_radius_m FROM user_settings WHERE user_id = $1`, userID).
		Scan(&hz.enabled, &lat, &lng, &hz.radiusM)
	if lat != nil && lng != nil {
		hz.lat, hz.lng = *lat, *lng
	} else {
		hz.enabled = false
	}
	return hz
}

// insideZone báo true nếu (lat,lng) nằm trong bán kính vùng nhà — điểm này sẽ bị cắt khỏi mọi
// dữ liệu trả cho người khác.
func (hz homeZone) insideZone(lat, lng float64) bool {
	if !hz.enabled {
		return false
	}
	return haversineKm(hz.lat, hz.lng, lat, lng)*1000 <= float64(hz.radiusM)
}

type latlng struct{ Lat, Lng float64 }

// filterAndDownsample cắt điểm trong vùng nhà (nếu áp dụng) rồi lấy mẫu đều để còn tối đa
// maxPoints điểm — đủ dùng cho polyline rút gọn (route_preview/z6/z10), không phải thuật toán
// simplification hình học thật (Douglas-Peucker) vì ngoài phạm vi MVP.
func filterAndDownsample(points []latlng, hz homeZone, maxPoints int) []latlng {
	kept := make([]latlng, 0, len(points))
	for _, p := range points {
		if hz.insideZone(p.Lat, p.Lng) {
			continue
		}
		kept = append(kept, p)
	}
	if len(kept) <= maxPoints || maxPoints <= 0 {
		return kept
	}
	stride := float64(len(kept)) / float64(maxPoints)
	out := make([]latlng, 0, maxPoints)
	for i := 0; i < maxPoints; i++ {
		out = append(out, kept[int(float64(i)*stride)])
	}
	return out
}

func latlngToJSON(points []latlng) []interface{} {
	out := make([]interface{}, 0, len(points))
	for _, p := range points {
		out = append(out, []float64{p.Lat, p.Lng})
	}
	return out
}

func loadTripPoints(ctx context.Context, tx pgx.Tx, tripID string) ([]latlng, error) {
	rows, err := tx.Query(ctx, `SELECT lat, lng FROM trip_points WHERE trip_id = $1 ORDER BY seq, idx`, tripID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []latlng
	for rows.Next() {
		var p latlng
		if err := rows.Scan(&p.Lat, &p.Lng); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// recomputeRoutePreview tính lại trips.route_preview (≤200 điểm, đã redact theo home-zone HIỆN
// TẠI của chủ chuyến) — gọi khi FINISH_TRIP và khi UPDATE_SETTINGS đổi home_zone/visibility.
func recomputeRoutePreview(ctx context.Context, tx pgx.Tx, tripID, ownerID string) error {
	points, err := loadTripPoints(ctx, tx, tripID)
	if err != nil {
		return err
	}
	hz := loadHomeZone(ctx, tx, ownerID)
	preview := filterAndDownsample(points, hz, 200)
	previewJSON, _ := json.Marshal(latlngToJSON(preview))
	_, err = tx.Exec(ctx, `UPDATE trips SET route_preview = $2 WHERE id = $1`, tripID, previewJSON)
	return err
}

// reapplyPrivacyRedaction tính lại route_preview của TOÀN BỘ chuyến (friends/public) của user
// theo cài đặt home_zone/visibility MỚI — gọi từ UPDATE_SETTINGS khi 2 giá trị đó đổi.
func reapplyPrivacyRedaction(ctx context.Context, tx pgx.Tx, userID string) error {
	rows, err := tx.Query(ctx, `SELECT id FROM trips WHERE user_id = $1 AND deleted_at IS NULL AND visibility != 'private'`, userID)
	if err != nil {
		return err
	}
	var tripIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		tripIDs = append(tripIDs, id)
	}
	rows.Close()
	for _, id := range tripIDs {
		if err := recomputeRoutePreview(ctx, tx, id, userID); err != nil {
			return err
		}
	}
	return nil
}

// detailedRouteFor tính route chi tiết (z6/z10/z14) từ trip_points TRỰC TIẾP lúc đọc —
// redact := true khi viewer không phải chủ chuyến (áp theo home-zone của CHỦ, không phải viewer).
func detailedRouteFor(ctx context.Context, tx pgx.Tx, tripID, ownerID string, redact bool) map[string]interface{} {
	points, err := loadTripPoints(ctx, tx, tripID)
	if err != nil {
		return map[string]interface{}{"z6": []interface{}{}, "z10": []interface{}{}, "z14": []interface{}{}}
	}
	hz := homeZone{}
	if redact {
		hz = loadHomeZone(ctx, tx, ownerID)
	}
	return map[string]interface{}{
		"z6":  latlngToJSON(filterAndDownsample(points, hz, 50)),
		"z10": latlngToJSON(filterAndDownsample(points, hz, 150)),
		"z14": latlngToJSON(filterAndDownsample(points, hz, 500)),
	}
}
