// Package cryptoutil gom các hàm mật mã dùng chung: AES-256-GCM để mã hóa
// app_secret lưu trong PostgreSQL, HMAC-SHA256 để ký/kiểm tra Chữ ký số của
// request (mục 5.3 Tài liệu Kiến trúc & Kỹ thuật), và sinh khóa ngẫu nhiên.
package cryptoutil

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
)

// Encryptor mã hóa/giải mã dữ liệu nhạy cảm bằng AES-256-GCM với khóa cố định
// (SECRET_ENCRYPTION_KEY). Dùng để lưu app_secret/secondary_secret ở trạng thái mã hóa.
type Encryptor struct {
	gcm cipher.AEAD
}

// NewEncryptor nhận khóa base64 (tối thiểu 32 byte sau khi decode -> AES-256).
func NewEncryptor(base64Key string) (*Encryptor, error) {
	key, err := decodeKey(base64Key)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("aes cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("gcm: %w", err)
	}
	return &Encryptor{gcm: gcm}, nil
}

func decodeKey(key string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(raw) < 32 {
		// Cho phép dùng trực tiếp chuỗi thô (padded/truncated) để dễ cấu hình ở môi trường dev.
		sum := sha256.Sum256([]byte(key))
		return sum[:], nil
	}
	return raw[:32], nil
}

func (e *Encryptor) Encrypt(plaintext string) (string, error) {
	nonce := make([]byte, e.gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ciphertext := e.gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(ciphertext), nil
}

func (e *Encryptor) Decrypt(encoded string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", fmt.Errorf("decode ciphertext: %w", err)
	}
	nonceSize := e.gcm.NonceSize()
	if len(raw) < nonceSize {
		return "", fmt.Errorf("ciphertext too short")
	}
	nonce, data := raw[:nonceSize], raw[nonceSize:]
	plaintext, err := e.gcm.Open(nil, nonce, data, nil)
	if err != nil {
		return "", fmt.Errorf("decrypt: %w", err)
	}
	return string(plaintext), nil
}

// GenerateAppID sinh X-App-ID công khai dạng app_live_{code}_{random}.
func GenerateAppID(appCode string) (string, error) {
	suffix, err := randomHex(8)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("app_live_%s_%s", appCode, suffix), nil
}

// GenerateAppSecret sinh App Secret ngẫu nhiên 256-bit dạng hex, dùng làm khóa HMAC-SHA256.
func GenerateAppSecret() (string, error) {
	return randomHex(32)
}

func randomHex(nBytes int) (string, error) {
	buf := make([]byte, nBytes)
	if _, err := io.ReadFull(rand.Reader, buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// SHA256Hex trả về mã băm SHA-256 dạng hex thường của dữ liệu (dùng cho Raw Body).
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// CanonicalString ghép 6 dòng theo đúng thứ tự mục 5.3: method, path, sorted query, timestamp, nonce, body hash.
func CanonicalString(method, path, sortedQuery, timestamp, nonce, bodySHA256Hex string) string {
	return method + "\n" + path + "\n" + sortedQuery + "\n" + timestamp + "\n" + nonce + "\n" + bodySHA256Hex
}

// RFC3986QueryEscape percent-encodes s identically to JavaScript's encodeURIComponent: every
// byte except the RFC 3986 unreserved set (A-Z a-z 0-9 - _ . ! ~ * ' ( )) becomes %XX — space
// included (-> %20, never '+'). Any party that builds a canonical string to sign/verify a
// request (gateway middleware, Admin Simulator, client SDKs) MUST use this exact escaping —
// Go's stdlib url.QueryEscape instead encodes space as '+' (application/x-www-form-urlencoded
// convention), which silently breaks HMAC verification for any query value containing a space
// while leaving space-free values (even non-ASCII ones) unaffected.
func RFC3986QueryEscape(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if isRFC3986Unreserved(c) {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func isRFC3986Unreserved(c byte) bool {
	switch {
	case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		return true
	}
	switch c {
	case '-', '_', '.', '!', '~', '*', '\'', '(', ')':
		return true
	}
	return false
}

// SignHMACSHA256 trả về chữ ký X-Signature dạng hex thường.
func SignHMACSHA256(appSecret, canonical string) string {
	mac := hmac.New(sha256.New, []byte(appSecret))
	mac.Write([]byte(canonical))
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyHMACSHA256 so sánh chữ ký theo constant-time để tránh timing attack.
func VerifyHMACSHA256(appSecret, canonical, signatureHex string) bool {
	expected := SignHMACSHA256(appSecret, canonical)
	return subtle.ConstantTimeCompare([]byte(expected), []byte(signatureHex)) == 1
}
