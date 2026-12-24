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
	"math"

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

func latlngSegmentsToJSON(segments [][]latlng) []interface{} {
	out := make([]interface{}, 0, len(segments))
	for _, seg := range segments {
		out = append(out, latlngToJSON(seg))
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

type pointPause struct {
	latlng
	paused bool
}

func loadTripPointsWithPause(ctx context.Context, tx pgx.Tx, tripID string) ([]pointPause, error) {
	rows, err := tx.Query(ctx, `SELECT lat, lng, is_paused_segment FROM trip_points WHERE trip_id = $1 ORDER BY seq, idx`, tripID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []pointPause
	for rows.Next() {
		var p pointPause
		if err := rows.Scan(&p.Lat, &p.Lng, &p.paused); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// perpendicularDistanceM khoảng cách (mét) từ điểm p tới đoạn thẳng a-b, xấp xỉ phẳng (đủ
// chính xác cho 1 chuyến đi, không cần địa tâm thật) — dùng cho douglasPeucker.
func perpendicularDistanceM(p, a, b latlng) float64 {
	const earthR = 6371000.0
	lat0 := a.Lat * math.Pi / 180
	toXY := func(q latlng) (float64, float64) {
		x := (q.Lng - a.Lng) * math.Pi / 180 * earthR * math.Cos(lat0)
		y := (q.Lat - a.Lat) * math.Pi / 180 * earthR
		return x, y
	}
	ax, ay := toXY(a)
	bx, by := toXY(b)
	px, py := toXY(p)
	dx, dy := bx-ax, by-ay
	if dx == 0 && dy == 0 {
		return math.Hypot(px-ax, py-ay)
	}
	t := ((px-ax)*dx + (py-ay)*dy) / (dx*dx + dy*dy)
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	cx, cy := ax+t*dx, ay+t*dy
	return math.Hypot(px-cx, py-cy)
}

// douglasPeucker giản lược polyline giữ sai số tối đa epsilonM so với đường gốc, LUÔN giữ điểm
// đầu/cuối — thay cho lấy mẫu đều (issue stamppaapp#8 mục 5: lấy mẫu đều cũ cắt ngang đường/đèo
// dốc khi chuyến dài, vì khoảng cách giữa 2 điểm giữ lại không đổi theo địa hình thật).
func douglasPeucker(points []latlng, epsilonM float64) []latlng {
	if len(points) < 3 {
		return points
	}
	first, last := points[0], points[len(points)-1]
	maxDist := 0.0
	maxIdx := 0
	for i := 1; i < len(points)-1; i++ {
		d := perpendicularDistanceM(points[i], first, last)
		if d > maxDist {
			maxDist = d
			maxIdx = i
		}
	}
	if maxDist <= epsilonM {
		return []latlng{first, last}
	}
	left := douglasPeucker(points[:maxIdx+1], epsilonM)
	right := douglasPeucker(points[maxIdx:], epsilonM)
	return append(left[:len(left)-1], right...)
}

// simplifyCapped chạy douglasPeucker rồi, nếu vẫn còn quá maxPoints (trường hợp hiếm với tuyến
// rất ngoằn ngoèo), lấy mẫu đều thêm 1 lượt trên kết quả đã giản lược — vẫn giữ điểm đầu/cuối.
func simplifyCapped(points []latlng, epsilonM float64, maxPoints int) []latlng {
	out := douglasPeucker(points, epsilonM)
	if maxPoints <= 0 || len(out) <= maxPoints {
		return out
	}
	stride := float64(len(out)-1) / float64(maxPoints-1)
	capped := make([]latlng, 0, maxPoints)
	for i := 0; i < maxPoints-1; i++ {
		capped = append(capped, out[int(float64(i)*stride)])
	}
	capped = append(capped, out[len(out)-1])
	return capped
}

// buildRouteSegments tách polyline thành nhiều đoạn LIÊN TỤC, ngắt đoạn tại điểm bị cắt do vùng
// nhà (home-zone redaction) hoặc tạm dừng (is_paused_segment) — để app không tự nối thẳng 2 đầu
// 1 khoảng trống không phải đường đi thật (issue stamppaapp#8 mục 5, trường mới route.segments,
// giữ z6/z10/z14 như cũ).
func buildRouteSegments(points []pointPause, hz homeZone, epsilonM float64) [][]latlng {
	var segments [][]latlng
	var current []latlng
	flush := func() {
		if len(current) > 0 {
			segments = append(segments, simplifyCapped(current, epsilonM, 2000))
		}
		current = nil
	}
	for _, p := range points {
		if p.paused || hz.insideZone(p.Lat, p.Lng) {
			flush()
			continue
		}
		current = append(current, p.latlng)
	}
	flush()
	return segments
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
// z14EpsilonM/z14MaxPoints: sai số Douglas-Peucker và trần điểm cho mức zoom chi tiết nhất
// (issue stamppaapp#8 mục 5) — z6/z10 vẫn lấy mẫu đều như cũ vì ở mức xem tổng quan, cắt ngang
// địa hình không đáng kể và vấn đề issue nêu chỉ xảy ra ở z14.
const (
	z14EpsilonM  = 10.0
	z14MaxPoints = 5000
)

func detailedRouteFor(ctx context.Context, tx pgx.Tx, tripID, ownerID string, redact bool) map[string]interface{} {
	pointsWP, err := loadTripPointsWithPause(ctx, tx, tripID)
	if err != nil {
		return map[string]interface{}{"z6": []interface{}{}, "z10": []interface{}{}, "z14": []interface{}{}, "segments": []interface{}{}}
	}
	points := make([]latlng, len(pointsWP))
	for i, p := range pointsWP {
		points[i] = p.latlng
	}
	hz := homeZone{}
	if redact {
		hz = loadHomeZone(ctx, tx, ownerID)
	}
	// z14: giản lược theo Douglas-Peucker (giữ hình dạng tuyến thật, không cắt ngang đèo dốc)
	// thay vì lấy mẫu đều — lấy mẫu đều cũ còn có thể làm rớt điểm cuối, DP luôn giữ điểm đầu/cuối.
	z14Points := simplifyCapped(filterAndDownsample(points, hz, 0), z14EpsilonM, z14MaxPoints)
	return map[string]interface{}{
		"z6":  latlngToJSON(filterAndDownsample(points, hz, 50)),
		"z10": latlngToJSON(filterAndDownsample(points, hz, 150)),
		"z14": latlngToJSON(z14Points),
		// segments: tuyến TÁCH THÀNH NHIỀU ĐOẠN tại chỗ bị cắt do vùng nhà/tạm dừng — field MỚI,
		// z6/z10/z14 ở trên giữ nguyên dạng mảng phẳng như cũ cho client cũ không vỡ.
		"segments": latlngSegmentsToJSON(buildRouteSegments(pointsWP, hz, z14EpsilonM)),
	}
}
