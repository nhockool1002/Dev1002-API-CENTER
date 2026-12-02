// Command seedimport nạp hàng loạt tài liệu thật (do agent crawl được) thẳng vào DB + R2 cho
// app tramtailieu247, đi đúng quy tắc nghiệp vụ của Nhóm K (K1 kiểm trùng + K3 import) nhưng
// chạy nội bộ, trực tiếp trên DB/Storage — không qua Gateway ký HMAC (APP_SIGN) — vì đây là
// job seed dữ liệu do chính hệ thống chạy, không phải 1 agent/đối tác bên ngoài gọi API công khai.
//
// Theo đúng yêu cầu người dùng cho Nhóm K: KHÔNG quét virus/mã độc, tài liệu luôn vào thẳng
// status 'pending_editor', source 'agent_import' — người dùng tự kiểm duyệt thủ công sau.
//
// Cách dùng: seedimport <manifest.json> [--base-dir <dir chứa file đã tải>]
// manifest.json là 1 JSON array các ManifestItem (xem struct dưới).
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"dev1002-api-center/core-api/internal/config"
	"dev1002-api-center/core-api/internal/cryptoutil"
	"dev1002-api-center/core-api/internal/database"
	"dev1002-api-center/core-api/internal/storage"
)

const appCode = "tramtailieu247"

// ManifestItem là 1 tài liệu agent đã crawl được: đã tải file thật về máy (FilePath),
// kèm metadata để map đúng vào taxonomy và bảng documents.
type ManifestItem struct {
	Title            string   `json:"title"`
	Description      string   `json:"description"`
	LevelSlug        string   `json:"level_slug"`         // slug taxonomy level=1: tieu-hoc|thcs|thpt|dai-hoc
	SubjectSlug      string   `json:"subject_slug"`       // slug taxonomy level=2, con của LevelSlug
	DocumentTypeSlug string   `json:"document_type_slug"` // slug taxonomy level=3 (dùng chung): de-thi|de-cuong-on-tap|giao-an|bai-giang|tai-lieu-tham-khao
	SchoolYear       string   `json:"school_year"`
	HasAnswer        bool     `json:"has_answer"`
	FilePath         string   `json:"file_path"` // đường dẫn file đã tải về local (tuyệt đối, hoặc tương đối theo --base-dir)
	SourceName       string   `json:"source_name"`
	SourceURL        string   `json:"source_url"`
	Tags             []string `json:"tags"`
	CopyrightRisk    string   `json:"copyright_risk"` // "low"|"medium"|"high" — agent tự đánh giá, optional
}

type ResultItem struct {
	SourceURL  string `json:"source_url"`
	Status     string `json:"status"` // imported | skipped_duplicate | skipped_missing_file | error
	DocumentID string `json:"document_id,omitempty"`
	Error      string `json:"error,omitempty"`
}

var allowedExtToContentType = map[string]string{
	".pdf":  "application/pdf",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".webp": "image/webp",
}

func main() {
	baseDir := flag.String("base-dir", "", "thư mục gốc để resolve file_path tương đối trong manifest")
	flag.Parse()
	if flag.NArg() < 1 {
		log.Fatal("usage: seedimport <manifest.json> [--base-dir <dir>]")
	}
	manifestPath := flag.Arg(0)

	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		log.Fatalf("read manifest: %v", err)
	}
	var items []ManifestItem
	if err := json.Unmarshal(raw, &items); err != nil {
		log.Fatalf("parse manifest: %v", err)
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

	enc, err := cryptoutil.NewEncryptor(cfg.SecretEncryptionKey)
	if err != nil {
		log.Fatalf("encryptor: %v", err)
	}
	storageStore := storage.NewStore(db, enc)
	set, err := storageStore.Load(ctx)
	if err != nil {
		log.Fatalf("load storage settings: %v", err)
	}

	schema := database.SchemaName(appCode)
	results := make([]ResultItem, 0, len(items))

	for _, item := range items {
		res := importOne(ctx, db, schema, set, *baseDir, item)
		results = append(results, res)
		b, _ := json.Marshal(res)
		fmt.Println(string(b))
	}

	imported, skippedDup, skippedMissing, failed := 0, 0, 0, 0
	for _, r := range results {
		switch r.Status {
		case "imported":
			imported++
		case "skipped_duplicate":
			skippedDup++
		case "skipped_missing_file":
			skippedMissing++
		case "error":
			failed++
		}
	}
	log.Printf("=== seedimport done: total=%d imported=%d skipped_duplicate=%d skipped_missing_file=%d error=%d",
		len(results), imported, skippedDup, skippedMissing, failed)
}

func importOne(ctx context.Context, db *database.DB, schema string, set *storage.Settings, baseDir string, item ManifestItem) ResultItem {
	res := ResultItem{SourceURL: item.SourceURL}

	filePath := item.FilePath
	if baseDir != "" && !filepath.IsAbs(filePath) {
		filePath = filepath.Join(baseDir, filePath)
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		res.Status = "skipped_missing_file"
		res.Error = err.Error()
		return res
	}

	ext := strings.ToLower(filepath.Ext(filePath))
	if _, ok := allowedExtToContentType[ext]; !ok {
		res.Status = "error"
		res.Error = fmt.Sprintf("định dạng file không được hỗ trợ: %s", ext)
		return res
	}

	sum := sha256.Sum256(data)
	contentHash := hex.EncodeToString(sum[:])

	var docID string
	err = db.WithAppSchema(ctx, schema, func(tx pgx.Tx) error {
		levelID, lerr := resolveTaxonomyID(ctx, tx, item.LevelSlug, 1, "")
		if lerr != nil {
			return fmt.Errorf("level_slug %q: %w", item.LevelSlug, lerr)
		}
		// subject (level=2) phải lọc theo đúng parent_id = levelID: nhiều môn dùng CHUNG slug ở
		// nhiều bậc học khác nhau (toan, tieng-anh, vat-ly, hoa-hoc, sinh-hoc, ngu-van đều lặp lại
		// ở >=2 bậc) — không lọc theo parent sẽ ra nhầm subject của bậc học khác.
		subjectID, serr := resolveTaxonomyID(ctx, tx, item.SubjectSlug, 2, levelID)
		if serr != nil {
			return fmt.Errorf("subject_slug %q (level %q): %w", item.SubjectSlug, item.LevelSlug, serr)
		}
		docTypeID, derr := resolveTaxonomyID(ctx, tx, item.DocumentTypeSlug, 3, "")
		if derr != nil {
			return fmt.Errorf("document_type_slug %q: %w", item.DocumentTypeSlug, derr)
		}

		isDup, duperr := checkDuplicate(ctx, tx, item.Title, contentHash, levelID, subjectID, docTypeID)
		if duperr != nil {
			return duperr
		}
		if isDup {
			res.Status = "skipped_duplicate"
			return nil
		}

		r2Key := fmt.Sprintf("%simport/%d/%s%s", storage.AppFolderPrefix(appCode), time.Now().Year(), uuid.NewString(), ext)
		if perr := storage.PutObject(ctx, set, r2Key, data); perr != nil {
			return fmt.Errorf("put object: %w", perr)
		}

		// 1 segment sạch, KHÔNG chứa "/" — phải khớp cùng quy ước với documentSlug()
		// (d_documents_manage.go): GET_DOCUMENT_DETAIL so khớp slug theo đúng 1 segment path.
		slug := slugify(item.Title) + "-" + uuid.NewString()[:8]
		// Chữ HOA, khớp đúng enum DocumentFormat phía frontend (PDF/DOCX/PPTX/...) và cách
		// SEARCH_DOCUMENTS lọc theo "format" (xem fileFormatFromR2Key, d_documents_manage.go).
		fileFormat := strings.ToUpper(strings.TrimPrefix(ext, "."))
		row := tx.QueryRow(ctx, `
			INSERT INTO documents (slug, title, description, level_id, subject_id, document_type_id, school_year,
				has_answer, file_format, r2_key, source_name, source_url, tags, source, status, copyright_risk, content_hash)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,'agent_import','pending_editor',$14,$15)
			RETURNING id`,
			slug, item.Title, item.Description, levelID, subjectID, docTypeID,
			nullIfEmpty(item.SchoolYear), item.HasAnswer, fileFormat, r2Key,
			nullIfEmpty(item.SourceName), nullIfEmpty(item.SourceURL), item.Tags,
			nullIfEmpty(item.CopyrightRisk), contentHash)
		if serr := row.Scan(&docID); serr != nil {
			return fmt.Errorf("insert document: %w", serr)
		}
		res.Status = "imported"
		res.DocumentID = docID
		return nil
	})
	if err != nil {
		res.Status = "error"
		res.Error = err.Error()
	}
	return res
}

// resolveTaxonomyID tìm node theo slug+level, và khi parentID != "" (bắt buộc với level=2,
// vì nhiều môn dùng chung slug ở nhiều bậc học khác nhau) lọc thêm đúng parent_id.
func resolveTaxonomyID(ctx context.Context, tx pgx.Tx, slug string, level int, parentID string) (string, error) {
	var id string
	if parentID != "" {
		err := tx.QueryRow(ctx, `SELECT id FROM taxonomy_nodes WHERE slug = $1 AND level = $2 AND parent_id = $3`,
			slug, level, parentID).Scan(&id)
		return id, err
	}
	err := tx.QueryRow(ctx, `SELECT id FROM taxonomy_nodes WHERE slug = $1 AND level = $2`, slug, level).Scan(&id)
	return id, err
}

// duplicateIsDupThreshold của riêng seedimport (KHÁC với API K1/K3 công khai, vẫn giữ 0.6 trong
// k_import.go) — 0.6 khiến nhiều tài liệu thật, khác nhau nhưng tiêu đề gần giống (VD "Đề thi
// Tiếng Anh 12 - Đề 1/2/3...") bị coi là trùng oan khi seed hàng loạt. Người dùng đã xác nhận
// nâng ngưỡng này riêng cho seedimport, không đụng logic trùng lặp của gateway công khai.
const duplicateIsDupThreshold = 0.88

func checkDuplicate(ctx context.Context, tx pgx.Tx, title, contentHash, levelID, subjectID, docTypeID string) (bool, error) {
	var exactCount int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM documents WHERE content_hash = $1`, contentHash).Scan(&exactCount); err != nil {
		return false, err
	}
	if exactCount > 0 {
		return true, nil
	}

	var maxSim float64
	err := tx.QueryRow(ctx, `
		SELECT COALESCE(MAX(similarity(title, $1)), 0) FROM documents
		WHERE level_id = $2::uuid OR subject_id = $3::uuid OR document_type_id = $4::uuid`,
		title, levelID, subjectID, docTypeID).Scan(&maxSim)
	if err != nil {
		return false, err
	}
	return maxSim >= duplicateIsDupThreshold, nil
}

func nullIfEmpty(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}

var slugNonAlnumRegexCLI = strings.NewReplacer(" ", "-")

// slugify là bản rút gọn, KHÔNG xử lý dấu tiếng Việt (manifest do agent sinh ra nên tự
// agent chịu trách nhiệm đặt title/slug-friendly; để đơn giản hoá CLI seed, chỉ hạ thường,
// đổi khoảng trắng -> gạch ngang, loại ký tự không an toàn cho URL).
func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = slugNonAlnumRegexCLI.Replace(s)
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if out == "" {
		out = "tai-lieu"
	}
	return out
}
