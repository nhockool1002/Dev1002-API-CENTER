package license

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"

	"dev1002-api-center/core-api/internal/cryptoutil"
	"dev1002-api-center/core-api/internal/database"
)

var (
	ErrPlanNotFound = errors.New("license plan not found")
	ErrKeyNotFound  = errors.New("license key not found")
	ErrSubNotFound  = errors.New("license subscription not found")
)

// Store gom toàn bộ truy cập dữ liệu + cache cho hệ thống License/Entitlement, theo đúng
// mô hình workspaces.AppStore: PostgreSQL (core schema) là nguồn sự thật, Redis cache-aside
// cho riêng kết quả Verify (xem verify.go), cryptoutil.Encryptor mã hoá device_secret.
type Store struct {
	db         *database.DB
	redis      *redis.Client
	encryptor  *cryptoutil.Encryptor
	signingKey []byte
}

// NewStore khởi tạo Store. signingSecret dùng để dẫn xuất khóa HMAC ký Entitlement Token
// (xem deriveSigningKey) — truyền cfg.SecretEncryptionKey (secret đã bắt buộc có sẵn,
// không cần thêm biến môi trường mới cho giai đoạn này).
func NewStore(db *database.DB, rdb *redis.Client, enc *cryptoutil.Encryptor, signingSecret string) *Store {
	return &Store{db: db, redis: rdb, encryptor: enc, signingKey: deriveSigningKey(signingSecret)}
}

// ---------- Plans ----------

type CreatePlanInput struct {
	AppCode      string
	PlanCode     string
	Name         string
	Type         string
	MaxDevices   int
	DurationDays *int
	FeatureFlags map[string]interface{}
}

func (s *Store) CreatePlan(ctx context.Context, in CreatePlanInput) (*Plan, error) {
	flags, err := json.Marshal(in.FeatureFlags)
	if err != nil {
		return nil, fmt.Errorf("marshal feature_flags: %w", err)
	}
	row := s.db.Pool.QueryRow(ctx, `
		INSERT INTO core.license_plans (app_code, plan_code, name, type, max_devices, duration_days, feature_flags)
		VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb)
		RETURNING id, app_code, plan_code, name, type, max_devices, duration_days, feature_flags, is_active, created_at`,
		in.AppCode, in.PlanCode, in.Name, in.Type, in.MaxDevices, in.DurationDays, string(flags))
	return scanPlan(row)
}

func (s *Store) ListPlans(ctx context.Context, appCode string) ([]Plan, error) {
	rows, err := s.db.Pool.Query(ctx, `
		SELECT id, app_code, plan_code, name, type, max_devices, duration_days, feature_flags, is_active, created_at
		FROM core.license_plans WHERE app_code = $1 ORDER BY created_at DESC`, appCode)
	if err != nil {
		return nil, fmt.Errorf("list plans: %w", err)
	}
	defer rows.Close()

	plans := []Plan{}
	for rows.Next() {
		p, err := scanPlanRow(rows)
		if err != nil {
			return nil, err
		}
		plans = append(plans, *p)
	}
	return plans, nil
}

func (s *Store) GetPlan(ctx context.Context, planID string) (*Plan, error) {
	row := s.db.Pool.QueryRow(ctx, `
		SELECT id, app_code, plan_code, name, type, max_devices, duration_days, feature_flags, is_active, created_at
		FROM core.license_plans WHERE id = $1`, planID)
	return scanPlan(row)
}

func (s *Store) SetPlanActive(ctx context.Context, planID string, isActive bool) error {
	tag, err := s.db.Pool.Exec(ctx, `UPDATE core.license_plans SET is_active = $1 WHERE id = $2`, isActive, planID)
	if err != nil {
		return fmt.Errorf("update plan: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrPlanNotFound
	}
	return nil
}

func scanPlan(row pgx.Row) (*Plan, error) {
	var p Plan
	var flagsRaw []byte
	if err := row.Scan(&p.ID, &p.AppCode, &p.PlanCode, &p.Name, &p.Type, &p.MaxDevices, &p.DurationDays, &flagsRaw, &p.IsActive, &p.CreatedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrPlanNotFound
		}
		return nil, fmt.Errorf("scan plan: %w", err)
	}
	if err := json.Unmarshal(flagsRaw, &p.FeatureFlags); err != nil {
		p.FeatureFlags = map[string]interface{}{}
	}
	return &p, nil
}

func scanPlanRow(rows pgx.Rows) (*Plan, error) {
	var p Plan
	var flagsRaw []byte
	if err := rows.Scan(&p.ID, &p.AppCode, &p.PlanCode, &p.Name, &p.Type, &p.MaxDevices, &p.DurationDays, &flagsRaw, &p.IsActive, &p.CreatedAt); err != nil {
		return nil, fmt.Errorf("scan plan row: %w", err)
	}
	if err := json.Unmarshal(flagsRaw, &p.FeatureFlags); err != nil {
		p.FeatureFlags = map[string]interface{}{}
	}
	return &p, nil
}

// ---------- Keys ----------

type KeyFilter struct {
	AppCode string
	Status  string // rỗng = mọi trạng thái
	Search  string // khớp key_code hoặc issued_to_user_id (ILIKE)
	Page    int
	Limit   int
}

const keyColumns = `id, plan_id, app_code, key_code, status, max_activations, active_activations, issued_to_user_id, created_at, activated_at, expires_at, revoked_at, revoked_reason`

func (s *Store) ListKeys(ctx context.Context, f KeyFilter) ([]Key, int, error) {
	if f.Page < 1 {
		f.Page = 1
	}
	if f.Limit < 1 || f.Limit > 200 {
		f.Limit = 50
	}
	where := "WHERE app_code = $1"
	args := []interface{}{f.AppCode}
	if f.Status != "" {
		args = append(args, f.Status)
		where += fmt.Sprintf(" AND status = $%d", len(args))
	}
	if f.Search != "" {
		args = append(args, "%"+f.Search+"%")
		where += fmt.Sprintf(" AND (key_code ILIKE $%d OR issued_to_user_id ILIKE $%d)", len(args), len(args))
	}

	var total int
	if err := s.db.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM core.license_keys "+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count keys: %w", err)
	}

	args = append(args, f.Limit, (f.Page-1)*f.Limit)
	rows, err := s.db.Pool.Query(ctx, fmt.Sprintf(
		"SELECT %s FROM core.license_keys %s ORDER BY created_at DESC LIMIT $%d OFFSET $%d",
		keyColumns, where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, fmt.Errorf("list keys: %w", err)
	}
	defer rows.Close()

	keys := []Key{}
	for rows.Next() {
		k, err := scanKeyRow(rows)
		if err != nil {
			return nil, 0, err
		}
		keys = append(keys, *k)
	}
	return keys, total, nil
}

func (s *Store) GetKeyByCode(ctx context.Context, keyCode string) (*Key, error) {
	row := s.db.Pool.QueryRow(ctx, "SELECT "+keyColumns+" FROM core.license_keys WHERE key_code = $1", keyCode)
	return scanKey(row)
}

// IssueKeys sinh `count` key mới cho 1 plan — dùng cho phát hành theo lô (batch) từ CMS.
func (s *Store) IssueKeys(ctx context.Context, planID string, count, maxActivations int, issuedToUserID *string) ([]Key, error) {
	plan, err := s.GetPlan(ctx, planID)
	if err != nil {
		return nil, err
	}
	if count < 1 || count > 1000 {
		return nil, fmt.Errorf("count phải trong khoảng 1-1000")
	}
	if maxActivations < 1 {
		maxActivations = plan.MaxDevices
	}

	issued := make([]Key, 0, count)
	err = s.db.WithTx(ctx, func(tx pgx.Tx) error {
		for i := 0; i < count; i++ {
			code, err := GenerateKeyCode()
			if err != nil {
				return err
			}
			row := tx.QueryRow(ctx, `
				INSERT INTO core.license_keys (plan_id, app_code, key_code, max_activations, issued_to_user_id)
				VALUES ($1,$2,$3,$4,$5)
				RETURNING `+keyColumns,
				plan.ID, plan.AppCode, code, maxActivations, issuedToUserID)
			k, err := scanKey(row)
			if err != nil {
				return err
			}
			issued = append(issued, *k)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("issue keys: %w", err)
	}
	return issued, nil
}

// RevokeKey hủy 1 key (status=revoked) kèm lý do. Gọi Invalidate ở tầng admin handler sau
// khi revoke để request Verify kế tiếp không còn thấy cache cũ.
func (s *Store) RevokeKey(ctx context.Context, keyCode, reason string) error {
	var appCode string
	err := s.db.Pool.QueryRow(ctx, `
		UPDATE core.license_keys
		SET status = 'revoked', revoked_at = NOW(), revoked_reason = $2
		WHERE key_code = $1 AND status != 'revoked'
		RETURNING app_code`, keyCode, reason).Scan(&appCode)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrKeyNotFound
		}
		return fmt.Errorf("revoke key: %w", err)
	}
	s.Invalidate(ctx, appCode, keyCode)
	return nil
}

func scanKey(row pgx.Row) (*Key, error) {
	var k Key
	if err := row.Scan(&k.ID, &k.PlanID, &k.AppCode, &k.KeyCode, &k.Status, &k.MaxActivations, &k.ActiveActivations,
		&k.IssuedToUserID, &k.CreatedAt, &k.ActivatedAt, &k.ExpiresAt, &k.RevokedAt, &k.RevokedReason); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrKeyNotFound
		}
		return nil, fmt.Errorf("scan key: %w", err)
	}
	return &k, nil
}

func scanKeyRow(rows pgx.Rows) (*Key, error) {
	var k Key
	if err := rows.Scan(&k.ID, &k.PlanID, &k.AppCode, &k.KeyCode, &k.Status, &k.MaxActivations, &k.ActiveActivations,
		&k.IssuedToUserID, &k.CreatedAt, &k.ActivatedAt, &k.ExpiresAt, &k.RevokedAt, &k.RevokedReason); err != nil {
		return nil, fmt.Errorf("scan key row: %w", err)
	}
	return &k, nil
}

// ---------- Subscriptions ----------

type SubscriptionFilter struct {
	AppCode string
	UserID  string
	Status  string
	Page    int
	Limit   int
}

const subColumns = `id, app_code, user_id, plan_id, status, started_at, expires_at, auto_renew, COALESCE(source, ''), created_at`

func (s *Store) ListSubscriptions(ctx context.Context, f SubscriptionFilter) ([]Subscription, int, error) {
	if f.Page < 1 {
		f.Page = 1
	}
	if f.Limit < 1 || f.Limit > 200 {
		f.Limit = 50
	}
	where := "WHERE app_code = $1"
	args := []interface{}{f.AppCode}
	if f.UserID != "" {
		args = append(args, f.UserID)
		where += fmt.Sprintf(" AND user_id = $%d", len(args))
	}
	if f.Status != "" {
		args = append(args, f.Status)
		where += fmt.Sprintf(" AND status = $%d", len(args))
	}

	var total int
	if err := s.db.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM core.license_subscriptions "+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count subscriptions: %w", err)
	}

	args = append(args, f.Limit, (f.Page-1)*f.Limit)
	rows, err := s.db.Pool.Query(ctx, fmt.Sprintf(
		"SELECT %s FROM core.license_subscriptions %s ORDER BY created_at DESC LIMIT $%d OFFSET $%d",
		subColumns, where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, fmt.Errorf("list subscriptions: %w", err)
	}
	defer rows.Close()

	subs := []Subscription{}
	for rows.Next() {
		sub, err := scanSubRow(rows)
		if err != nil {
			return nil, 0, err
		}
		subs = append(subs, *sub)
	}
	return subs, total, nil
}

type CreateSubscriptionInput struct {
	AppCode   string
	UserID    string
	PlanID    string
	ExpiresAt *time.Time
	AutoRenew bool
	Source    string
}

// CreateSubscription tạo 1 subscription thủ công từ CMS (VD: khuyến mãi, hỗ trợ khách hàng).
func (s *Store) CreateSubscription(ctx context.Context, in CreateSubscriptionInput) (*Subscription, error) {
	if _, err := s.GetPlan(ctx, in.PlanID); err != nil {
		return nil, err
	}
	row := s.db.Pool.QueryRow(ctx, `
		INSERT INTO core.license_subscriptions (app_code, user_id, plan_id, expires_at, auto_renew, source)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,''))
		RETURNING `+subColumns,
		in.AppCode, in.UserID, in.PlanID, in.ExpiresAt, in.AutoRenew, in.Source)
	return scanSub(row)
}

// ExtendSubscription cộng thêm extraDays vào expires_at hiện tại (hoặc từ NOW() nếu chưa
// có hạn/đã hết hạn) và đưa trạng thái về active — dùng khi gia hạn/renew thủ công. Invalidate
// cache ngay để request Verify kế tiếp thấy hạn mới, không phải chờ hết TTL cache cũ.
func (s *Store) ExtendSubscription(ctx context.Context, id string, extraDays int) (*Subscription, error) {
	row := s.db.Pool.QueryRow(ctx, `
		UPDATE core.license_subscriptions
		SET expires_at = GREATEST(COALESCE(expires_at, NOW()), NOW()) + ($2 || ' days')::interval,
		    status = 'active'
		WHERE id = $1
		RETURNING `+subColumns,
		id, extraDays)
	sub, err := scanSub(row)
	if err != nil {
		return nil, err
	}
	s.Invalidate(ctx, sub.AppCode, sub.UserID)
	return sub, nil
}

// RevokeSubscription hủy 1 subscription (status=cancelled) kèm lý do; gọi Invalidate ở
// tầng admin handler sau khi revoke để request Verify kế tiếp không còn thấy cache cũ.
func (s *Store) RevokeSubscription(ctx context.Context, id, _ string) error {
	// Lý do hủy subscription được ghi vào audit log ở tầng admin handler; bảng
	// license_subscriptions không có cột revoked_reason riêng (khác license_keys).
	var appCode, userID string
	err := s.db.Pool.QueryRow(ctx, `
		UPDATE core.license_subscriptions SET status = 'cancelled' WHERE id = $1
		RETURNING app_code, user_id`, id).Scan(&appCode, &userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrSubNotFound
		}
		return fmt.Errorf("revoke subscription: %w", err)
	}
	s.Invalidate(ctx, appCode, userID)
	return nil
}

func (s *Store) GetSubscription(ctx context.Context, id string) (*Subscription, error) {
	row := s.db.Pool.QueryRow(ctx, "SELECT "+subColumns+" FROM core.license_subscriptions WHERE id = $1", id)
	return scanSub(row)
}

func scanSub(row pgx.Row) (*Subscription, error) {
	var sub Subscription
	if err := row.Scan(&sub.ID, &sub.AppCode, &sub.UserID, &sub.PlanID, &sub.Status, &sub.StartedAt, &sub.ExpiresAt, &sub.AutoRenew, &sub.Source, &sub.CreatedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrSubNotFound
		}
		return nil, fmt.Errorf("scan subscription: %w", err)
	}
	return &sub, nil
}

func scanSubRow(rows pgx.Rows) (*Subscription, error) {
	var sub Subscription
	if err := rows.Scan(&sub.ID, &sub.AppCode, &sub.UserID, &sub.PlanID, &sub.Status, &sub.StartedAt, &sub.ExpiresAt, &sub.AutoRenew, &sub.Source, &sub.CreatedAt); err != nil {
		return nil, fmt.Errorf("scan subscription row: %w", err)
	}
	return &sub, nil
}
