package stampaapp

import "testing"

// TestHomeZoneInsideZone bao các ca biên quan trọng nhất của quy tắc "chỉ chủ chuyến mới thấy
// GPS thật quanh nhà" — insideZone sai sẽ làm lộ vị trí nhà hoặc xoá nhầm điểm hợp lệ.
func TestHomeZoneInsideZone(t *testing.T) {
	hz := homeZone{enabled: true, lat: 21.0278, lng: 105.8342, radiusM: 1000}

	if !hz.insideZone(21.0278, 105.8342) {
		t.Fatalf("điểm trùng tâm vùng nhà phải được coi là BÊN TRONG")
	}
	// ~5.5km về phía nam -> chắc chắn ngoài bán kính 1000m.
	if hz.insideZone(21.0, 105.8342) {
		t.Fatalf("điểm cách tâm ~5.5km phải được coi là BÊN NGOÀI vùng nhà bán kính 1000m")
	}
	if hz.insideZone(1, 1) {
		t.Fatalf("điểm rất xa (lat=1,lng=1) phải BÊN NGOÀI vùng nhà")
	}

	disabled := homeZone{enabled: false, lat: 21.0278, lng: 105.8342, radiusM: 1000}
	if disabled.insideZone(21.0278, 105.8342) {
		t.Fatalf("home_zone_enabled=false thì insideZone phải luôn false dù toạ độ trùng tâm")
	}
}

// TestFilterAndDownsampleRedactsHomeZone: điểm trong vùng nhà phải bị CẮT HOÀN TOÀN khỏi kết quả
// trả cho người xem không phải chủ (route_preview/GET_TRIP_DETAIL không-chủ) — đây là quy tắc
// riêng tư cốt lõi, lộ 1 điểm trong vùng nhà là lộ vị trí nhà thật.
func TestFilterAndDownsampleRedactsHomeZone(t *testing.T) {
	hz := homeZone{enabled: true, lat: 21.0278, lng: 105.8342, radiusM: 1000}
	points := []latlng{
		{Lat: 21.0278, Lng: 105.8342}, // trong vùng nhà -> phải bị cắt
		{Lat: 20.25, Lng: 105.97},     // xa vùng nhà -> giữ lại
		{Lat: 10.7769, Lng: 106.7009}, // xa vùng nhà -> giữ lại
	}
	got := filterAndDownsample(points, hz, 10)
	if len(got) != 2 {
		t.Fatalf("filterAndDownsample phải cắt đúng 1 điểm trong vùng nhà, còn lại 2, got %d điểm: %+v", len(got), got)
	}
	for _, p := range got {
		if hz.insideZone(p.Lat, p.Lng) {
			t.Fatalf("kết quả filterAndDownsample không được chứa điểm nào trong vùng nhà, nhưng có %+v", p)
		}
	}
}

// TestFilterAndDownsampleCapsMaxPoints: route_preview giới hạn <=200 điểm, z6/z10/z14 giới hạn
// 50/150/500 — downsample phải tôn trọng đúng maxPoints để tránh payload phình to.
func TestFilterAndDownsampleCapsMaxPoints(t *testing.T) {
	points := make([]latlng, 1000)
	for i := range points {
		points[i] = latlng{Lat: float64(i) * 0.001, Lng: float64(i) * 0.001}
	}
	got := filterAndDownsample(points, homeZone{}, 50)
	if len(got) != 50 {
		t.Fatalf("filterAndDownsample(1000 điểm, max=50) phải trả đúng 50 điểm, got %d", len(got))
	}
}

func TestFilterAndDownsampleNoMaxMeansNoCap(t *testing.T) {
	points := make([]latlng, 10)
	got := filterAndDownsample(points, homeZone{}, 0)
	if len(got) != 10 {
		t.Fatalf("maxPoints<=0 nghĩa là không giới hạn, phải trả đủ 10 điểm, got %d", len(got))
	}
}
