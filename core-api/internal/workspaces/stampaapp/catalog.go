// catalog.go — Nhóm "Cấu hình & Danh mục địa lý" (API #23-#26): GET_REGIONS_CATALOG,
// GET_DESTINATIONS, GET_BOUNDARY_PACK, GET_PLACE_TYPES. Dữ liệu được nạp 1 lần bởi
// cmd/stampa_import_catalog (đọc Stampa_Stamps_World.zip) — xem catalog_import.go cho script
// đó; các API ở đây chỉ ĐỌC các bảng *_catalog.
package stampaapp

import (
	"context"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
	"dev1002-api-center/core-api/internal/storage"
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_REGIONS_CATALOG", HTTPMethod: "GET", RoutePath: "/catalog/regions",
		Description: "Cây địa lý châu lục -> vùng -> quốc gia, dùng cho bộ lọc & bản đồ choropleth.",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "locale", In: "query", Type: "string", Enum: []string{"vi", "en"}},
			{Name: "version", In: "query", Type: "string"},
		},
		Handler: handleGetRegionsCatalog,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_DESTINATIONS", HTTPMethod: "GET", RoutePath: "/catalog/destinations",
		Description: "Danh sách tỉnh/bang/vùng của 1 quốc gia kèm metadata con dấu.",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "country", In: "query", Type: "string", Required: true},
			{Name: "locale", In: "query", Type: "string", Enum: []string{"vi", "en"}},
			{Name: "version", In: "query", Type: "string"},
		},
		BusinessErrors: []workspaces.BusinessError{{Code: "STAMPA_COUNTRY_UNKNOWN", HTTPStatus: 404, Message: "Không tìm thấy quốc gia này trong danh mục."}},
		Handler:        handleGetDestinations,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_BOUNDARY_PACK", HTTPMethod: "GET", RoutePath: "/catalog/boundaries",
		Description: "Link tải gói ranh giới hành chính đơn giản hoá để app tự phát hiện 'vào tỉnh mới' offline.",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "country", In: "query", Type: "string", Required: true},
			{Name: "version", In: "query", Type: "string"},
		},
		BusinessErrors: []workspaces.BusinessError{{Code: "STAMPA_BOUNDARY_NOT_AVAILABLE", HTTPStatus: 404, Message: "Chưa có gói ranh giới cho quốc gia này."}},
		Handler:        handleGetBoundaryPack,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_PLACE_TYPES", HTTPMethod: "GET", RoutePath: "/catalog/place-types",
		Description: "Danh sách loại địa điểm cho chip chủ đề & nhóm 'Nơi đã đến'.",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{{Name: "locale", In: "query", Type: "string", Enum: []string{"vi", "en"}}},
		Handler:       handleGetPlaceTypes,
	})
}

func handleGetRegionsCatalog(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	locale := localeFrom(c, body)

	catalogVersion := catalogVersionValue(ctx, tx)
	if v := c.Query("version"); v != "" && v == catalogVersion {
		return map[string]interface{}{"catalog_version": catalogVersion, "unchanged": true}, nil
	}

	// Một quốc gia có thể có điểm đến ở nhiều vùng khác nhau (Nga: Bắc Á + khối RU_EU ở
	// Châu Âu; Pháp: Châu Âu + các khối hải ngoại FR_AM/FR_AF/FR_OC; Ai Cập: Bắc Phi +
	// khối EG_SINAI ở Tây Á) — nên cây vùng phải lấy theo destinations_catalog.region_code
	// (DISTINCT theo region+country), KHÔNG lấy theo countries_catalog.region_code (vốn chỉ
	// lưu 1 vùng "chính" cho mỗi quốc gia, dùng để hiển thị ở GET_DESTINATIONS).
	rows, err := tx.Query(ctx, `
		SELECT r.code, r.continent_code, r.continent_name, r.name, r.map_color, r.ink_primary, r.ink_alt, r.ink_dark,
		       c.iso, c.name, c.native, c.destinations_count, c.has_extreme_points
		FROM regions_catalog r
		LEFT JOIN (SELECT DISTINCT region_code, country FROM destinations_catalog) d ON d.region_code = r.code
		LEFT JOIN countries_catalog c ON c.iso = d.country
		ORDER BY r.continent_code, r.code, c.name`)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	type continentAgg struct {
		code, name string
		subregions []map[string]interface{}
	}
	continents := map[string]*continentAgg{}
	var continentOrder []string
	subregionIndex := map[string]map[string]interface{}{}

	for rows.Next() {
		var regionCode, continentCode, continentName, regionName string
		var mapColor, inkPrimary, inkAlt, inkDark *string
		var iso, countryName, countryNative *string
		var destCount *int
		var hasExtreme *bool
		if err := rows.Scan(&regionCode, &continentCode, &continentName, &regionName, &mapColor, &inkPrimary, &inkAlt, &inkDark,
			&iso, &countryName, &countryNative, &destCount, &hasExtreme); err != nil {
			return nil, apperrors.ErrInternal
		}
		ca, ok := continents[continentCode]
		if !ok {
			ca = &continentAgg{code: continentCode, name: continentName}
			continents[continentCode] = ca
			continentOrder = append(continentOrder, continentCode)
		}
		sub, ok := subregionIndex[regionCode]
		if !ok {
			sub = map[string]interface{}{
				"code": regionCode, "name": regionName, "map_color": mapColor,
				"ink":       map[string]interface{}{"primary": inkPrimary, "alt": inkAlt, "dark": inkDark},
				"countries": []interface{}{},
			}
			subregionIndex[regionCode] = sub
			ca.subregions = append(ca.subregions, sub)
		}
		if iso != nil {
			countries := sub["countries"].([]interface{})
			sub["countries"] = append(countries, map[string]interface{}{
				"iso": *iso, "name": countryName, "native": countryNative,
				"destinations_count": destCount, "has_extreme_points": hasExtreme,
			})
		}
	}

	out := make([]interface{}, 0, len(continentOrder))
	for _, code := range continentOrder {
		ca := continents[code]
		out = append(out, map[string]interface{}{"code": ca.code, "name": ca.name, "subregions": ca.subregions})
	}

	// Gom slug theo vn_region trong 1 lần query duy nhất rồi mới mở query thứ 2 cho
	// vn_regions_catalog — KHÔNG mở query lồng trong lúc rows của query ngoài còn sống trên
	// cùng 1 tx/connection (pgx không hỗ trợ 2 Rows đang mở song song trên cùng 1 conn, query
	// lồng âm thầm trả rỗng chứ không báo lỗi rõ ràng — lỗi thật đã gặp khi test tay API này).
	slugsByRegion := map[string][]string{}
	slugRows, err := tx.Query(ctx, `SELECT vn_region, slug FROM destinations_catalog WHERE country = 'VN' AND vn_region IS NOT NULL ORDER BY vn_region, slug`)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	for slugRows.Next() {
		var region, slug string
		if err := slugRows.Scan(&region, &slug); err != nil {
			slugRows.Close()
			return nil, apperrors.ErrInternal
		}
		slugsByRegion[region] = append(slugsByRegion[region], slug)
	}
	slugRows.Close()

	vnRegions, err := tx.Query(ctx, `SELECT code, name, map_color FROM vn_regions_catalog ORDER BY code`)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer vnRegions.Close()
	vnOut := []interface{}{}
	for vnRegions.Next() {
		var code, name string
		var mapColor *string
		if err := vnRegions.Scan(&code, &name, &mapColor); err != nil {
			return nil, apperrors.ErrInternal
		}
		vnOut = append(vnOut, map[string]interface{}{"code": code, "name": name, "map_color": mapColor, "province_slugs": slugsByRegion[code]})
	}

	_ = locale // locale hiện chỉ ảnh hưởng tên hiển thị ở GET_DESTINATIONS (landmark/microcopy song ngữ); tên vùng/châu lục trong bảng catalog hiện chỉ có 1 ngôn ngữ.
	return map[string]interface{}{"catalog_version": catalogVersion, "continents": out, "vn_regions": vnOut}, nil
}

func catalogVersionValue(ctx context.Context, tx pgx.Tx) string {
	var version string
	_ = tx.QueryRow(ctx, `SELECT COALESCE(value->>'catalog_version','0') FROM app_configs WHERE key = 'catalog_meta'`).Scan(&version)
	return version
}

func handleGetDestinations(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	country := upperASCII(c.Query("country"))
	locale := localeFrom(c, body)

	var countryName, countryNative, countryRegion, countryIcon string
	var countryFrame string
	err := tx.QueryRow(ctx, `SELECT name, COALESCE(native,''), COALESCE(region_code,''), COALESCE(icon,''), recommended_frame FROM countries_catalog WHERE iso = $1`, country).
		Scan(&countryName, &countryNative, &countryRegion, &countryIcon, &countryFrame)
	if err != nil {
		return nil, apperrors.New(404, "STAMPA_COUNTRY_UNKNOWN", "Không tìm thấy quốc gia này trong danh mục.")
	}

	// Cache phía client: FE gọi 1 lần/quốc gia, lưu kèm catalog_version; lần sau gửi lại
	// ?version=<đã lưu> — nếu danh mục (kể cả đường dẫn ảnh dấu) chưa đổi thì trả về ngay
	// {unchanged:true} thay vì query lại toàn bộ destinations + stamp files (cùng mẫu với
	// GET_REGIONS_CATALOG/GET_BOUNDARY_PACK).
	catalogVersion := catalogVersionValue(ctx, tx)
	if v := c.Query("version"); v != "" && v == catalogVersion {
		return map[string]interface{}{"catalog_version": catalogVersion, "unchanged": true}, nil
	}

	// Nạp TOÀN BỘ file SVG của cả nước (mọi destination_slug, kể cả "<iso>-country") trong
	// đúng 1 query rồi mới mở query destinations_catalog — KHÔNG mở query lồng trong lúc 1 Rows
	// khác của cùng tx/connection còn sống (pgx không hỗ trợ 2 Rows mở song song trên cùng 1
	// conn, query lồng âm thầm trả rỗng chứ không báo lỗi rõ ràng — lỗi thật đã gặp khi test tay
	// API GET_REGIONS_CATALOG's vn_regions, cùng 1 kiểu bug).
	filesBySlug, err := allStampFilesForCountry(ctx, tx, country)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	countrySlug := lowerASCII(country) + "-country"
	countryFiles := filesBySlug[countrySlug]
	if countryFiles == nil {
		countryFiles = map[string]interface{}{}
	}

	rows, err := tx.Query(ctx, `
		SELECT slug, name, COALESCE(native,''), COALESCE(vn_region,''), recommended_frame, COALESCE(frame_reason,''),
		       COALESCE(icon,''), COALESCE(landmark_vi,''), COALESCE(landmark_en,''), COALESCE(microcopy_vi,''), COALESCE(microcopy_en,''),
		       centroid_lat, centroid_lng, bbox_radius_km
		FROM destinations_catalog WHERE country = $1 AND is_country = false ORDER BY name`, country)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	destinations := []interface{}{}
	for rows.Next() {
		var slug, name, native, vnRegion, frame, frameReason, icon, landmarkVi, landmarkEn, microVi, microEn string
		var centroidLat, centroidLng, bboxRadiusKm *float64
		if err := rows.Scan(&slug, &name, &native, &vnRegion, &frame, &frameReason, &icon, &landmarkVi, &landmarkEn, &microVi, &microEn,
			&centroidLat, &centroidLng, &bboxRadiusKm); err != nil {
			return nil, apperrors.ErrInternal
		}
		files := filesBySlug[slug]
		if files == nil {
			files = map[string]interface{}{}
		}
		destinations = append(destinations, map[string]interface{}{
			"slug": slug, "name": name, "native": native, "vn_region": nullableString(vnRegion),
			"recommended_frame": frame, "frame_reason": frameReason, "icon": icon,
			"landmark_vi": landmarkVi, "landmark_en": landmarkEn, "microcopy_vi": microVi, "microcopy_en": microEn,
			// centroid_lat/centroid_lng/bbox_radius_km: toạ độ "bay tới" cho MapLibre khi chưa có
			// polygon ranh giới thật (issue stamppaapp#7/#8) — null nếu tỉnh chưa có dữ liệu,
			// FE tự fallback zoom mặc định.
			"centroid_lat": centroidLat, "centroid_lng": centroidLng, "bbox_radius_km": bboxRadiusKm,
			"svg": files,
		})
	}

	_ = locale
	return map[string]interface{}{
		"catalog_version": catalogVersion,
		"country": map[string]interface{}{
			"iso": country, "name": countryName, "native": countryNative, "region": countryRegion,
			"country_stamp": map[string]interface{}{"slug": countrySlug, "icon": countryIcon, "frame": countryFrame, "svg": countryFiles},
		},
		"destinations": destinations,
	}, nil
}


// allStampFilesForCountry trả map destination_slug -> {frame: {variant: relative_svg_path}}
// cho TOÀN BỘ điểm đến của 1 quốc gia (kể cả slug "<iso>-country") trong đúng 1 round-trip DB.
// relative_svg_path được client tự nối với GET_APP_CONFIG.stamp_cdn_base (xem ghi chú #24
// trong order doc) — KHÔNG presign ở đây vì ảnh con dấu là asset công khai.
func allStampFilesForCountry(ctx context.Context, tx pgx.Tx, country string) (map[string]map[string]interface{}, error) {
	rows, err := tx.Query(ctx, `SELECT destination_slug, frame, variant, storage_key FROM destination_stamp_files WHERE country = $1`, country)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	// storage_key trong DB là key ĐẦY ĐỦ trong bucket ("<app>/badges/svg/..."), còn
	// GET_APP_CONFIG.stamp_cdn_base đã tự có sẵn tiền tố "<app>/badges/" (config.go) — nối
	// thẳng 2 cái sẽ bị lặp tiền tố và trả 404 (issue #4 mục 7). Bỏ đúng tiền tố đó ở đây để
	// giá trị trả về luôn là đường dẫn TƯƠNG ĐỐI ("svg/<variant>/<ISO>/<file>.svg").
	badgesPrefix := storage.AppFolderPrefix(appCode) + "badges/"
	out := map[string]map[string]interface{}{}
	for rows.Next() {
		var slug, frame, variant, key string
		if err := rows.Scan(&slug, &frame, &variant, &key); err != nil {
			continue
		}
		key = strings.TrimPrefix(key, badgesPrefix)
		filesForSlug, ok := out[slug]
		if !ok {
			filesForSlug = map[string]interface{}{}
			out[slug] = filesForSlug
		}
		byFrame, ok := filesForSlug[frame].(map[string]interface{})
		if !ok {
			byFrame = map[string]interface{}{}
			filesForSlug[frame] = byFrame
		}
		byFrame[variant] = key
	}
	return out, nil
}

func handleGetBoundaryPack(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	country := upperASCII(c.Query("country"))
	ctx := c.Context()

	var version, format string
	var storageKey *string
	var sizeBytes *int64
	var sha256 *string
	var destCount, toleranceM *int
	err := tx.QueryRow(ctx, `
		SELECT boundaries_version, format, storage_key, size_bytes, sha256, destinations_count, tolerance_m
		FROM boundary_packs WHERE country = $1`, country).
		Scan(&version, &format, &storageKey, &sizeBytes, &sha256, &destCount, &toleranceM)
	if err != nil || storageKey == nil {
		return nil, apperrors.New(404, "STAMPA_BOUNDARY_NOT_AVAILABLE", "Chưa có gói ranh giới cho quốc gia này.")
	}
	if v := c.Query("version"); v != "" && v == version {
		return map[string]interface{}{"country": country, "boundaries_version": version, "unchanged": true}, nil
	}

	var downloadURL interface{}
	if workspaces.Storage() != nil {
		if set, err := workspaces.Storage().LoadTx(ctx, tx); err == nil {
			if url, err := storageSignGet(c, set, *storageKey); err == nil {
				downloadURL = url
			}
		}
	}

	return map[string]interface{}{
		"country": country, "boundaries_version": version, "format": format, "download_url": downloadURL,
		"size_bytes": sizeBytes, "sha256": sha256, "destinations_count": destCount, "tolerance_m": toleranceM,
	}, nil
}

func handleGetPlaceTypes(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	rows, err := tx.Query(c.Context(), `SELECT code, name_vi, name_en, icon, color FROM place_types_catalog ORDER BY name_vi`)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()
	locale := localeFrom(c, body)
	types := []interface{}{}
	for rows.Next() {
		var code, nameVi, nameEn string
		var icon, color *string
		if err := rows.Scan(&code, &nameVi, &nameEn, &icon, &color); err != nil {
			return nil, apperrors.ErrInternal
		}
		name := nameVi
		if locale == "en" {
			name = nameEn
		}
		types = append(types, map[string]interface{}{"code": code, "name": name, "icon": icon, "color": color})
	}
	return map[string]interface{}{"types": types}, nil
}
