// Package tramtailieu247 (interactions.go) — Nhóm F: Tương tác người dùng (F1-F5).
package tramtailieu247

import (
	"fmt"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

func init() {
	workspaces.RegisterMigration(appCode, `
		CREATE TABLE IF NOT EXISTS document_ratings (
			document_id UUID NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
			user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			stars       SMALLINT NOT NULL CHECK (stars BETWEEN 1 AND 5),
			created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (document_id, user_id)
		);

		CREATE TABLE IF NOT EXISTS document_comments (
			id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			document_id UUID NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
			user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			content     VARCHAR(1000) NOT NULL,
			created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS document_comments_doc_idx ON document_comments (document_id);

		CREATE TABLE IF NOT EXISTS document_favorites (
			document_id UUID NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
			user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (document_id, user_id)
		);

		CREATE TABLE IF NOT EXISTS document_reports (
			id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			document_id   UUID NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
			reason        TEXT NOT NULL,
			contact_email VARCHAR(255),
			status        VARCHAR(20) NOT NULL DEFAULT 'received',
			created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
	`)

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "RATE_DOCUMENT", HTTPMethod: "POST", RoutePath: "/documents/:id/rating",
		Description: "Đánh giá sao 1 tài liệu (ghi đè nếu đã từng đánh giá).", AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{{Name: "stars", In: "body", Type: "number", Required: true}},
		SuccessSample: map[string]interface{}{"rating_avg": 4.6, "rating_count": 39},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo đánh giá tài liệu."}},
		Handler:       handleRateDocument,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "LIST_DOCUMENT_COMMENTS", HTTPMethod: "GET", RoutePath: "/documents/:id/comments",
		Description: "Danh sách bình luận của 1 tài liệu.", AuthLevel: "APP_SIGN",
		SuccessSample: map[string]interface{}{"items": []interface{}{map[string]interface{}{
			"id": "uuid", "user_display_name": "...", "content": "...", "created_at": "...",
		}}},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo danh sách bình luận."}},
		Handler:   handleListDocumentComments,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "CREATE_DOCUMENT_COMMENT", HTTPMethod: "POST", RoutePath: "/documents/:id/comments",
		Description: "Tạo bình luận mới — trigger notification cho uploader/editor.", AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{{Name: "content", In: "body", Type: "string", Required: true, MinLength: 1, MaxLength: 1000}},
		SuccessSample: map[string]interface{}{"id": "uuid", "user_display_name": "...", "content": "...", "created_at": "..."},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo tạo bình luận."}},
		Handler:       handleCreateDocumentComment,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "TOGGLE_DOCUMENT_FAVORITE", HTTPMethod: "POST", RoutePath: "/documents/:id/favorite",
		Description: "Bật/tắt yêu thích 1 tài liệu.", AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{"favorited": true},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo yêu thích tài liệu."}},
		Handler:       handleToggleDocumentFavorite,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "LIST_MY_FAVORITE_DOCUMENTS", HTTPMethod: "GET", RoutePath: "/users/me/favorites",
		Description: "Danh sách tài liệu đã yêu thích.", AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{"items": []interface{}{map[string]interface{}{"id": "uuid", "title": "...", "slug": "..."}}},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo danh sách yêu thích."}},
		Handler:       handleListMyFavoriteDocuments,
	})
}

func recomputeDocumentRating(c *fiber.Ctx, tx pgx.Tx, documentID string) (float64, int, *apperrors.AppError) {
	var avg float64
	var count int
	if err := tx.QueryRow(c.Context(),
		`SELECT COALESCE(AVG(stars),0), COUNT(*) FROM document_ratings WHERE document_id = $1`, documentID).Scan(&avg, &count); err != nil {
		return 0, 0, apperrors.ErrInternal
	}
	if _, err := tx.Exec(c.Context(), `UPDATE documents SET rating_avg = $1, rating_count = $2 WHERE id = $3`, avg, count, documentID); err != nil {
		return 0, 0, apperrors.ErrInternal
	}
	return avg, count, nil
}

func handleRateDocument(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	id := workspaces.PathParam(c, "id")
	starsF, _ := numberField(body, "stars")
	stars := int(starsF)
	if stars < 1 || stars > 5 {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "stars phải từ 1 đến 5.")
	}
	if _, err := fetchDocumentByID(c.Context(), tx, id); err != nil {
		return nil, apperrors.New(404, "TRAM_DOCUMENT_NOT_FOUND", "Không tìm thấy tài liệu.")
	}

	if _, err := tx.Exec(c.Context(), `
		INSERT INTO document_ratings (document_id, user_id, stars) VALUES ($1,$2,$3)
		ON CONFLICT (document_id, user_id) DO UPDATE SET stars = $3, created_at = NOW()`, id, userID, stars); err != nil {
		return nil, apperrors.ErrInternal
	}

	avg, count, aerr := recomputeDocumentRating(c, tx, id)
	if aerr != nil {
		return nil, aerr
	}
	return map[string]interface{}{"rating_avg": avg, "rating_count": count}, nil
}

func handleListDocumentComments(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	id := workspaces.PathParam(c, "id")
	rows, err := tx.Query(c.Context(), `
		SELECT dc.id, COALESCE(u.display_name,''), dc.content, dc.created_at
		FROM document_comments dc JOIN users u ON u.id = dc.user_id
		WHERE dc.document_id = $1 ORDER BY dc.created_at ASC`, id)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	items := []map[string]interface{}{}
	for rows.Next() {
		var cid, displayName, content string
		var createdAt time.Time
		if err := rows.Scan(&cid, &displayName, &content, &createdAt); err != nil {
			return nil, apperrors.ErrInternal
		}
		items = append(items, map[string]interface{}{
			"id": cid, "user_display_name": displayName, "content": content, "created_at": createdAt,
		})
	}
	return map[string]interface{}{"items": items}, nil
}

func handleCreateDocumentComment(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	id := workspaces.PathParam(c, "id")
	content := stringField(body, "content")

	d, derr := fetchDocumentByID(c.Context(), tx, id)
	if derr != nil {
		return nil, apperrors.New(404, "TRAM_DOCUMENT_NOT_FOUND", "Không tìm thấy tài liệu.")
	}

	var displayName string
	if err := tx.QueryRow(c.Context(), `SELECT COALESCE(display_name,'') FROM users WHERE id = $1`, userID).Scan(&displayName); err != nil {
		return nil, apperrors.ErrInternal
	}

	var commentID string
	var createdAt time.Time
	row := tx.QueryRow(c.Context(),
		`INSERT INTO document_comments (document_id, user_id, content) VALUES ($1,$2,$3) RETURNING id, created_at`,
		id, userID, content)
	if err := row.Scan(&commentID, &createdAt); err != nil {
		return nil, apperrors.ErrInternal
	}

	if d.uploaderID != nil && *d.uploaderID != userID {
		if aerr := notifyUser(c, tx, d.uploaderID, "new_comment",
			fmt.Sprintf(`Tài liệu "%s" có bình luận mới.`, d.title)); aerr != nil {
			return nil, aerr
		}
	}

	return map[string]interface{}{
		"id": commentID, "user_display_name": displayName, "content": content, "created_at": createdAt,
	}, nil
}

func handleToggleDocumentFavorite(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	id := workspaces.PathParam(c, "id")
	if _, err := fetchDocumentByID(c.Context(), tx, id); err != nil {
		return nil, apperrors.New(404, "TRAM_DOCUMENT_NOT_FOUND", "Không tìm thấy tài liệu.")
	}

	tag, err := tx.Exec(c.Context(), `DELETE FROM document_favorites WHERE document_id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	if tag.RowsAffected() > 0 {
		return map[string]interface{}{"favorited": false}, nil
	}

	if _, err := tx.Exec(c.Context(), `INSERT INTO document_favorites (document_id, user_id) VALUES ($1,$2)`, id, userID); err != nil {
		return nil, apperrors.ErrInternal
	}
	return map[string]interface{}{"favorited": true}, nil
}

func handleListMyFavoriteDocuments(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	rows, err := tx.Query(c.Context(), `
		SELECT d.id, d.title, d.slug FROM document_favorites f
		JOIN documents d ON d.id = f.document_id
		WHERE f.user_id = $1 ORDER BY f.created_at DESC`, userID)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	items := []map[string]interface{}{}
	for rows.Next() {
		var id, title, slug string
		if err := rows.Scan(&id, &title, &slug); err != nil {
			return nil, apperrors.ErrInternal
		}
		items = append(items, map[string]interface{}{"id": id, "title": title, "slug": slug})
	}
	return map[string]interface{}{"items": items}, nil
}
