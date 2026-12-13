package stampaapp

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v2"

	"dev1002-api-center/core-api/internal/storage"
)

func generateRandomHex(nBytes int) (string, error) {
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// haversineKm trả khoảng cách km giữa 2 toạ độ WGS84 (dùng cho CLAIM_STAMP anti-spoof,
// GET_EXTREME_POINTS bán kính 300m, CREATE_CHECKIN khoảng cách tới place_id...).
func haversineKm(lat1, lng1, lat2, lng2 float64) float64 {
	const earthRadiusKm = 6371.0
	dLat := (lat2 - lat1) * math.Pi / 180
	dLng := (lng2 - lng1) * math.Pi / 180
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*math.Pi/180)*math.Cos(lat2*math.Pi/180)*math.Sin(dLng/2)*math.Sin(dLng/2)
	c := 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
	return earthRadiusKm * c
}

// queryIntDefault đọc 1 query param số nguyên, trả về mặc định nếu thiếu/không hợp lệ.
func queryIntDefault(c *fiber.Ctx, key string, def, min, max int) int {
	raw := c.Query(key)
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

// cursorID/cursorTime: phân trang kiểu cursor dùng id tăng dần hoặc created_at giảm dần,
// theo đúng quy ước "con trỏ cursor/next_cursor (null = hết dữ liệu)" của order doc.
func parseCursorTime(c *fiber.Ctx) *time.Time {
	raw := c.Query("cursor")
	if raw == "" {
		return nil
	}
	ms, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return nil
	}
	t := time.UnixMilli(ms)
	return &t
}

func cursorFromTime(t time.Time) string {
	return strconv.FormatInt(t.UnixMilli(), 10)
}

func isValidISO2(s string) bool {
	return len(s) == 2 && isoCountryRe.MatchString(upperASCII(s))
}

func upperASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'a' && c <= 'z' {
			b[i] = c - 32
		}
	}
	return string(b)
}

func jsonRawToAny(raw []byte) interface{} {
	var v interface{}
	if err := json.Unmarshal(raw, &v); err != nil {
		return []interface{}{}
	}
	return v
}

func jsonMarshalAny(v interface{}) ([]byte, error) {
	return json.Marshal(v)
}

// storageSignGet/storageSignPut bọc internal/storage.Presign*Object cho key đã có prefix
// storage.AppFolderPrefix(appCode) — dùng bởi REQUEST_MEDIA_UPLOAD, GET_DATA_EXPORT_STATUS...
func storageSignGet(c *fiber.Ctx, set *storage.Settings, key string) (string, error) {
	return storage.PresignGetObject(c.Context(), set, key, 1*time.Hour)
}

func storageSignPut(c *fiber.Ctx, set *storage.Settings, key, contentType string, expiresIn time.Duration) (string, error) {
	return storage.PresignPutObject(c.Context(), set, key, contentType, expiresIn)
}

func mediaStorageKey(ownerUserID, mediaID, suffix string) string {
	return storage.AppFolderPrefix(appCode) + "/media/" + ownerUserID + "/" + mediaID + suffix
}

func localeFrom(c *fiber.Ctx, body map[string]interface{}) string {
	if l := stringField(body, "locale"); l == "vi" || l == "en" {
		return l
	}
	al := c.Get("Accept-Language")
	if len(al) >= 2 && al[:2] == "en" {
		return "en"
	}
	return "vi"
}
