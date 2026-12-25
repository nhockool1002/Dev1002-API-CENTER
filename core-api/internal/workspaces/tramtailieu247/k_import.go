// Package tramtailieu247 (import.go) — Nhóm K: Agent cào dữ liệu & Import (K1-K5).
//
// Theo yêu cầu người dùng: BỎ QUA hoàn toàn bước "tự quét virus/mã độc" của K3 — giống D2,
// tài liệu import đi thẳng vào pending_editor (không auto-publish, đúng quy trình kiểm duyệt
// bản quyền 2 bước), không có bước quét nào cả.
package tramtailieu247

import (
	"fmt"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/storage"
	"dev1002-api-center/core-api/internal/workspaces"
)

const (
	maxDuplicateCheckItems = 100
	maxImportBatchItems    = 50
	// duplicateMatchThreshold: ngưỡng hiển thị trong "matches" (gợi ý, chưa chắc trùng).
	duplicateMatchThreshold = 0.3
	// duplicateIsDupThreshold: ngưỡng kết luận "is_duplicate" thật sự theo độ giống title
	// (khi không có content_hash trùng tuyệt đối).
	duplicateIsDupThreshold = 0.6
)

var allowedImportContentTypes = map[string]string{
	"application/pdf": "pdf",
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document":   "docx",
	"application/vnd.openxmlformats-officedocument.presentationml.presentation": "pptx",
	"image/jpeg": "jpg",
	"image/png":  "png",
	"image/webp": "webp",
}

func init() {
	workspaces.RegisterMigration(appCode, `
		CREATE EXTENSION IF NOT EXISTS pg_trgm;
		CREATE INDEX IF NOT EXISTS documents_title_trgm_idx ON documents USING GIN (title gin_trgm_ops);

		CREATE TABLE IF NOT EXISTS import_batches (
			id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			status            VARCHAR(20) NOT NULL DEFAULT 'processing',
			total             INT NOT NULL DEFAULT 0,
			created_documents INT NOT NULL DEFAULT 0,
			skipped_duplicate INT NOT NULL DEFAULT 0,
			created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);

		CREATE TABLE IF NOT EXISTS import_batch_items (
			id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			batch_id    UUID NOT NULL REFERENCES import_batches(id) ON DELETE CASCADE,
			source_url  VARCHAR(1000) NOT NULL,
			document_id UUID REFERENCES documents(id),
			status      VARCHAR(30) NOT NULL,
			created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS import_batch_items_batch_idx ON import_batch_items (batch_id);
	`)

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "CHECK_DOCUMENT_DUPLICATE", HTTPMethod: "POST", RoutePath: "/import/documents/check-duplicate",
		Description: "Agent gửi batch ứng viên để kiểm tra trùng lặp trước khi viết bài/import.", AuthLevel: "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{{Name: "items", In: "body", Type: "array", Required: true}},
		SuccessSample: map[string]interface{}{"results": []interface{}{
			map[string]interface{}{"source_url": "https://...", "is_duplicate": false, "matches": []interface{}{}},
		}},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo kiểm tra trùng lặp."}},
		Handler:   handleCheckDocumentDuplicate,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_IMPORT_ASSET_UPLOAD_URL", HTTPMethod: "POST", RoutePath: "/import/assets/upload-url",
		Description: "Agent lấy presigned URL để PUT file gốc/ảnh cover thẳng lên R2.", AuthLevel: "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{{Name: "files", In: "body", Type: "array", Required: true}},
		SuccessSample: map[string]interface{}{"items": []interface{}{map[string]interface{}{
			"file_name": "de-thi-toan-12.pdf", "upload_url": "https://r2.../presigned-put...", "r2_key": "import/2026/uuid.pdf", "expires_in": 900,
		}}},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo upload-url import."}},
		Handler:   handleGetImportAssetUploadURL,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "IMPORT_DOCUMENTS_BULK", HTTPMethod: "POST", RoutePath: "/import/documents",
		Description:   "Tạo nhiều tài liệu cùng lúc từ agent — luôn vào pending_editor, không quét virus, không auto-publish.",
		AuthLevel:     "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{{Name: "items", In: "body", Type: "array", Required: true}},
		SuccessSample: map[string]interface{}{"batch_id": "uuid", "accepted": 48, "rejected": 2, "status": "completed"},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "TRAM_IMPORT_DUPLICATE", HTTPStatus: 409, Message: "Một số tài liệu trong batch bị trùng, vui lòng gọi check-duplicate trước."},
			{Code: "TRAM_IMPORT_FILE_NOT_UPLOADED", HTTPStatus: 400, Message: "File chưa được upload lên hệ thống."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo import bulk (không quét virus theo yêu cầu)."}},
		Handler:   handleImportDocumentsBulk,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_IMPORT_BATCH_STATUS", HTTPMethod: "GET", RoutePath: "/import/batches/:batch_id",
		Description: "Theo dõi tiến độ 1 batch import.", AuthLevel: "APP_SIGN",
		SuccessSample: map[string]interface{}{
			"batch_id": "uuid", "status": "completed", "total": 50, "created_documents": 48, "skipped_duplicate": 2,
			"items": []interface{}{map[string]interface{}{"source_url": "https://...", "document_id": "uuid", "status": "pending_editor"}},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo trạng thái batch import."}},
		Handler:   handleGetImportBatchStatus,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "ADMIN_LIST_IMPORT_LOGS", HTTPMethod: "GET", RoutePath: "/admin/import/logs",
		Description: "Lịch sử các batch agent đã import, để audit riêng.", AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{"items": []interface{}{map[string]interface{}{
			"batch_id": "uuid", "created_at": "...", "total": 50, "created_documents": 48, "skipped_duplicate": 2,
		}}},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo lịch sử import."}},
		Handler:   handleAdminListImportLogs,
	})
}

type duplicateCandidate struct {
	DocumentID string
	Slug       string
	Similarity float64
}

// findDuplicateCandidates so khớp 1 ứng viên với tài liệu đã có: trước tiên theo content_hash
// trùng tuyệt đối (similarity 1.0), sau đó theo độ giống title (pg_trgm) trong cùng phạm vi
// taxonomy — dùng chung bởi K1 (chỉ kiểm tra) và K3 (áp dụng khi import thật).
func findDuplicateCandidates(c *fiber.Ctx, tx pgx.Tx, title, contentHash, levelID, subjectID, documentTypeID string) ([]duplicateCandidate, bool, error) {
	if contentHash != "" {
		rows, err := tx.Query(c.Context(), `SELECT id, slug FROM documents WHERE content_hash = $1 LIMIT 5`, contentHash)
		if err != nil {
			return nil, false, err
		}
		defer rows.Close()
		var exact []duplicateCandidate
		for rows.Next() {
			var id, slug string
			if err := rows.Scan(&id, &slug); err != nil {
				return nil, false, err
			}
			exact = append(exact, duplicateCandidate{DocumentID: id, Slug: slug, Similarity: 1.0})
		}
		if len(exact) > 0 {
			return exact, true, nil
		}
	}

	rows, err := tx.Query(c.Context(), `
		SELECT id, slug, similarity(title, $1) AS sim FROM documents
		WHERE (level_id = NULLIF($2,'')::uuid OR subject_id = NULLIF($3,'')::uuid OR document_type_id = NULLIF($4,'')::uuid)
		AND similarity(title, $1) >= $5
		ORDER BY sim DESC LIMIT 5`, title, levelID, subjectID, documentTypeID, duplicateMatchThreshold)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()

	var matches []duplicateCandidate
	isDup := false
	for rows.Next() {
		var id, slug string
		var sim float64
		if err := rows.Scan(&id, &slug, &sim); err != nil {
			return nil, false, err
		}
		matches = append(matches, duplicateCandidate{DocumentID: id, Slug: slug, Similarity: sim})
		if sim >= duplicateIsDupThreshold {
			isDup = true
		}
	}
	return matches, isDup, nil
}

func candidatesToMatches(cands []duplicateCandidate) []map[string]interface{} {
	out := []map[string]interface{}{}
	for _, m := range cands {
		out = append(out, map[string]interface{}{"document_id": m.DocumentID, "slug": m.Slug, "similarity": m.Similarity})
	}
	return out
}

func handleCheckDocumentDuplicate(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	rawItems, _ := body["items"].([]interface{})
	if len(rawItems) == 0 {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "items là bắt buộc và không được rỗng.")
	}
	if len(rawItems) > maxDuplicateCheckItems {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", fmt.Sprintf("Tối đa %d tài liệu/lần.", maxDuplicateCheckItems))
	}

	results := []map[string]interface{}{}
	for _, raw := range rawItems {
		item, _ := raw.(map[string]interface{})
		title := stringField(item, "title")
		sourceURL := stringField(item, "source_url")
		contentHash := stringField(item, "content_hash")

		cands, isDup, err := findDuplicateCandidates(c, tx, title, contentHash,
			stringField(item, "level"), stringField(item, "subject"), stringField(item, "document_type"))
		if err != nil {
			return nil, apperrors.ErrInternal
		}
		results = append(results, map[string]interface{}{
			"source_url": sourceURL, "is_duplicate": isDup, "matches": candidatesToMatches(cands),
		})
	}
	return map[string]interface{}{"results": results}, nil
}

func handleGetImportAssetUploadURL(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	rawFiles, _ := body["files"].([]interface{})
	if len(rawFiles) == 0 {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "files là bắt buộc và không được rỗng.")
	}

	store := workspaces.Storage()
	if store == nil {
		return nil, apperrors.ErrInternal
	}
	set, err := store.LoadTx(c.Context(), tx)
	if err != nil {
		return nil, apperrors.ErrInternal
	}

	items := []map[string]interface{}{}
	for _, raw := range rawFiles {
		f, _ := raw.(map[string]interface{})
		fileName := stringField(f, "file_name")
		contentType := stringField(f, "content_type")
		ext, ok := allowedImportContentTypes[contentType]
		if !ok {
			return nil, apperrors.New(400, "TRAM_DOC_UNSUPPORTED_FORMAT", "Chỉ hỗ trợ PDF, DOCX, PPTX, JPEG, PNG, WEBP.")
		}

		r2Key := fmt.Sprintf("%simport/%d/%s.%s", storage.AppFolderPrefix(appCode), time.Now().Year(), newUUID(), ext)
		const expiresIn = 900 * time.Second
		uploadURL, perr := storage.PresignPutObject(c.Context(), set, r2Key, contentType, expiresIn)
		if perr != nil {
			return nil, apperrors.ErrInternal
		}
		items = append(items, map[string]interface{}{"file_name": fileName, "upload_url": uploadURL, "r2_key": r2Key, "expires_in": 900})
	}
	return map[string]interface{}{"items": items}, nil
}

func handleImportDocumentsBulk(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	rawItems, _ := body["items"].([]interface{})
	if len(rawItems) == 0 {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "items là bắt buộc và không được rỗng.")
	}
	if len(rawItems) > maxImportBatchItems {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", fmt.Sprintf("Tối đa %d tài liệu/lần.", maxImportBatchItems))
	}

	store := workspaces.Storage()
	if store == nil {
		return nil, apperrors.ErrInternal
	}
	set, serr := store.LoadTx(c.Context(), tx)
	if serr != nil {
		return nil, apperrors.ErrInternal
	}

	var batchID string
	if err := tx.QueryRow(c.Context(), `INSERT INTO import_batches (total) VALUES ($1) RETURNING id`, len(rawItems)).Scan(&batchID); err != nil {
		return nil, apperrors.ErrInternal
	}

	accepted, rejected := 0, 0
	for _, raw := range rawItems {
		item, _ := raw.(map[string]interface{})
		sourceURL := stringField(item, "source_url")
		title := stringField(item, "title")
		contentHash := stringField(item, "content_hash")
		levelID := stringField(item, "level")
		subjectID := stringField(item, "subject")
		documentTypeID := stringField(item, "document_type")
		r2Key := stringField(item, "r2_key")

		_, isDup, derr := findDuplicateCandidates(c, tx, title, contentHash, levelID, subjectID, documentTypeID)
		if derr != nil {
			return nil, apperrors.ErrInternal
		}
		if isDup {
			if _, err := tx.Exec(c.Context(),
				`INSERT INTO import_batch_items (batch_id, source_url, status) VALUES ($1,$2,'skipped_duplicate')`,
				batchID, sourceURL); err != nil {
				return nil, apperrors.ErrInternal
			}
			rejected++
			continue
		}

		exists, herr := storage.HeadObject(c.Context(), set, r2Key)
		if herr != nil {
			return nil, apperrors.ErrInternal
		}
		if !exists {
			if _, err := tx.Exec(c.Context(),
				`INSERT INTO import_batch_items (batch_id, source_url, status) VALUES ($1,$2,'skipped_missing_file')`,
				batchID, sourceURL); err != nil {
				return nil, apperrors.ErrInternal
			}
			rejected++
			continue
		}

		slug := documentSlug(title)
		var docID string
		row := tx.QueryRow(c.Context(), `
			INSERT INTO documents (slug, title, description, level_id, subject_id, document_type_id, school_year,
				has_answer, file_format, r2_key, cover_image_r2_key, source_name, source_url, tags, source, status, copyright_risk, content_hash)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,'agent_import','pending_editor',$15,$16)
			RETURNING id`,
			slug, title, stringField(item, "description"), nullableUUID(levelID), nullableUUID(subjectID), nullableUUID(documentTypeID),
			nullableString(stringField(item, "school_year")), boolField(item, "has_answer"), fileFormatFromR2Key(r2Key), r2Key,
			nullableString(stringField(item, "cover_image_r2_key")), nullableString(stringField(item, "source_name")),
			nullableString(sourceURL), stringSliceField(item, "tags"), nullableString(stringField(item, "copyright_risk")),
			nullableString(contentHash))
		if err := row.Scan(&docID); err != nil {
			return nil, apperrors.ErrInternal
		}

		if _, err := tx.Exec(c.Context(),
			`INSERT INTO import_batch_items (batch_id, source_url, document_id, status) VALUES ($1,$2,$3,'pending_editor')`,
			batchID, sourceURL, docID); err != nil {
			return nil, apperrors.ErrInternal
		}
		accepted++
	}

	if _, err := tx.Exec(c.Context(),
		`UPDATE import_batches SET status = 'completed', created_documents = $1, skipped_duplicate = $2 WHERE id = $3`,
		accepted, rejected, batchID); err != nil {
		return nil, apperrors.ErrInternal
	}

	return map[string]interface{}{"batch_id": batchID, "accepted": accepted, "rejected": rejected, "status": "completed"}, nil
}

func handleGetImportBatchStatus(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	batchID := workspaces.PathParam(c, "batch_id")

	var status string
	var total, created, skipped int
	row := tx.QueryRow(c.Context(), `SELECT status, total, created_documents, skipped_duplicate FROM import_batches WHERE id = $1`, batchID)
	if err := row.Scan(&status, &total, &created, &skipped); err != nil {
		return nil, apperrors.ErrNotFound
	}

	rows, err := tx.Query(c.Context(), `SELECT source_url, document_id, status FROM import_batch_items WHERE batch_id = $1 ORDER BY created_at ASC`, batchID)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	items := []map[string]interface{}{}
	for rows.Next() {
		var sourceURL, itemStatus string
		var documentID *string
		if err := rows.Scan(&sourceURL, &documentID, &itemStatus); err != nil {
			return nil, apperrors.ErrInternal
		}
		items = append(items, map[string]interface{}{"source_url": sourceURL, "document_id": strOrNil(documentID), "status": itemStatus})
	}

	return map[string]interface{}{
		"batch_id": batchID, "status": status, "total": total,
		"created_documents": created, "skipped_duplicate": skipped, "items": items,
	}, nil
}

func handleAdminListImportLogs(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	if aerr := requireUserRole(c, tx, currentUserID(c), roleAdmin); aerr != nil {
		return nil, aerr
	}

	rows, err := tx.Query(c.Context(), `
		SELECT id, created_at, total, created_documents, skipped_duplicate FROM import_batches
		ORDER BY created_at DESC LIMIT 100`)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	items := []map[string]interface{}{}
	for rows.Next() {
		var id string
		var createdAt time.Time
		var total, created, skipped int
		if err := rows.Scan(&id, &createdAt, &total, &created, &skipped); err != nil {
			return nil, apperrors.ErrInternal
		}
		items = append(items, map[string]interface{}{
			"batch_id": id, "created_at": createdAt, "total": total, "created_documents": created, "skipped_duplicate": skipped,
		})
	}
	return map[string]interface{}{"items": items}, nil
}
