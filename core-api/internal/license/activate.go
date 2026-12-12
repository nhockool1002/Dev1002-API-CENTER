package license

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

var (
	ErrKeyNotActivatable = errors.New("license key is revoked, expired, or exhausted")
	ErrDeviceSecret      = errors.New("generate device secret failed")
)

// GenerateKeyCode sinh 1 key code công khai dạng nhóm 4 ký tự hex viết hoa, dễ đọc/gõ tay
// khi phát hành thủ công (VD: giao cho khách qua email) — vd "A1B2-C3D4-E5F6-7890".
func GenerateKeyCode() (string, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate key code: %w", err)
	}
	hexStr := strings.ToUpper(hex.EncodeToString(buf))
	groups := make([]string, 0, 4)
	for i := 0; i < len(hexStr); i += 4 {
		groups = append(groups, hexStr[i:i+4])
	}
	return strings.Join(groups, "-"), nil
}

// canActivateKeyStatus trả về true nếu 1 key ở status cho phép kích hoạt thêm thiết bị —
// tách riêng thành hàm thuần (không cần DB) để unit test đầy đủ các nhánh trạng thái.
func canActivateKeyStatus(status string) bool {
	return status == KeyStatusUnused || status == KeyStatusActive
}

// isKeyExpired kiểm tra hạn dùng của key tại thời điểm `now` — thuần logic, test được độc
// lập với DB. expiresAt == nil nghĩa là chưa có hạn (key one-time chưa kích hoạt lần nào,
// hoặc plan không giới hạn thời gian).
func isKeyExpired(expiresAt *time.Time, now time.Time) bool {
	return expiresAt != nil && now.After(*expiresAt)
}

// computeKeyExpiry tính expires_at khi kích hoạt key dựa trên duration_days của plan —
// thuần logic, test được độc lập với DB. durationDays == nil nghĩa là không có hạn (vĩnh viễn).
func computeKeyExpiry(durationDays *int, from time.Time) *time.Time {
	if durationDays == nil {
		return nil
	}
	exp := from.AddDate(0, 0, *durationDays)
	return &exp
}

// ActivateKey kích hoạt 1 thiết bị cho license key, enforce max_activations bằng UPDATE có
// điều kiện trong Transaction (cùng kỹ thuật safe-decrement đang dùng cho items.stock ở
// Motobrawl shop.go: `WHERE active_activations < max_activations`), sinh device_secret
// ngẫu nhiên riêng cho thiết bị đó và mã hoá trước khi lưu (cryptoutil.Encryptor — không
// bao giờ lưu plaintext).
func (s *Store) ActivateKey(ctx context.Context, keyCode, deviceID string) (*Activation, error) {
	deviceSecret, err := randomNonce()
	if err != nil {
		return nil, ErrDeviceSecret
	}
	encSecret, err := s.encryptor.Encrypt(deviceSecret)
	if err != nil {
		return nil, fmt.Errorf("encrypt device secret: %w", err)
	}

	var activation Activation
	err = s.db.WithTx(ctx, func(tx pgx.Tx) error {
		var status string
		var expiresAt *time.Time
		var durationDays *int
		row := tx.QueryRow(ctx, `
			SELECT k.status, k.expires_at, p.duration_days
			FROM core.license_keys k JOIN core.license_plans p ON p.id = k.plan_id
			WHERE k.key_code = $1 FOR UPDATE OF k`, keyCode)
		if err := row.Scan(&status, &expiresAt, &durationDays); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrKeyNotFound
			}
			return fmt.Errorf("lookup key: %w", err)
		}
		if !canActivateKeyStatus(status) || isKeyExpired(expiresAt, time.Now()) {
			return ErrKeyNotActivatable
		}

		// Thiết bị đã kích hoạt key này trước đó (còn hiệu lực) -> coi như idempotent, trả
		// về activation hiện có thay vì tạo bản ghi trùng / tính thêm 1 slot.
		var existingID string
		existingErr := tx.QueryRow(ctx, `
			SELECT id FROM core.license_activations
			WHERE license_key_id = (SELECT id FROM core.license_keys WHERE key_code = $1) AND device_id = $2 AND deactivated_at IS NULL`,
			keyCode, deviceID).Scan(&existingID)
		if existingErr == nil {
			row := tx.QueryRow(ctx, `
				SELECT id, license_key_id, device_id, activated_at, last_verified_at, deactivated_at
				FROM core.license_activations WHERE id = $1`, existingID)
			return row.Scan(&activation.ID, &activation.LicenseKeyID, &activation.DeviceID, &activation.ActivatedAt, &activation.LastVerifiedAt, &activation.DeactivatedAt)
		}

		var keyID string
		var newExpiresAt *time.Time
		if status == KeyStatusUnused {
			newExpiresAt = computeKeyExpiry(durationDays, time.Now())
		} else {
			newExpiresAt = expiresAt
		}
		updateRow := tx.QueryRow(ctx, `
			UPDATE core.license_keys
			SET active_activations = active_activations + 1,
			    status = 'active',
			    activated_at = COALESCE(activated_at, NOW()),
			    expires_at = $2
			WHERE key_code = $1 AND active_activations < max_activations
			RETURNING id`, keyCode, newExpiresAt)
		if err := updateRow.Scan(&keyID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrKeyNotActivatable
			}
			return fmt.Errorf("increment activation: %w", err)
		}

		insertRow := tx.QueryRow(ctx, `
			INSERT INTO core.license_activations (license_key_id, device_id, device_secret)
			VALUES ($1, $2, $3)
			RETURNING id, license_key_id, device_id, activated_at, last_verified_at, deactivated_at`,
			keyID, deviceID, encSecret)
		return insertRow.Scan(&activation.ID, &activation.LicenseKeyID, &activation.DeviceID, &activation.ActivatedAt, &activation.LastVerifiedAt, &activation.DeactivatedAt)
	})
	if err != nil {
		return nil, err
	}
	return &activation, nil
}
