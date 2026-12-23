// Command stampa_import_catalog nạp danh mục con dấu hộ chiếu (Passport/Stamps catalog)
// cho app Stampa từ file Stampa_Stamps_World.zip (sinh bởi skill STAMPA_Design_Stamp_Professional)
// vào các bảng *_catalog của schema app_stampaapp: regions_catalog, countries_catalog,
// destinations_catalog, vn_regions_catalog, destination_stamp_files.
//
// Zip chỉ chứa manifest.json (dữ liệu + đường dẫn tương đối 16 file SVG mỗi điểm đến) và
// chính các file SVG đó — KHÔNG có hình học biên giới hành chính (polygon) cho
// GET_BOUNDARY_PACK/CLAIM_STAMP, đây là một khoảng trống dữ liệu đã biết, chưa có giải pháp.
//
// manifest.json không có trường "continent" hay "vn_region" — bảng vùng châu lục/mực và
// bảng 6 vùng kinh tế Việt Nam bên dưới được transcribe tay từ README.md của chính zip này
// (bảng "Châu lục | Tiểu vùng" + bảng "Màu mực & biến thể") và từ phân loại 6 vùng kinh tế-xã
// hội chính thức của Tổng cục Thống kê (GSO) cho 63 tỉnh trước sáp nhập 2025 — KHÔNG lấy từ
// nguồn nào khác trong manifest.
//
// Việc này được tách làm 2 bước có chủ đích:
//  1. Luôn chạy: đọc manifest.json, ghi toàn bộ metadata danh mục (bao gồm storage_key dự
//     kiến cho từng file SVG) vào DB app_stampaapp — KHÔNG đụng tới Cloudflare R2.
//  2. Chỉ chạy khi có cờ -upload-svgs -yes: thực sự PUT 59.152 file SVG lên R2 (bucket dùng
//     chung dev/prod của hệ thống) — bước này được cố tình tách riêng và tắt mặc định vì đây
//     là thao tác tốn kém/ảnh hưởng hạ tầng dùng chung ở quy mô lớn, cần xác nhận rõ ràng từ
//     người dùng trước khi chạy thật (xem an toàn trong CLAUDE.md của phiên làm việc).
//
// Cách dùng:
//
//	go run ./cmd/stampa_import_catalog -zip /path/to/Stampa_Stamps_World.zip
//	go run ./cmd/stampa_import_catalog -zip /path/to/Stampa_Stamps_World.zip -upload-svgs -yes
package main

import (
	"archive/zip"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"

	"dev1002-api-center/core-api/internal/config"
	"dev1002-api-center/core-api/internal/cryptoutil"
	"dev1002-api-center/core-api/internal/database"
	"dev1002-api-center/core-api/internal/storage"
)

const appCode = "stampaapp"

type manifestEntry struct {
	Country     string                       `json:"country"`
	Slug        string                       `json:"slug"`
	Name        string                       `json:"name"`
	Native      string                       `json:"native"`
	Region      string                       `json:"region"`
	Group       string                       `json:"group"`
	IsCountry   bool                         `json:"is_country"`
	Recommended string                       `json:"recommended"`
	FrameReason string                       `json:"frame_reason"`
	Icon        string                       `json:"icon"`
	LandmarkVi  string                       `json:"landmark_vi"`
	LandmarkEn  string                       `json:"landmark_en"`
	MicrocopyVi string                       `json:"microcopy_vi"`
	MicrocopyEn string                       `json:"microcopy_en"`
	Files       map[string]map[string]string `json:"files"` // khuôn (C/R/O/G) -> biến thể -> đường dẫn tương đối trong zip
}

// regionDef: transcribe tay từ README.md trong zip, bảng "Màu mực & biến thể" (mực theo
// CHÂU LỤC, một số châu lục có nhiều tiểu vùng dùng CHUNG 1 bộ mực — ví dụ Châu Mỹ/Châu Phi).
type regionDef struct {
	code, continentCode, continentName, name, inkPrimary, inkAlt, inkDark string
}

var regionDefs = []regionDef{
	{"SEA", "ASIA", "Châu Á", "Đông Nam Á", "#1F4D36", "#2B6448", "#7CC49A"},
	{"EA", "ASIA", "Châu Á", "Đông Á", "#9E3B3B", "#3E5B84", "#E8938B"},
	{"NA", "ASIA", "Châu Á", "Bắc Á", "#335870", "#4B5E73", "#93BAD6"},
	{"CA", "ASIA", "Châu Á", "Trung Á", "#1F6A75", "#276B78", "#7CC6D0"},
	{"SA", "ASIA", "Châu Á", "Nam Á", "#B55D2B", "#8F3E3B", "#EDA474"},
	{"WA", "ASIA", "Châu Á", "Tây Á", "#9C5B2D", "#A34832", "#E2AB7C"},
	{"EU", "EUROPE", "Châu Âu", "Châu Âu", "#2E5885", "#4A4E8C", "#8FB1DB"},
	{"AMN", "AMERICAS", "Châu Mỹ", "Bắc Mỹ", "#5E4B8A", "#A35C36", "#B3A6DD"},
	{"AMC", "AMERICAS", "Châu Mỹ", "Trung Mỹ & Caribe", "#5E4B8A", "#A35C36", "#B3A6DD"},
	{"AMS", "AMERICAS", "Châu Mỹ", "Nam Mỹ", "#5E4B8A", "#A35C36", "#B3A6DD"},
	{"AFN", "AFRICA", "Châu Phi", "Bắc Phi", "#8C6B23", "#5F6B2E", "#D9BC74"},
	{"AFW", "AFRICA", "Châu Phi", "Tây Phi", "#8C6B23", "#5F6B2E", "#D9BC74"},
	{"AFC", "AFRICA", "Châu Phi", "Trung Phi", "#8C6B23", "#5F6B2E", "#D9BC74"},
	{"AFE", "AFRICA", "Châu Phi", "Đông Phi", "#8C6B23", "#5F6B2E", "#D9BC74"},
	{"AFS", "AFRICA", "Châu Phi", "Nam Phi", "#8C6B23", "#5F6B2E", "#D9BC74"},
	{"OC", "OCEANIA", "Châu Đại Dương", "Châu Đại Dương", "#1D6B73", "#2D6E5A", "#7FC8CF"},
	{"PO", "POLAR", "Vùng cực", "Vùng cực", "#355C7D", "#5A6F8A", "#A9C6DE"},
}

var vnRegionDefs = []struct{ code, name string }{
	{"RRD", "Đồng bằng sông Hồng"},
	{"NMM", "Trung du và miền núi phía Bắc"},
	{"NCC", "Bắc Trung Bộ và duyên hải miền Trung"},
	{"CH", "Tây Nguyên"},
	{"SE", "Đông Nam Bộ"},
	{"MRD", "Đồng bằng sông Cửu Long"},
}

// vnProvinceRegion: 63 tỉnh (trước sáp nhập 2025, theo đúng ghi chú README) -> 1 trong 6 vùng
// kinh tế-xã hội chính thức GSO. Nguồn: phân loại hành chính phổ biến của GSO, KHÔNG có trong
// manifest.json — transcribe tay, đối chiếu đủ 63 slug với danh sách thực tế trong manifest.
var vnProvinceRegion = map[string]string{
	"ha-noi": "RRD", "hai-phong": "RRD", "vinh-phuc": "RRD", "bac-ninh": "RRD",
	"hai-duong": "RRD", "hung-yen": "RRD", "thai-binh": "RRD", "ha-nam": "RRD",
	"nam-dinh": "RRD", "ninh-binh": "RRD", "quang-ninh": "RRD",

	"ha-giang": "NMM", "cao-bang": "NMM", "bac-kan": "NMM", "tuyen-quang": "NMM",
	"lao-cai": "NMM", "yen-bai": "NMM", "thai-nguyen": "NMM", "lang-son": "NMM",
	"bac-giang": "NMM", "phu-tho": "NMM", "dien-bien": "NMM", "lai-chau": "NMM",
	"son-la": "NMM", "hoa-binh": "NMM",

	"thanh-hoa": "NCC", "nghe-an": "NCC", "ha-tinh": "NCC", "quang-binh": "NCC",
	"quang-tri": "NCC", "thua-thien-hue": "NCC", "da-nang": "NCC", "quang-nam": "NCC",
	"quang-ngai": "NCC", "binh-dinh": "NCC", "phu-yen": "NCC", "khanh-hoa": "NCC",
	"ninh-thuan": "NCC", "binh-thuan": "NCC",

	"kon-tum": "CH", "gia-lai": "CH", "dak-lak": "CH", "dak-nong": "CH", "lam-dong": "CH",

	"ho-chi-minh": "SE", "binh-phuoc": "SE", "tay-ninh": "SE", "binh-duong": "SE",
	"dong-nai": "SE", "ba-ria-vung-tau": "SE",

	"long-an": "MRD", "tien-giang": "MRD", "ben-tre": "MRD", "tra-vinh": "MRD",
	"vinh-long": "MRD", "dong-thap": "MRD", "an-giang": "MRD", "kien-giang": "MRD",
	"can-tho": "MRD", "hau-giang": "MRD", "soc-trang": "MRD", "bac-lieu": "MRD",
	"ca-mau": "MRD",
}

var validFrameLetters = map[string]bool{"C": true, "R": true, "O": true, "G": true}
var validVariants = map[string]bool{"primary": true, "alt": true, "dark": true, "unvisited": true}

func main() {
	zipPath := flag.String("zip", "/Users/mac/UTEST/AgentSolved/Stampa_Stamps/Stampa_Stamps_World.zip", "Đường dẫn file Stampa_Stamps_World.zip")
	uploadSVGs := flag.Bool("upload-svgs", false, "Thực sự upload 59.152 file SVG lên Cloudflare R2 (mặc định: chỉ ghi metadata DB, KHÔNG upload)")
	confirm := flag.Bool("yes", false, "Xác nhận upload thật lên R2 — bắt buộc đi kèm -upload-svgs")
	flag.Parse()

	if *uploadSVGs && !*confirm {
		log.Fatal("cần thêm -yes để xác nhận upload 59.152 file lên R2 (bucket dùng chung, tốn chi phí/khối lượng) — chỉ chạy sau khi đã xác nhận rõ ràng với người dùng")
	}

	zr, err := zip.OpenReader(*zipPath)
	if err != nil {
		log.Fatalf("mở zip %q: %v", *zipPath, err)
	}
	defer zr.Close()

	entries, err := readManifest(&zr.Reader)
	if err != nil {
		log.Fatalf("đọc manifest.json: %v", err)
	}
	log.Printf("manifest.json: %d điểm đến (quốc gia + tỉnh/bang)", len(entries))

	if err := validateEntries(entries); err != nil {
		log.Fatalf("manifest không hợp lệ: %v", err)
	}

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	ctx := context.Background()
	db, err := database.Connect(ctx, cfg.DatabaseURL())
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer db.Close()

	schema := database.SchemaName(appCode)

	var totalFiles int
	err = db.WithAppSchema(ctx, schema, func(tx pgx.Tx) error {
		n, err := importCatalog(ctx, tx, entries)
		totalFiles = n
		return err
	})
	if err != nil {
		log.Fatalf("import catalog vào DB: %v", err)
	}
	log.Printf("đã ghi xong metadata: %d regions, %d vn_regions, %d countries, %d destinations, %d dòng destination_stamp_files",
		len(regionDefs), len(vnRegionDefs), countDistinctCountries(entries), len(entries), totalFiles)

	if !*uploadSVGs {
		log.Printf("BỎ QUA upload SVG lên R2 (sẽ là %d file PUT request vào bucket dùng chung dev/prod) — chạy lại với -upload-svgs -yes để thực sự upload, SAU KHI đã được người dùng xác nhận", totalFiles)
		return
	}

	enc, err := cryptoutil.NewEncryptor(cfg.SecretEncryptionKey)
	if err != nil {
		log.Fatalf("encryptor: %v", err)
	}
	store := storage.NewStore(db, enc)
	set, err := store.Load(ctx)
	if err != nil {
		log.Fatalf("load storage settings (R2): %v", err)
	}
	if err := storage.EnsureAppFolder(ctx, set, appCode); err != nil {
		log.Fatalf("ensure app folder trên R2: %v", err)
	}
	uploaded, err := uploadAllSVGs(ctx, &zr.Reader, set, entries)
	if err != nil {
		log.Fatalf("upload svgs lên R2 (đã upload %d file trước khi lỗi): %v", uploaded, err)
	}
	log.Printf("đã upload xong %d file SVG lên R2 (bucket %s)", uploaded, set.Bucket)
}

func readManifest(zr *zip.Reader) ([]manifestEntry, error) {
	f, err := zr.Open("manifest.json")
	if err != nil {
		return nil, fmt.Errorf("không tìm thấy manifest.json trong zip: %w", err)
	}
	defer f.Close()
	raw, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	var entries []manifestEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, err
	}
	return entries, nil
}

func validateEntries(entries []manifestEntry) error {
	regionSet := map[string]bool{}
	for _, r := range regionDefs {
		regionSet[r.code] = true
	}
	for _, e := range entries {
		if !regionSet[e.Region] {
			return fmt.Errorf("điểm đến %q (country=%s) có region %q không nằm trong regionDefs — cần bổ sung bảng mực/châu lục cho mã vùng này", e.Slug, e.Country, e.Region)
		}
		if !validFrameLetters[e.Recommended] {
			return fmt.Errorf("điểm đến %q có recommended frame %q không hợp lệ (chỉ nhận C/R/O/G)", e.Slug, e.Recommended)
		}
		for frame, variants := range e.Files {
			if !validFrameLetters[frame] {
				return fmt.Errorf("điểm đến %q có khuôn %q không hợp lệ trong files", e.Slug, frame)
			}
			for variant := range variants {
				if !validVariants[variant] {
					return fmt.Errorf("điểm đến %q khuôn %q có biến thể %q không hợp lệ", e.Slug, frame, variant)
				}
			}
		}
	}
	return nil
}

func countDistinctCountries(entries []manifestEntry) int {
	set := map[string]bool{}
	for _, e := range entries {
		set[e.Country] = true
	}
	return len(set)
}

// importCatalog ghi toàn bộ metadata danh mục vào DB trong 1 transaction (tx của
// db.WithAppSchema) — có thể chạy lại nhiều lần an toàn (upsert cho regions/countries/
// destinations, xoá-rồi-nạp-lại cho destination_stamp_files vì bảng này hoàn toàn suy ra được
// từ manifest, không bị tham chiếu ngược bởi dữ liệu người dùng).
func importCatalog(ctx context.Context, tx pgx.Tx, entries []manifestEntry) (int, error) {
	for _, r := range regionDefs {
		_, err := tx.Exec(ctx, `
			INSERT INTO regions_catalog (code, continent_code, continent_name, name, map_color, ink_primary, ink_alt, ink_dark)
			VALUES ($1,$2,$3,$4,$5,$5,$6,$7)
			ON CONFLICT (code) DO UPDATE SET continent_code=$2, continent_name=$3, name=$4, map_color=$5, ink_primary=$5, ink_alt=$6, ink_dark=$7`,
			r.code, r.continentCode, r.continentName, r.name, r.inkPrimary, r.inkAlt, r.inkDark)
		if err != nil {
			return 0, fmt.Errorf("insert regions_catalog %s: %w", r.code, err)
		}
	}

	for _, vr := range vnRegionDefs {
		_, err := tx.Exec(ctx, `
			INSERT INTO vn_regions_catalog (code, name, map_color) VALUES ($1,$2,NULL)
			ON CONFLICT (code) DO UPDATE SET name=$2`, vr.code, vr.name)
		if err != nil {
			return 0, fmt.Errorf("insert vn_regions_catalog %s: %w", vr.code, err)
		}
	}

	type countryAgg struct {
		name, native, icon, landmarkVi, landmarkEn, microVi, microEn, recommended string
		regionCount                                                               map[string]int
		destCount                                                                 int
	}
	countries := map[string]*countryAgg{}
	var countryOrder []string
	for _, e := range entries {
		ca, ok := countries[e.Country]
		if !ok {
			ca = &countryAgg{regionCount: map[string]int{}}
			countries[e.Country] = ca
			countryOrder = append(countryOrder, e.Country)
		}
		ca.regionCount[e.Region]++
		if e.IsCountry {
			ca.name, ca.native, ca.icon = e.Name, e.Native, e.Icon
			ca.landmarkVi, ca.landmarkEn = e.LandmarkVi, e.LandmarkEn
			ca.microVi, ca.microEn = e.MicrocopyVi, e.MicrocopyEn
			ca.recommended = e.Recommended
		} else {
			ca.destCount++
		}
	}
	sort.Strings(countryOrder)
	for _, iso := range countryOrder {
		ca := countries[iso]
		dominantRegion, bestCount := "", -1
		for code, n := range ca.regionCount {
			if n > bestCount {
				dominantRegion, bestCount = code, n
			}
		}
		if ca.recommended == "" {
			ca.recommended = "C"
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO countries_catalog (iso, name, native, region_code, slug, icon, landmark_vi, landmark_en, microcopy_vi, microcopy_en, recommended_frame, destinations_count, has_extreme_points)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,false)
			ON CONFLICT (iso) DO UPDATE SET name=$2, native=$3, region_code=$4, slug=$5, icon=$6, landmark_vi=$7, landmark_en=$8, microcopy_vi=$9, microcopy_en=$10, recommended_frame=$11, destinations_count=$12`,
			iso, ca.name, nullIfEmpty(ca.native), dominantRegion, strings.ToLower(iso)+"-country", nullIfEmpty(ca.icon),
			nullIfEmpty(ca.landmarkVi), nullIfEmpty(ca.landmarkEn), nullIfEmpty(ca.microVi), nullIfEmpty(ca.microEn),
			ca.recommended, ca.destCount)
		if err != nil {
			return 0, fmt.Errorf("insert countries_catalog %s: %w", iso, err)
		}
	}

	for _, e := range entries {
		var vnRegion interface{}
		if e.Country == "VN" && !e.IsCountry {
			if code, ok := vnProvinceRegion[e.Slug]; ok {
				vnRegion = code
			}
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO destinations_catalog (slug, country, region_code, name, native, vn_region, is_country, recommended_frame, frame_reason, icon, landmark_vi, landmark_en, microcopy_vi, microcopy_en)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
			ON CONFLICT (country, slug) DO UPDATE SET region_code=$3, name=$4, native=$5, vn_region=$6, is_country=$7, recommended_frame=$8, frame_reason=$9, icon=$10, landmark_vi=$11, landmark_en=$12, microcopy_vi=$13, microcopy_en=$14`,
			e.Slug, e.Country, e.Region, e.Name, nullIfEmpty(e.Native), vnRegion, e.IsCountry, e.Recommended, nullIfEmpty(e.FrameReason),
			nullIfEmpty(e.Icon), nullIfEmpty(e.LandmarkVi), nullIfEmpty(e.LandmarkEn), nullIfEmpty(e.MicrocopyVi), nullIfEmpty(e.MicrocopyEn))
		if err != nil {
			return 0, fmt.Errorf("insert destinations_catalog %s: %w", e.Slug, err)
		}
	}

	if _, err := tx.Exec(ctx, `DELETE FROM destination_stamp_files`); err != nil {
		return 0, fmt.Errorf("xoá destination_stamp_files cũ: %w", err)
	}
	rowsSrc := make([][]interface{}, 0, len(entries)*16)
	for _, e := range entries {
		frames := make([]string, 0, len(e.Files))
		for frame := range e.Files {
			frames = append(frames, frame)
		}
		sort.Strings(frames)
		for _, frame := range frames {
			variants := make([]string, 0, len(e.Files[frame]))
			for v := range e.Files[frame] {
				variants = append(variants, v)
			}
			sort.Strings(variants)
			for _, variant := range variants {
				relPath := e.Files[frame][variant]
				storageKey := storage.AppFolderPrefix(appCode) + "badges/" + relPath
				rowsSrc = append(rowsSrc, []interface{}{e.Country, e.Slug, frame, variant, storageKey})
			}
		}
	}
	n, err := tx.CopyFrom(ctx,
		pgx.Identifier{"destination_stamp_files"},
		[]string{"country", "destination_slug", "frame", "variant", "storage_key"},
		pgx.CopyFromRows(rowsSrc))
	if err != nil {
		return 0, fmt.Errorf("copy destination_stamp_files: %w", err)
	}

	if err := seedVNExtremePoints(ctx, tx); err != nil {
		return 0, fmt.Errorf("seed extreme_points: %w", err)
	}

	catalogVersion := time.Now().UTC().Format("20060102150405")
	meta, _ := json.Marshal(map[string]interface{}{
		"catalog_version":    catalogVersion,
		"total_countries":    len(countryOrder),
		"total_destinations": len(entries),
		"total_svg_files":    n,
		"imported_at":        time.Now().UTC().Format(time.RFC3339),
	})
	if _, err := tx.Exec(ctx, `
		INSERT INTO app_configs (key, value, updated_at) VALUES ('catalog_meta', $1, NOW())
		ON CONFLICT (key) DO UPDATE SET value = $1, updated_at = NOW()`, meta); err != nil {
		return 0, fmt.Errorf("update app_configs catalog_meta: %w", err)
	}

	return int(n), nil
}

// seedVNExtremePoints nạp 4 điểm cực Bắc/Nam/Đông/Tây của Việt Nam — đây là kiến thức địa lý
// công khai, phổ biến, KHÔNG lấy từ Stampa_Stamps_World.zip (zip đó không có toạ độ) — nguồn
// khác hẳn dữ liệu còn lại của hàm importCatalog, ghi rõ ở đây để không nhầm là dữ liệu từ manifest.
func seedVNExtremePoints(ctx context.Context, tx pgx.Tx) error {
	points := []struct {
		code, name, provinceSlug string
		lat, lng                 float64
	}{
		{"north", "Lũng Cú (cực Bắc)", "ha-giang", 23.3927, 105.3189},
		{"south", "Mũi Cà Mau (cực Nam)", "ca-mau", 8.6100, 104.7170},
		{"east", "Mũi Đôi (cực Đông)", "khanh-hoa", 12.6525, 109.4281},
		{"west", "A Pa Chải (cực Tây)", "dien-bien", 22.4319, 102.1522},
	}
	for _, p := range points {
		_, err := tx.Exec(ctx, `
			INSERT INTO extreme_points (country, code, name, province_slug, lat, lng) VALUES ('VN',$1,$2,$3,$4,$5)
			ON CONFLICT (country, code) DO UPDATE SET name=$2, province_slug=$3, lat=$4, lng=$5`,
			p.code, p.name, p.provinceSlug, p.lat, p.lng)
		if err != nil {
			return err
		}
	}
	return nil
}

func nullIfEmpty(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}

// uploadAllSVGs đọc từng file SVG trực tiếp từ zip (không giải nén ra đĩa) rồi PUT lên R2 theo
// đúng storage_key đã tính ở importCatalog (AppFolderPrefix + "badges/" + đường dẫn tương đối
// gốc trong manifest) — giữ nguyên cấu trúc thư mục gốc để dễ đối chiếu ngược.
//
// PUT qua 1 worker pool cố định (uploadWorkerCount goroutine) thay vì tuần tự từng file — tuần
// tự từng request round-trip tới R2 từng mất ~1-2s/file, với 59k file sẽ mất nhiều giờ (đã thực
// đo: ~57 phút mới xong 6.042 file); 32 worker song song đưa thời gian tổng xuống còn vài chục
// phút. Mở+đọc từng *zip.File vẫn an toàn gọi đồng thời vì mỗi Open() trả về 1 io.ReadCloser độc
// lập — chỉ map "files" (chỉ đọc sau khi dựng xong, trước khi worker chạy) được chia sẻ, không
// có race.
const uploadWorkerCount = 32

func uploadAllSVGs(ctx context.Context, zr *zip.Reader, set *storage.Settings, entries []manifestEntry) (int, error) {
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[f.Name] = f
	}

	type job struct{ relPath string }
	jobs := make(chan job, uploadWorkerCount*2)
	var uploaded int64
	var firstErr error
	var errMu sync.Mutex
	setErr := func(err error) {
		errMu.Lock()
		if firstErr == nil {
			firstErr = err
		}
		errMu.Unlock()
	}

	var wg sync.WaitGroup
	for w := 0; w < uploadWorkerCount; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				zf, ok := files[j.relPath]
				if !ok {
					setErr(fmt.Errorf("thiếu file %q trong zip (manifest tham chiếu nhưng không có trong zip)", j.relPath))
					continue
				}
				rc, err := zf.Open()
				if err != nil {
					setErr(fmt.Errorf("mở %q trong zip: %w", j.relPath, err))
					continue
				}
				data, err := io.ReadAll(rc)
				rc.Close()
				if err != nil {
					setErr(fmt.Errorf("đọc %q trong zip: %w", j.relPath, err))
					continue
				}
				storageKey := storage.AppFolderPrefix(appCode) + "badges/" + j.relPath
				if err := storage.PutObject(ctx, set, storageKey, data); err != nil {
					setErr(fmt.Errorf("put object %q: %w", storageKey, err))
					continue
				}
				n := atomic.AddInt64(&uploaded, 1)
				if n%2000 == 0 {
					log.Printf("đã upload %d file...", n)
				}
			}
		}()
	}

	for _, e := range entries {
		frames := make([]string, 0, len(e.Files))
		for frame := range e.Files {
			frames = append(frames, frame)
		}
		sort.Strings(frames)
		for _, frame := range frames {
			variants := make([]string, 0, len(e.Files[frame]))
			for v := range e.Files[frame] {
				variants = append(variants, v)
			}
			sort.Strings(variants)
			for _, variant := range variants {
				jobs <- job{relPath: e.Files[frame][variant]}
			}
		}
	}
	close(jobs)
	wg.Wait()

	return int(uploaded), firstErr
}
