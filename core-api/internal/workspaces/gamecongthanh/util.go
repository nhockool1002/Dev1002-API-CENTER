package gamecongthanh

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
)

func generateRandomHex(nBytes int) (string, error) {
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// issueTokenPair cấp access_token (JWT ngắn hạn ký bằng app_secret riêng của app, theo đúng
// verifyUserToken ở internal/middleware/gateway.go) + refresh_token (chuỗi ngẫu nhiên, lưu DB
// dưới dạng băm SHA-256, có rotation — xem handleRefreshToken ở auth.go).
func issueTokenPair(c *fiber.Ctx, tx pgx.Tx, appSecret, userID string) (accessToken, refreshToken string, aerr *apperrors.AppError) {
	claims := jwt.MapClaims{
		"sub": userID, "app_code": appCode, "iat": time.Now().Unix(), "exp": time.Now().Add(accessTokenTTL).Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	accessToken, err := token.SignedString([]byte(appSecret))
	if err != nil {
		return "", "", apperrors.ErrInternal
	}

	refreshToken, err = generateRandomHex(32)
	if err != nil {
		return "", "", apperrors.ErrInternal
	}
	tokenHash := sha256Hex(refreshToken)
	if _, err := tx.Exec(c.Context(),
		`INSERT INTO refresh_tokens (user_id, token_hash, expires_at, user_agent) VALUES ($1,$2,$3,$4)`,
		userID, tokenHash, time.Now().Add(refreshTokenTTL), nullableString(string(c.Request().Header.UserAgent()))); err != nil {
		return "", "", apperrors.ErrInternal
	}
	return accessToken, refreshToken, nil
}
