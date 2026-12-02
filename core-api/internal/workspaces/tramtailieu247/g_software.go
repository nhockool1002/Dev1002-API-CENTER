// Package tramtailieu247 (software.go) — Nhóm G: Phần mềm / Module 2 (G1-G8).
package tramtailieu247

import (
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

const maxCompareSoftware = 4

func init() {
	workspaces.RegisterMigration(appCode, `
		CREATE TABLE IF NOT EXISTS software (
			id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			slug                 VARCHAR(255) NOT NULL UNIQUE,
			name                 VARCHAR(255) NOT NULL,
			description          TEXT NOT NULL DEFAULT '',
			logo_url             VARCHAR(1000),
			platforms            TEXT[] NOT NULL DEFAULT '{}',
			pricing_model        VARCHAR(20) NOT NULL DEFAULT 'free',
			offline_support      BOOLEAN NOT NULL DEFAULT false,
			vietnamese_support   BOOLEAN NOT NULL DEFAULT false,
			format_compatibility TEXT[] NOT NULL DEFAULT '{}',
			pros                 TEXT[] NOT NULL DEFAULT '{}',
			cons                 TEXT[] NOT NULL DEFAULT '{}',
			official_url         VARCHAR(1000) NOT NULL,
			need_tags            TEXT[] NOT NULL DEFAULT '{}',
			rating_avg           NUMERIC(3,2) NOT NULL DEFAULT 0,
			rating_count         INT NOT NULL DEFAULT 0,
			created_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at           TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);

		CREATE TABLE IF NOT EXISTS software_ratings (
			software_id UUID NOT NULL REFERENCES software(id) ON DELETE CASCADE,
			user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			stars       SMALLINT NOT NULL CHECK (stars BETWEEN 1 AND 5),
			created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (software_id, user_id)
		);

		CREATE TABLE IF NOT EXISTS software_reviews (
			id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			software_id UUID NOT NULL REFERENCES software(id) ON DELETE CASCADE,
			author_id   UUID REFERENCES users(id),
			title       VARCHAR(255) NOT NULL,
			content     TEXT NOT NULL,
			status      VARCHAR(20) NOT NULL DEFAULT 'published',
			created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS software_reviews_software_idx ON software_reviews (software_id);
	`)

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "LIST_SOFTWARE", HTTPMethod: "GET", RoutePath: "/software",
		Description: "Danh sách phần mềm hỗ trợ học tập.", AuthLevel: "APP_SIGN",
		SuccessSample: map[string]interface{}{"items": []interface{}{map[string]interface{}{
			"id": "uuid", "slug": "libreoffice", "name": "LibreOffice", "logo_url": "...",
			"platforms": []string{"windows", "macos", "linux"}, "pricing_model": "free", "rating_avg": 4.5,
		}}},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo danh sách phần mềm."}},
		Handler:   handleListSoftware,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "COMPARE_SOFTWARE", HTTPMethod: "GET", RoutePath: "/software/compare",
		Description: "So sánh tối đa 4 phần mềm.", AuthLevel: "APP_SIGN",
		SuccessSample: map[string]interface{}{"items": []interface{}{map[string]interface{}{
			"id": "uuid", "name": "LibreOffice", "pricing_model": "free", "offline_support": true,
			"vietnamese_support": true, "format_compatibility": []string{"docx", "xlsx", "pptx"},
		}}},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "TRAM_SOFTWARE_COMPARE_LIMIT", HTTPStatus: 400, Message: "Chỉ so sánh tối đa 4 phần mềm cùng lúc."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo so sánh phần mềm."}},
		Handler:   handleCompareSoftware,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_SOFTWARE_DETAIL", HTTPMethod: "GET", RoutePath: "/software/:slug",
		Description: "Chi tiết 1 phần mềm.", AuthLevel: "APP_SIGN",
		SuccessSample: map[string]interface{}{"id": "uuid", "slug": "libreoffice", "name": "LibreOffice"},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "TRAM_SOFTWARE_NOT_FOUND", HTTPStatus: 404, Message: "Không tìm thấy phần mềm."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo chi tiết phần mềm."}},
		Handler:   handleGetSoftwareDetail,
	})

	createUpdateSchema := []workspaces.ParamSpec{
		{Name: "name", In: "body", Type: "string", Required: true, MaxLength: 255},
		{Name: "description", In: "body", Type: "string", Required: true},
		{Name: "logo_url", In: "body", Type: "string"},
		{Name: "platforms", In: "body", Type: "array", Required: true},
		{Name: "pricing_model", In: "body", Type: "string", Required: true, Enum: []string{"free", "freemium"}},
		{Name: "offline_support", In: "body", Type: "boolean", Required: true},
		{Name: "vietnamese_support", In: "body", Type: "boolean", Required: true},
		{Name: "format_compatibility", In: "body", Type: "array", Required: true},
		{Name: "pros", In: "body", Type: "array"},
		{Name: "cons", In: "body", Type: "array"},
		{Name: "official_url", In: "body", Type: "string", Required: true},
	}

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "CREATE_SOFTWARE", HTTPMethod: "POST", RoutePath: "/admin/software",
		Description: "Thêm phần mềm mới vào danh mục.", AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: createUpdateSchema,
		SuccessSample: map[string]interface{}{"id": "uuid", "slug": "wps-office"},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo thêm phần mềm."}},
		Handler:       handleCreateSoftware,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "UPDATE_SOFTWARE", HTTPMethod: "PUT", RoutePath: "/admin/software/:id",
		Description: "Sửa thông tin phần mềm.", AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{"id": "uuid", "slug": "wps-office"},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo sửa phần mềm."}},
		Handler:       handleUpdateSoftware,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "DELETE_SOFTWARE", HTTPMethod: "DELETE", RoutePath: "/admin/software/:id",
		Description: "Xóa phần mềm khỏi danh mục.", AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{"deleted": true},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo xóa phần mềm."}},
		Handler:       handleDeleteSoftware,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "RATE_SOFTWARE", HTTPMethod: "POST", RoutePath: "/software/:id/rating",
		Description: "Đánh giá sao 1 phần mềm.", AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{{Name: "stars", In: "body", Type: "number", Required: true}},
		SuccessSample: map[string]interface{}{"rating_avg": 4.5, "rating_count": 22},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo đánh giá phần mềm."}},
		Handler:       handleRateSoftware,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "CREATE_SOFTWARE_REVIEW", HTTPMethod: "POST", RoutePath: "/software/:id/reviews",
		Description: "Bài review biên tập viên viết cho 1 phần mềm.", AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "title", In: "body", Type: "string", Required: true, MaxLength: 255},
			{Name: "content", In: "body", Type: "string", Required: true},
		},
		SuccessSample: map[string]interface{}{"id": "uuid", "status": "published"},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo bài review phần mềm."}},
		Handler:       handleCreateSoftwareReview,
	})
}

type softwareRecord struct {
	id, slug, name, description                          string
	logoURL                                              *string
	platforms, formatCompatibility, pros, cons, needTags []string
	pricingModel                                         string
	offlineSupport, vietnameseSupport                    bool
	officialURL                                          string
	ratingAvg                                            float64
	ratingCount                                          int
}

const softwareColumns = `id, slug, name, description, logo_url, platforms, pricing_model, offline_support,
	vietnamese_support, format_compatibility, pros, cons, official_url, need_tags, rating_avg, rating_count`

func scanSoftware(row interface {
	Scan(dest ...interface{}) error
}) (*softwareRecord, error) {
	var s softwareRecord
	if err := row.Scan(&s.id, &s.slug, &s.name, &s.description, &s.logoURL, &s.platforms, &s.pricingModel,
		&s.offlineSupport, &s.vietnameseSupport, &s.formatCompatibility, &s.pros, &s.cons, &s.officialURL,
		&s.needTags, &s.ratingAvg, &s.ratingCount); err != nil {
		return nil, err
	}
	return &s, nil
}

func softwareListItem(s *softwareRecord) map[string]interface{} {
	return map[string]interface{}{
		"id": s.id, "slug": s.slug, "name": s.name, "logo_url": strOrNil(s.logoURL),
		"platforms": s.platforms, "pricing_model": s.pricingModel, "rating_avg": s.ratingAvg,
	}
}

func softwareDetailItem(s *softwareRecord) map[string]interface{} {
	return map[string]interface{}{
		"id": s.id, "slug": s.slug, "name": s.name, "description": s.description,
		"pros": s.pros, "cons": s.cons, "official_url": s.officialURL,
		"vietnamese_support": s.vietnameseSupport, "format_compatibility": s.formatCompatibility,
		"rating_avg": s.ratingAvg, "rating_count": s.ratingCount,
	}
}

func softwareCompareItem(s *softwareRecord) map[string]interface{} {
	return map[string]interface{}{
		"id": s.id, "name": s.name, "pricing_model": s.pricingModel, "offline_support": s.offlineSupport,
		"vietnamese_support": s.vietnameseSupport, "format_compatibility": s.formatCompatibility,
	}
}

func handleListSoftware(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	platform := c.Query("platform")
	needTag := c.Query("need_tag")
	pricingModel := c.Query("pricing_model")

	rows, err := tx.Query(c.Context(), "SELECT "+softwareColumns+` FROM software
		WHERE ($1 = '' OR $1 = ANY(platforms)) AND ($2 = '' OR $2 = ANY(need_tags)) AND ($3 = '' OR pricing_model = $3)
		ORDER BY name`, platform, needTag, pricingModel)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	items := []map[string]interface{}{}
	for rows.Next() {
		s, err := scanSoftware(rows)
		if err != nil {
			return nil, apperrors.ErrInternal
		}
		items = append(items, softwareListItem(s))
	}
	return map[string]interface{}{"items": items}, nil
}

func handleCompareSoftware(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	idsParam := c.Query("ids")
	ids := []string{}
	for _, id := range strings.Split(idsParam, ",") {
		id = strings.TrimSpace(id)
		if id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) > maxCompareSoftware {
		return nil, apperrors.New(400, "TRAM_SOFTWARE_COMPARE_LIMIT", "Chỉ so sánh tối đa 4 phần mềm cùng lúc.")
	}
	if len(ids) == 0 {
		return map[string]interface{}{"items": []interface{}{}}, nil
	}

	rows, err := tx.Query(c.Context(), "SELECT "+softwareColumns+` FROM software WHERE id = ANY($1::uuid[])`, ids)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	items := []map[string]interface{}{}
	for rows.Next() {
		s, err := scanSoftware(rows)
		if err != nil {
			return nil, apperrors.ErrInternal
		}
		items = append(items, softwareCompareItem(s))
	}
	return map[string]interface{}{"items": items}, nil
}

func handleGetSoftwareDetail(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	slug := workspaces.PathParam(c, "slug")
	row := tx.QueryRow(c.Context(), "SELECT "+softwareColumns+` FROM software WHERE slug = $1`, slug)
	s, err := scanSoftware(row)
	if err != nil {
		return nil, apperrors.New(404, "TRAM_SOFTWARE_NOT_FOUND", "Không tìm thấy phần mềm.")
	}
	return softwareDetailItem(s), nil
}

func handleCreateSoftware(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	if _, aerr := requireMinRole(c, tx, currentUserID(c), roleEditor); aerr != nil {
		return nil, aerr
	}
	name := stringField(body, "name")
	slug := slugify(name)

	var id string
	row := tx.QueryRow(c.Context(), `
		INSERT INTO software (slug, name, description, logo_url, platforms, pricing_model, offline_support,
			vietnamese_support, format_compatibility, pros, cons, official_url)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING id`,
		slug, name, stringField(body, "description"), nullableString(stringField(body, "logo_url")),
		stringSliceField(body, "platforms"), stringField(body, "pricing_model"), boolField(body, "offline_support"),
		boolField(body, "vietnamese_support"), stringSliceField(body, "format_compatibility"),
		stringSliceField(body, "pros"), stringSliceField(body, "cons"), stringField(body, "official_url"))
	if err := row.Scan(&id); err != nil {
		if workspaces.IsUniqueViolation(err) {
			slug = slug + "-" + newUUID()[:8]
			row = tx.QueryRow(c.Context(), `
				INSERT INTO software (slug, name, description, logo_url, platforms, pricing_model, offline_support,
					vietnamese_support, format_compatibility, pros, cons, official_url)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING id`,
				slug, name, stringField(body, "description"), nullableString(stringField(body, "logo_url")),
				stringSliceField(body, "platforms"), stringField(body, "pricing_model"), boolField(body, "offline_support"),
				boolField(body, "vietnamese_support"), stringSliceField(body, "format_compatibility"),
				stringSliceField(body, "pros"), stringSliceField(body, "cons"), stringField(body, "official_url"))
			if err := row.Scan(&id); err != nil {
				return nil, apperrors.ErrInternal
			}
		} else {
			return nil, apperrors.ErrInternal
		}
	}
	return map[string]interface{}{"id": id, "slug": slug}, nil
}

func handleUpdateSoftware(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	if _, aerr := requireMinRole(c, tx, currentUserID(c), roleEditor); aerr != nil {
		return nil, aerr
	}
	id := workspaces.PathParam(c, "id")

	sets := []string{}
	args := []interface{}{}
	add := func(col string, val interface{}) {
		args = append(args, val)
		sets = append(sets, col+" = $"+itoa(len(args)))
	}
	if v, ok := body["name"].(string); ok && v != "" {
		add("name", v)
	}
	if v, ok := body["description"].(string); ok {
		add("description", v)
	}
	if v, ok := body["logo_url"].(string); ok {
		add("logo_url", v)
	}
	if v := stringSliceField(body, "platforms"); v != nil {
		add("platforms", v)
	}
	if v, ok := body["pricing_model"].(string); ok && v != "" {
		add("pricing_model", v)
	}
	if v, ok := body["offline_support"].(bool); ok {
		add("offline_support", v)
	}
	if v, ok := body["vietnamese_support"].(bool); ok {
		add("vietnamese_support", v)
	}
	if v := stringSliceField(body, "format_compatibility"); v != nil {
		add("format_compatibility", v)
	}
	if v := stringSliceField(body, "pros"); v != nil {
		add("pros", v)
	}
	if v := stringSliceField(body, "cons"); v != nil {
		add("cons", v)
	}
	if v, ok := body["official_url"].(string); ok && v != "" {
		add("official_url", v)
	}

	var slug string
	if len(sets) > 0 {
		args = append(args, id)
		query := "UPDATE software SET " + strings.Join(sets, ", ") + ", updated_at = NOW() WHERE id = $" + itoa(len(args)) + " RETURNING slug"
		if err := tx.QueryRow(c.Context(), query, args...).Scan(&slug); err != nil {
			return nil, apperrors.ErrNotFound
		}
	} else {
		if err := tx.QueryRow(c.Context(), `SELECT slug FROM software WHERE id = $1`, id).Scan(&slug); err != nil {
			return nil, apperrors.ErrNotFound
		}
	}
	return map[string]interface{}{"id": id, "slug": slug}, nil
}

func handleDeleteSoftware(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	if _, aerr := requireMinRole(c, tx, currentUserID(c), roleEditor); aerr != nil {
		return nil, aerr
	}
	id := workspaces.PathParam(c, "id")
	tag, err := tx.Exec(c.Context(), `DELETE FROM software WHERE id = $1`, id)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	if tag.RowsAffected() == 0 {
		return nil, apperrors.ErrNotFound
	}
	return map[string]interface{}{"deleted": true}, nil
}

func handleRateSoftware(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	id := workspaces.PathParam(c, "id")
	starsF, _ := numberField(body, "stars")
	stars := int(starsF)
	if stars < 1 || stars > 5 {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "stars phải từ 1 đến 5.")
	}

	if _, err := tx.Exec(c.Context(), `
		INSERT INTO software_ratings (software_id, user_id, stars) VALUES ($1,$2,$3)
		ON CONFLICT (software_id, user_id) DO UPDATE SET stars = $3, created_at = NOW()`, id, userID, stars); err != nil {
		return nil, apperrors.ErrInternal
	}

	var avg float64
	var count int
	if err := tx.QueryRow(c.Context(),
		`SELECT COALESCE(AVG(stars),0), COUNT(*) FROM software_ratings WHERE software_id = $1`, id).Scan(&avg, &count); err != nil {
		return nil, apperrors.ErrInternal
	}
	if _, err := tx.Exec(c.Context(), `UPDATE software SET rating_avg = $1, rating_count = $2 WHERE id = $3`, avg, count, id); err != nil {
		return nil, apperrors.ErrInternal
	}
	return map[string]interface{}{"rating_avg": avg, "rating_count": count}, nil
}

func handleCreateSoftwareReview(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	if aerr := requireUserRole(c, tx, userID, roleEditor); aerr != nil {
		return nil, aerr
	}
	id := workspaces.PathParam(c, "id")

	var reviewID string
	row := tx.QueryRow(c.Context(),
		`INSERT INTO software_reviews (software_id, author_id, title, content) VALUES ($1,$2,$3,$4) RETURNING id`,
		id, userID, stringField(body, "title"), stringField(body, "content"))
	if err := row.Scan(&reviewID); err != nil {
		return nil, apperrors.ErrInternal
	}
	return map[string]interface{}{"id": reviewID, "status": "published"}, nil
}

func itoa(n int) string {
	return strconv.Itoa(n)
}
