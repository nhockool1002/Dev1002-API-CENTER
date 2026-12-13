package stampaapp

import (
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// jwksCache là cache trong-tiến-trình cho bộ khoá công khai JWKS của Apple/Google — tránh
// gọi mạng ở MỌI lần AUTH_LOGIN_APPLE/AUTH_LOGIN_GOOGLE (idp đổi khoá hiếm khi, nhưng vẫn làm
// mới sau 1 giờ để không giữ khoá đã bị thu hồi quá lâu).
type jwksCache struct {
	mu      sync.Mutex
	entries map[string]jwksEntry
}

type jwksEntry struct {
	keys     map[string]*rsa.PublicKey
	fetchedAt time.Time
}

var sharedJWKSCache = &jwksCache{entries: map[string]jwksEntry{}}

const jwksTTL = 1 * time.Hour

type jwkKey struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	N   string `json:"n"`
	E   string `json:"e"`
	Alg string `json:"alg"`
	Use string `json:"use"`
}

type jwkSet struct {
	Keys []jwkKey `json:"keys"`
}

func (jc *jwksCache) get(url string) (map[string]*rsa.PublicKey, error) {
	jc.mu.Lock()
	entry, ok := jc.entries[url]
	jc.mu.Unlock()
	if ok && time.Since(entry.fetchedAt) < jwksTTL {
		return entry.keys, nil
	}

	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		if ok {
			return entry.keys, nil // mạng lỗi tạm thời -> dùng tạm cache cũ còn hơn chặn đăng nhập
		}
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var set jwkSet
	if err := json.Unmarshal(raw, &set); err != nil {
		return nil, err
	}

	keys := map[string]*rsa.PublicKey{}
	for _, k := range set.Keys {
		if k.Kty != "RSA" {
			continue
		}
		pub, err := jwkToRSAPublicKey(k.N, k.E)
		if err != nil {
			continue
		}
		keys[k.Kid] = pub
	}
	jc.mu.Lock()
	jc.entries[url] = jwksEntry{keys: keys, fetchedAt: time.Now()}
	jc.mu.Unlock()
	return keys, nil
}

func jwkToRSAPublicKey(nB64, eB64 string) (*rsa.PublicKey, error) {
	nBytes, err := base64.RawURLEncoding.DecodeString(nB64)
	if err != nil {
		return nil, err
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(eB64)
	if err != nil {
		return nil, err
	}
	n := new(big.Int).SetBytes(nBytes)
	e := new(big.Int).SetBytes(eBytes)
	return &rsa.PublicKey{N: n, E: int(e.Int64())}, nil
}

// verifyOIDCIDToken xác minh 1 ID token JWS (RS256) từ Apple/Google Sign-In: chữ ký khớp
// JWKS công khai của idp, chưa hết hạn, và aud nằm trong allowedAudiences (bundle id iOS/
// Android/Web của Stampa — xem app_configs key "oauth_<provider>" nạp bởi caller).
// allowedAudiences rỗng (chưa cấu hình bundle id/client id thật) => BỎ QUA kiểm tra aud,
// chỉ log cảnh báo qua code gọi — xem ghi chú "CHƯA có bundle id thật" ở auth.go.
func verifyOIDCIDToken(jwksURL, tokenString string, allowedAudiences []string) (jwt.MapClaims, error) {
	keys, err := sharedJWKSCache.get(jwksURL)
	if err != nil {
		return nil, fmt.Errorf("fetch jwks: %w", err)
	}

	claims := jwt.MapClaims{}
	token, err := jwt.ParseWithClaims(tokenString, claims, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodRSA); !ok {
			return nil, errors.New("unexpected signing method")
		}
		kid, _ := t.Header["kid"].(string)
		key, ok := keys[kid]
		if !ok {
			return nil, errors.New("unknown kid")
		}
		return key, nil
	})
	if err != nil || !token.Valid {
		return nil, fmt.Errorf("invalid token: %w", err)
	}

	if len(allowedAudiences) > 0 {
		aud, _ := claims["aud"].(string)
		found := false
		for _, a := range allowedAudiences {
			if a == aud {
				found = true
				break
			}
		}
		if !found {
			return nil, errors.New("audience mismatch")
		}
	}
	return claims, nil
}

const appleJWKSURL = "https://appleid.apple.com/auth/keys"
const googleJWKSURL = "https://www.googleapis.com/oauth2/v3/certs"
