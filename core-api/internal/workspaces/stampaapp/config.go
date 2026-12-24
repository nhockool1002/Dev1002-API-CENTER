// config.go — GET_APP_CONFIG (API #22). Đọc/ghi app_configs (bảng chuẩn app_template,
// key/value JSONB) — Admin chỉnh giá trị thật (min version, feature flags, CDN base...) qua
// Data Browser; seed mặc định (idempotent) ở dưới chỉ để GET_APP_CONFIG không 500 khi chưa ai
// cấu hình gì trên DEV.
package stampaapp

import (
	"encoding/json"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/storage"
	"dev1002-api-center/core-api/internal/workspaces"
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_APP_CONFIG", HTTPMethod: "GET", RoutePath: "/app/config",
		Description: "Cấu hình khởi động app: phiên bản tối thiểu, feature flags, phiên bản danh mục/boundary.",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "platform", In: "query", Type: "string", Required: true, Enum: []string{"ios", "android"}},
			{Name: "app_version", In: "query", Type: "string", Required: true},
			{Name: "locale", In: "query", Type: "string", Enum: []string{"vi", "en"}},
		},
		Handler: handleGetAppConfig,

		// Seed mặc định cho app_configs — chạy 1 lần lúc khởi động qua RegisterMigration
		// (xem routes.go) không phù hợp vì cần INSERT dữ liệu, không phải DDL; thực hiện ngay
		// trong handler lần đầu gọi thay vì thêm 1 cơ chế seed riêng (đơn giản hơn, idempotent
		// nhờ ON CONFLICT DO NOTHING).
	})
}

func handleGetAppConfig(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()

	if _, err := tx.Exec(ctx, `
		INSERT INTO app_configs (key, value) VALUES ('app_config', $1) ON CONFLICT (key) DO NOTHING`,
		json.RawMessage(defaultAppConfigJSON)); err != nil {
		return nil, apperrors.ErrInternal
	}

	var raw []byte
	if err := tx.QueryRow(ctx, `SELECT value FROM app_configs WHERE key = 'app_config'`).Scan(&raw); err != nil {
		return nil, apperrors.ErrInternal
	}

	var catalogVersion, boundariesVersion string
	_ = tx.QueryRow(ctx, `SELECT COALESCE(value->>'catalog_version','0') FROM app_configs WHERE key = 'catalog_meta'`).Scan(&catalogVersion)
	_ = tx.QueryRow(ctx, `SELECT COALESCE(value->>'boundaries_version','0') FROM app_configs WHERE key = 'boundaries_meta'`).Scan(&boundariesVersion)

	cfg, _ := jsonRawToAny(raw).(map[string]interface{})
	if cfg == nil {
		cfg = map[string]interface{}{}
	}
	cfg["catalog_version"] = catalogVersion
	cfg["boundaries_version"] = boundariesVersion
	// stamp_cdn_base: ghi đè giá trị seed (placeholder DEV) bằng public_base_url THẬT đang cấu
	// hình cho R2 (Admin > Data Browser > storage_settings) — không hardcode domain CDN giả nào
	// ở đây, vì chỉ ops mới biết domain thật. Nếu chưa cấu hình public_base_url, giữ nguyên giá
	// trị seed để không 500, nhưng link con dấu sẽ không tải được cho tới khi ops điền domain thật.
	if store := workspaces.Storage(); store != nil {
		if set, err := store.Load(ctx); err == nil && set.PublicBaseURL != "" {
			base := strings.TrimRight(set.PublicBaseURL, "/")
			if !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
				base = "https://" + base
			}
			cfg["stamp_cdn_base"] = base + "/" + storage.AppFolderPrefix(appCode) + "badges/"
		}
	}
	return cfg, nil
}

// defaultAppConfigJSON: giá trị placeholder cho DEV — min_app_version/legal links là mẫu, đội
// dev cần điền giá trị thật qua Admin Dashboard > Data Browser > app_configs trước khi lên
// Production. map_styles/map_attribution KHÔNG còn là placeholder giả — PM đã chốt dùng
// OpenFreeMap tạm thời cho tới khi #8 mục 2 (tự lưu dữ liệu bản đồ trên R2) xong (issue
// stamppaapp#7/#8); mapbox://... cũ bị MapLibre từ chối vì không phải URL https thật.
var defaultAppConfigJSON = []byte(`{
	"min_app_version": "1.0.0",
	"latest_app_version": "1.0.0",
	"force_update": false,
	"features": {
		"community_feed": true, "group_trip": false, "badges": false,
		"exif_import": false, "pro": false, "world_scope": true
	},
	"map_styles": {"dark": "https://tiles.openfreemap.org/styles/dark", "light": "https://tiles.openfreemap.org/styles/positron"},
	"map_attribution": "© OpenStreetMap contributors · openstreetmap.org/copyright",
	"stamp_cdn_base": "https://cdn.stampa.app/stamps/",
	"legal": {
		"terms_url": "https://stampa.app/terms", "privacy_url": "https://stampa.app/privacy",
		"location_policy_url": "https://stampa.app/privacy#location"
	},
	"support_email": "support@stampa.app"
}`)
