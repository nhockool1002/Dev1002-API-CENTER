// Package storage quản lý kết nối Cloudflare R2 (S3-compatible) dùng chung cho
// toàn hệ thống. Mỗi ứng dụng (app_code) sở hữu một folder/prefix riêng bên trong
// cùng một bucket — cô lập ở tầng lưu trữ file, song song với cô lập PostgreSQL Schema.
package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
	"github.com/jackc/pgx/v5"

	"dev1002-api-center/core-api/internal/cryptoutil"
	"dev1002-api-center/core-api/internal/database"
)

// Settings là cấu hình R2 đã giải mã, sẵn sàng dùng để dựng S3 Client.
type Settings struct {
	Provider        string
	AccountID       string
	AccessKeyID     string
	SecretAccessKey string
	Bucket          string
	PublicBaseURL   string
	UpdatedBy       string
	UpdatedAt       time.Time
}

// Masked trả về bản sao ẩn Secret Access Key, dùng để hiển thị trên Admin Dashboard.
func (s Settings) Masked() map[string]interface{} {
	masked := "••••••••••••"
	if s.SecretAccessKey == "" {
		masked = ""
	}
	return map[string]interface{}{
		"provider":          s.Provider,
		"account_id":        s.AccountID,
		"access_key_id":     s.AccessKeyID,
		"secret_configured": s.SecretAccessKey != "",
		"secret_masked":     masked,
		"bucket":            s.Bucket,
		"public_base_url":   s.PublicBaseURL,
		"updated_by":        s.UpdatedBy,
		"updated_at":        s.UpdatedAt,
		"endpoint":          Endpoint(s.AccountID),
	}
}

func Endpoint(accountID string) string {
	return fmt.Sprintf("https://%s.r2.cloudflarestorage.com", accountID)
}

var ErrNotConfigured = errors.New("storage not configured")

type Store struct {
	db  *database.DB
	enc *cryptoutil.Encryptor
}

func NewStore(db *database.DB, enc *cryptoutil.Encryptor) *Store {
	return &Store{db: db, enc: enc}
}

// querier là phần chung giữa *pgxpool.Pool và pgx.Tx mà loadWith cần — cho phép LoadTx chạy
// truy vấn qua transaction của request thay vì luôn xin 1 connection riêng từ s.db.Pool.
type querier interface {
	QueryRow(ctx context.Context, sql string, args ...interface{}) pgx.Row
}

// Load đọc cấu hình R2 hiện tại (đã giải mã secret). Trả ErrNotConfigured nếu chưa thiết lập.
// Xin 1 connection riêng từ pool — chỉ dùng khi KHÔNG có transaction request nào đang mở (vd.
// job nền, CLI). Trong 1 Handler đã có tx (mọi request APP_SIGN), dùng LoadTx thay vì hàm này:
// gọi Load() trong lúc tx đang mở giữ 2 connection cùng lúc cho 1 request — dưới tải cao có thể
// khiến cả pool bị chiếm hết bởi các tx đang chờ xin thêm connection, gây treo toàn bộ API (sự
// cố 05:09-05:22 UTC 2026-12-25, GET_APP_CONFIG/GET_BOUNDARY_PACK, xem issue stamppaapp#9).
func (s *Store) Load(ctx context.Context) (*Settings, error) {
	return s.loadWith(ctx, s.db.Pool)
}

// LoadTx giống Load nhưng chạy truy vấn qua tx của request đang mở thay vì xin thêm 1
// connection mới từ pool — tránh lỗi đã gây sự cố treo API ở Load (xem ghi chú trên).
func (s *Store) LoadTx(ctx context.Context, tx pgx.Tx) (*Settings, error) {
	return s.loadWith(ctx, tx)
}

func (s *Store) loadWith(ctx context.Context, q querier) (*Settings, error) {
	row := q.QueryRow(ctx, `
		SELECT provider, account_id, access_key_id, secret_access_key, bucket,
		       COALESCE(public_base_url,''), COALESCE(updated_by,''), updated_at
		FROM core.storage_settings WHERE id = 1`)

	var out Settings
	var encSecret string
	if err := row.Scan(&out.Provider, &out.AccountID, &out.AccessKeyID, &encSecret, &out.Bucket,
		&out.PublicBaseURL, &out.UpdatedBy, &out.UpdatedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotConfigured
		}
		return nil, fmt.Errorf("query storage_settings: %w", err)
	}
	plain, err := s.enc.Decrypt(encSecret)
	if err != nil {
		return nil, fmt.Errorf("decrypt secret_access_key: %w", err)
	}
	out.SecretAccessKey = plain
	return &out, nil
}

// SaveInput là dữ liệu nhận từ Admin Dashboard. SecretAccessKey rỗng nghĩa là
// "giữ nguyên khóa cũ" (không bắt admin nhập lại secret mỗi lần chỉnh sửa trường khác).
type SaveInput struct {
	AccountID       string
	AccessKeyID     string
	SecretAccessKey string
	Bucket          string
	PublicBaseURL   string
	UpdatedBy       string
}

func (s *Store) Save(ctx context.Context, in SaveInput) error {
	encSecret := ""
	if in.SecretAccessKey != "" {
		enc, err := s.enc.Encrypt(in.SecretAccessKey)
		if err != nil {
			return fmt.Errorf("encrypt secret_access_key: %w", err)
		}
		encSecret = enc
	}

	var cmd string
	var args []interface{}
	if encSecret == "" {
		// Giữ nguyên secret_access_key hiện có (yêu cầu đã có cấu hình từ trước).
		cmd = `
			UPDATE core.storage_settings SET
				provider = 'r2', account_id = $1, access_key_id = $2, bucket = $3,
				public_base_url = NULLIF($4,''), updated_by = $5, updated_at = NOW()
			WHERE id = 1`
		args = []interface{}{in.AccountID, in.AccessKeyID, in.Bucket, in.PublicBaseURL, in.UpdatedBy}
	} else {
		cmd = `
			INSERT INTO core.storage_settings (id, provider, account_id, access_key_id, secret_access_key, bucket, public_base_url, updated_by)
			VALUES (1, 'r2', $1, $2, $3, $4, NULLIF($5,''), $6)
			ON CONFLICT (id) DO UPDATE SET
				provider = 'r2', account_id = $1, access_key_id = $2, secret_access_key = $3,
				bucket = $4, public_base_url = NULLIF($5,''), updated_by = $6, updated_at = NOW()`
		args = []interface{}{in.AccountID, in.AccessKeyID, encSecret, in.Bucket, in.PublicBaseURL, in.UpdatedBy}
	}

	tag, err := s.db.Pool.Exec(ctx, cmd, args...)
	if err != nil {
		return fmt.Errorf("save storage_settings: %w", err)
	}
	if encSecret == "" && tag.RowsAffected() == 0 {
		return ErrNotConfigured
	}
	return nil
}

// NewClient dựng S3 Client (AWS SDK v2) trỏ vào endpoint R2 theo account_id.
func NewClient(ctx context.Context, set *Settings) (*s3.Client, error) {
	cfg, err := awsconfig.LoadDefaultConfig(ctx,
		awsconfig.WithRegion("auto"),
		awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(set.AccessKeyID, set.SecretAccessKey, "")),
	)
	if err != nil {
		return nil, fmt.Errorf("load aws config: %w", err)
	}
	endpoint := Endpoint(set.AccountID)
	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(endpoint)
		o.UsePathStyle = true
	})
	return client, nil
}

// TestConnection xác minh bucket tồn tại và khóa truy cập hợp lệ (HeadBucket thật).
func TestConnection(ctx context.Context, set *Settings) error {
	client, err := NewClient(ctx, set)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, err = client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(set.Bucket)})
	if err != nil {
		return fmt.Errorf("không truy cập được bucket %q: %w", set.Bucket, err)
	}
	return nil
}

// AppFolderPrefix trả về tiền tố (folder ảo) riêng của một ứng dụng bên trong bucket dùng chung.
func AppFolderPrefix(appCode string) string {
	return appCode + "/"
}

// EnsureAppFolder tạo 1 object rỗng {app_code}/.keep để folder hiển thị ngay trong R2
// Dashboard dù chưa có file nào (S3/R2 không có khái niệm "folder" thật sự).
func EnsureAppFolder(ctx context.Context, set *Settings, appCode string) error {
	client, err := NewClient(ctx, set)
	if err != nil {
		return err
	}
	key := AppFolderPrefix(appCode) + ".keep"
	_, err = client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(set.Bucket),
		Key:    aws.String(key),
		Body:   strings.NewReader(""),
	})
	return err
}

type ObjectInfo struct {
	Key          string    `json:"key"`
	SizeBytes    int64     `json:"size_bytes"`
	LastModified time.Time `json:"last_modified"`
}

// ListAppFiles liệt kê tối đa 500 object nằm trong folder riêng của app_code.
func ListAppFiles(ctx context.Context, set *Settings, appCode string) ([]ObjectInfo, error) {
	client, err := NewClient(ctx, set)
	if err != nil {
		return nil, err
	}
	out, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
		Bucket:  aws.String(set.Bucket),
		Prefix:  aws.String(AppFolderPrefix(appCode)),
		MaxKeys: aws.Int32(500),
	})
	if err != nil {
		return nil, fmt.Errorf("list objects: %w", err)
	}
	items := make([]ObjectInfo, 0, len(out.Contents))
	for _, obj := range out.Contents {
		key := aws.ToString(obj.Key)
		if strings.HasSuffix(key, "/.keep") {
			continue
		}
		items = append(items, ObjectInfo{
			Key:          key,
			SizeBytes:    aws.ToInt64(obj.Size),
			LastModified: aws.ToTime(obj.LastModified),
		})
	}
	return items, nil
}

// GetAppStorageUsage quét toàn bộ (phân trang qua ContinuationToken, không giới hạn 500
// như ListAppFiles) object trong folder riêng của app_code để tính đúng tổng dung lượng —
// dùng cho ước tính chi phí R2 hàng tháng, nơi một app có thể có hơn 500 file.
func GetAppStorageUsage(ctx context.Context, set *Settings, appCode string) (totalBytes int64, objectCount int, err error) {
	client, err := NewClient(ctx, set)
	if err != nil {
		return 0, 0, err
	}
	prefix := AppFolderPrefix(appCode)
	var token *string
	for {
		out, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
			Bucket:            aws.String(set.Bucket),
			Prefix:            aws.String(prefix),
			ContinuationToken: token,
		})
		if err != nil {
			return 0, 0, fmt.Errorf("list objects: %w", err)
		}
		for _, obj := range out.Contents {
			if strings.HasSuffix(aws.ToString(obj.Key), "/.keep") {
				continue
			}
			totalBytes += aws.ToInt64(obj.Size)
			objectCount++
		}
		if !aws.ToBool(out.IsTruncated) || out.NextContinuationToken == nil {
			break
		}
		token = out.NextContinuationToken
	}
	return totalBytes, objectCount, nil
}

// ErrObjectNotFound báo object không tồn tại trong bucket (key sai hoặc chưa từng được ghi).
var ErrObjectNotFound = errors.New("object not found")

// GetObject tải nguyên văn nội dung 1 object theo key đầy đủ (thường bắt đầu bằng
// "{app_code}/..."). Trả ErrObjectNotFound nếu key chưa tồn tại — dùng để phân biệt
// "chưa có dữ liệu" (business-as-usual) với lỗi kết nối thật sự.
func GetObject(ctx context.Context, set *Settings, key string) ([]byte, time.Time, error) {
	client, err := NewClient(ctx, set)
	if err != nil {
		return nil, time.Time{}, err
	}
	out, err := client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(set.Bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		var noSuchKey *types.NoSuchKey
		if errors.As(err, &noSuchKey) {
			return nil, time.Time{}, ErrObjectNotFound
		}
		return nil, time.Time{}, fmt.Errorf("get object %q: %w", key, err)
	}
	defer out.Body.Close()
	data, err := io.ReadAll(out.Body)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("read object body %q: %w", key, err)
	}
	lastModified := time.Time{}
	if out.LastModified != nil {
		lastModified = *out.LastModified
	}
	return data, lastModified, nil
}

// PutObject ghi đè (hoặc tạo mới) 1 object theo key đầy đủ bên trong bucket dùng chung.
// Không khai Content-Type (R2 mặc định trả application/octet-stream) — dùng
// PutObjectWithContentType khi cần trình duyệt/app hiển thị đúng loại file (ảnh, SVG...).
func PutObject(ctx context.Context, set *Settings, key string, data []byte) error {
	return PutObjectWithContentType(ctx, set, key, data, "")
}

// PutObjectWithContentType giống PutObject nhưng khai rõ Content-Type trả về khi GET object
// (ví dụ "image/svg+xml" cho ảnh con dấu — xem issue #4 mục 7 trên stamppaapp, R2 mặc định trả
// application/octet-stream nếu không khai, khiến app/trình duyệt tải file thay vì hiển thị ảnh).
func PutObjectWithContentType(ctx context.Context, set *Settings, key string, data []byte, contentType string) error {
	client, err := NewClient(ctx, set)
	if err != nil {
		return err
	}
	input := &s3.PutObjectInput{
		Bucket: aws.String(set.Bucket),
		Key:    aws.String(key),
		Body:   bytes.NewReader(data),
	}
	if contentType != "" {
		input.ContentType = aws.String(contentType)
	}
	_, err = client.PutObject(ctx, input)
	if err != nil {
		return fmt.Errorf("put object %q: %w", key, err)
	}
	return nil
}

// PresignPutObject tạo URL tạm thời (presigned PUT) để client tự upload file thẳng lên R2,
// không qua app server (tránh double-hop băng thông cho file lớn/nhiều file cùng lúc).
// Client phải PUT đúng key này, với đúng Content-Type đã khai báo lúc xin presigned URL.
func PresignPutObject(ctx context.Context, set *Settings, key, contentType string, expiresIn time.Duration) (string, error) {
	client, err := NewClient(ctx, set)
	if err != nil {
		return "", err
	}
	presignClient := s3.NewPresignClient(client)
	req, err := presignClient.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(set.Bucket),
		Key:         aws.String(key),
		ContentType: aws.String(contentType),
	}, s3.WithPresignExpires(expiresIn))
	if err != nil {
		return "", fmt.Errorf("presign put object %q: %w", key, err)
	}
	return req.URL, nil
}

// PresignGetObject tạo URL tải tạm thời (presigned GET) cho 1 object riêng tư trong bucket
// dùng chung — dùng khi cần phát link tải có thời hạn thay vì public-read vĩnh viễn.
func PresignGetObject(ctx context.Context, set *Settings, key string, expiresIn time.Duration) (string, error) {
	client, err := NewClient(ctx, set)
	if err != nil {
		return "", err
	}
	presignClient := s3.NewPresignClient(client)
	req, err := presignClient.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(set.Bucket),
		Key:    aws.String(key),
	}, s3.WithPresignExpires(expiresIn))
	if err != nil {
		return "", fmt.Errorf("presign get object %q: %w", key, err)
	}
	return req.URL, nil
}

// HeadObject kiểm tra 1 object có thực sự tồn tại trong bucket chưa (dùng để xác minh
// client đã PUT xong file lên presigned URL trước khi tạo record phụ thuộc vào nó).
func HeadObject(ctx context.Context, set *Settings, key string) (bool, error) {
	client, err := NewClient(ctx, set)
	if err != nil {
		return false, err
	}
	_, err = client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(set.Bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		var notFound *types.NotFound
		if errors.As(err, &notFound) {
			return false, nil
		}
		var apiErr smithy.APIError
		// R2 trả lỗi chung "NotFound" (status 404) không luôn map đúng vào types.NotFound
		// của SDK tùy phiên bản — kiểm tra thêm theo mã lỗi API để không coi nhầm lỗi
		// kết nối thật (hết hạn khóa, bucket sai...) thành "chưa upload".
		if errors.As(err, &apiErr) && (apiErr.ErrorCode() == "NotFound" || apiErr.ErrorCode() == "404") {
			return false, nil
		}
		return false, fmt.Errorf("head object %q: %w", key, err)
	}
	return true, nil
}

// DeleteObject xoá vĩnh viễn 1 object theo key đầy đủ bên trong bucket dùng chung.
// R2/S3 trả về thành công cho key không tồn tại (idempotent), nên hàm này không
// phân biệt "đã xoá" với "chưa từng tồn tại".
func DeleteObject(ctx context.Context, set *Settings, key string) error {
	client, err := NewClient(ctx, set)
	if err != nil {
		return err
	}
	_, err = client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(set.Bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return fmt.Errorf("delete object %q: %w", key, err)
	}
	return nil
}
