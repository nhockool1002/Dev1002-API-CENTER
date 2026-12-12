package license

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// entitlementTokenTTL là thời hạn sống ngắn của Entitlement Token (anti-piracy: app phải
// gọi lại Verify thường xuyên thay vì cache quyền truy cập dài hạn phía client).
const entitlementTokenTTL = 30 * time.Minute

var ErrTokenInvalid = errors.New("entitlement token invalid or expired")

// deriveSigningKey tách khóa ký Entitlement Token khỏi khóa mã hoá AES (SECRET_ENCRYPTION_KEY)
// bằng domain separation (HMAC trên 1 hằng số cố định) — tránh dùng chung 1 khóa thô cho
// hai mục đích mật mã khác nhau (AES-GCM vs HMAC) dù cả hai đều bắt nguồn từ cùng secret.
func deriveSigningKey(secret string) []byte {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("dev1002-license-entitlement-token-v1"))
	return mac.Sum(nil)
}

func signToken(key []byte, payload EntitlementToken) (string, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("marshal entitlement token: %w", err)
	}
	encodedPayload := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(encodedPayload))
	sig := hex.EncodeToString(mac.Sum(nil))
	return encodedPayload + "." + sig, nil
}

func verifyToken(key []byte, token string) (*EntitlementToken, error) {
	dot := -1
	for i := len(token) - 1; i >= 0; i-- {
		if token[i] == '.' {
			dot = i
			break
		}
	}
	if dot < 0 {
		return nil, ErrTokenInvalid
	}
	encodedPayload, sig := token[:dot], token[dot+1:]

	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(encodedPayload))
	expected := hex.EncodeToString(mac.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(expected), []byte(sig)) != 1 {
		return nil, ErrTokenInvalid
	}

	raw, err := base64.RawURLEncoding.DecodeString(encodedPayload)
	if err != nil {
		return nil, ErrTokenInvalid
	}
	var payload EntitlementToken
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, ErrTokenInvalid
	}
	if time.Now().Unix() > payload.ExpiresAt {
		return nil, ErrTokenInvalid
	}
	return &payload, nil
}

func randomNonce() (string, error) {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
