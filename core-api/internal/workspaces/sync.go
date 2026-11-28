package workspaces

import (
	"context"
	"encoding/json"
	"fmt"
	"log"

	"github.com/jackc/pgx/v5"

	"dev1002-api-center/core-api/internal/database"
)

// ApplyMigrations chạy mọi Migration đăng ký qua RegisterMigration bên trong schema
// riêng của từng app (search_path đã trỏ đúng app_{app_code}). App chưa tồn tại (chưa
// được Admin khởi tạo Workspace) sẽ bị bỏ qua, chỉ ghi log, không chặn server khởi động.
func ApplyMigrations(ctx context.Context, db *database.DB) error {
	for _, m := range RegisteredMigrations() {
		schema := database.SchemaName(m.AppCode)
		err := db.WithAppSchema(ctx, schema, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, m.SQL)
			return err
		})
		if err != nil {
			log.Printf("apply migration cho app %q: %v", m.AppCode, err)
		}
	}
	return nil
}

// SyncEndpoints đồng bộ toàn bộ catalog endpoint khai báo trong code (RegisteredSpecs)
// vào core.app_endpoints lúc server khởi động. Chỉ "hợp đồng" (method/path/mô tả/tham
// số/tài liệu) được ghi đè theo code; trạng thái vận hành (is_enabled, maintenance) do
// Admin Dashboard quản lý thì KHÔNG bị ghi đè — giữ nguyên lựa chọn bật/tắt/bảo trì của
// Admin qua các lần deploy code.
//
// Endpoint của app chưa tồn tại trong core.apps (chưa được Admin khởi tạo Workspace) sẽ
// bị bỏ qua (ghi log cảnh báo), không chặn server khởi động.
func SyncEndpoints(ctx context.Context, db *database.DB) error {
	for _, spec := range RegisteredSpecs() {
		if err := syncOne(ctx, db, spec); err != nil {
			log.Printf("sync endpoint %s/%s: %v", spec.AppCode, spec.EndpointCode, err)
		}
	}
	return nil
}

func syncOne(ctx context.Context, db *database.DB, spec EndpointSpec) error {
	var appUUID string
	err := db.Pool.QueryRow(ctx, `SELECT id FROM core.apps WHERE app_code = $1`, spec.AppCode).Scan(&appUUID)
	if err != nil {
		return fmt.Errorf("app %q chưa được khởi tạo trên Admin Dashboard, bỏ qua: %w", spec.AppCode, err)
	}

	authLevel := spec.AuthLevel
	if authLevel == "" {
		authLevel = "APP_SIGN"
	}
	requestSchema := marshalOrEmpty(spec.RequestSchema, "[]")
	successSample := marshalNullable(spec.SuccessSample)
	businessErrors := marshalOrEmpty(spec.BusinessErrors, "[]")
	changelog := marshalOrEmpty(spec.Changelog, "[]")

	_, err = db.Pool.Exec(ctx, `
		INSERT INTO core.app_endpoints
			(app_id, endpoint_code, http_method, route_path, description, auth_level, require_user_jwt,
			 is_enabled, maintenance, raw_body, raw_response, request_schema, success_sample, business_errors, changelog)
		VALUES ($1,$2,$3,$4,$5,$6,$7, true, false, $8,$9, $10,$11,$12,$13)
		ON CONFLICT (app_id, endpoint_code) DO UPDATE SET
			http_method = EXCLUDED.http_method,
			route_path = EXCLUDED.route_path,
			description = EXCLUDED.description,
			auth_level = EXCLUDED.auth_level,
			require_user_jwt = EXCLUDED.require_user_jwt,
			raw_body = EXCLUDED.raw_body,
			raw_response = EXCLUDED.raw_response,
			request_schema = EXCLUDED.request_schema,
			success_sample = EXCLUDED.success_sample,
			business_errors = EXCLUDED.business_errors,
			changelog = EXCLUDED.changelog,
			updated_at = NOW()`,
		appUUID, spec.EndpointCode, spec.HTTPMethod, spec.RoutePath, spec.Description, authLevel, spec.RequireUserJWT,
		spec.RawBody, spec.RawResponse, requestSchema, successSample, businessErrors, changelog)
	if err != nil {
		return fmt.Errorf("upsert core.app_endpoints: %w", err)
	}
	return nil
}

func marshalOrEmpty(v interface{}, fallback string) string {
	b, err := json.Marshal(v)
	if err != nil || string(b) == "null" {
		return fallback
	}
	return string(b)
}

func marshalNullable(v interface{}) *string {
	if v == nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	s := string(b)
	return &s
}
