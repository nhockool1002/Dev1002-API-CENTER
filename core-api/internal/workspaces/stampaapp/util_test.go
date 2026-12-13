package stampaapp

import (
	"testing"
)

// TestHaversineKmKnownDistance: khoảng cách Hà Nội - TP.HCM theo đường chim bay là ~1140km
// (dùng cho CLAIM_STAMP chống giả mạo tốc độ và GET_EXTREME_POINTS bán kính 300m).
func TestHaversineKmKnownDistance(t *testing.T) {
	hanoi := [2]float64{21.0278, 105.8342}
	hcmc := [2]float64{10.7769, 106.7009}
	got := haversineKm(hanoi[0], hanoi[1], hcmc[0], hcmc[1])
	if got < 1130 || got > 1160 {
		t.Fatalf("haversineKm(Ha Noi, HCMC) = %.1f km, want ~1140 km", got)
	}
}

func TestHaversineKmSamePoint(t *testing.T) {
	if got := haversineKm(21.0278, 105.8342, 21.0278, 105.8342); got != 0 {
		t.Fatalf("haversineKm(cùng 1 điểm) = %v, want 0", got)
	}
}

func TestUpperLowerASCII(t *testing.T) {
	if got := upperASCII("vn"); got != "VN" {
		t.Fatalf("upperASCII(vn) = %q, want VN", got)
	}
	if got := lowerASCII("VN"); got != "vn" {
		t.Fatalf("lowerASCII(VN) = %q, want vn", got)
	}
}

func TestMinMaxInt(t *testing.T) {
	if minInt(3, 5) != 3 || minInt(5, 3) != 3 {
		t.Fatalf("minInt sai")
	}
	if maxInt(3, 5) != 5 || maxInt(5, 3) != 5 {
		t.Fatalf("maxInt sai")
	}
}

// TestItoaInt bao các trường hợp 0/âm/dương dùng ở GET_PASSPORT_SUMMARY.headline.label
// (vd "1/63") — tự viết thay vì strconv để tránh phụ thuộc thêm, nên cần test kỹ biên.
func TestItoaInt(t *testing.T) {
	cases := map[int]string{0: "0", 5: "5", -5: "-5", 63: "63", -63: "-63"}
	for in, want := range cases {
		if got := itoaInt(in); got != want {
			t.Fatalf("itoaInt(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestWishlistDestinationTargetID(t *testing.T) {
	// Lý do tồn tại hàm này: destination_slug KHÔNG duy nhất toàn cục (vd "central" trùng ở
	// nhiều quốc gia) — wishlist.target_id phải ghép thêm country để không đụng PK.
	a := wishlistDestinationTargetID("SG", "central")
	b := wishlistDestinationTargetID("GH", "central")
	if a == b {
		t.Fatalf("wishlistDestinationTargetID phải phân biệt theo country: %q == %q", a, b)
	}
	if a != "SG:central" {
		t.Fatalf("wishlistDestinationTargetID(SG, central) = %q, want SG:central", a)
	}
}

func TestIsValidISO2(t *testing.T) {
	if !isValidISO2("VN") || !isValidISO2("vn") {
		t.Fatalf("isValidISO2 phải chấp nhận mã 2 ký tự hợp lệ")
	}
	if isValidISO2("ARC") || isValidISO2("V") || isValidISO2("") {
		t.Fatalf("isValidISO2 phải từ chối mã không đúng 2 ký tự (vd ARC - mã giả Vùng Bắc Cực dài 3 ký tự)")
	}
}
