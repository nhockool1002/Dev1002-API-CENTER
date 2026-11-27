// Package adminauth quản lý JWT phiên đăng nhập của Admin Dashboard (control-plane),
// tách biệt hoàn toàn với chữ ký HMAC-SHA256 của Mobile App (data-plane).
package adminauth

import (
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const SessionTTL = 8 * time.Hour

// Role theo Ma trận Phân quyền RBAC (mục 5 tài liệu UI/UX).
const (
	RoleSuperAdmin = "super_admin"
	RoleAppManager = "app_manager"
	RoleDeveloper  = "developer"
)

type Claims struct {
	UserID       string   `json:"uid"`
	Email        string   `json:"email"`
	FullName     string   `json:"full_name"`
	Role         string   `json:"role"`
	AssignedApps []string `json:"assigned_apps"` // rỗng/nil nếu super_admin (toàn quyền)
	jwt.RegisteredClaims
}

type Issuer struct {
	secret []byte
}

func NewIssuer(secret string) *Issuer {
	return &Issuer{secret: []byte(secret)}
}

func (i *Issuer) Issue(userID, email, fullName, role string, assignedApps []string) (string, error) {
	claims := Claims{
		UserID:       userID,
		Email:        email,
		FullName:     fullName,
		Role:         role,
		AssignedApps: assignedApps,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(SessionTTL)),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(i.secret)
}

func (i *Issuer) Parse(tokenString string) (*Claims, error) {
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(tokenString, claims, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method")
		}
		return i.secret, nil
	})
	if err != nil || !token.Valid {
		return nil, fmt.Errorf("invalid token: %w", err)
	}
	return claims, nil
}

// CanAccessApp áp dụng quy tắc RBAC: Super Admin toàn quyền, App Manager/Developer
// chỉ được thao tác trên các app đã được gán.
func (c *Claims) CanAccessApp(appCode string) bool {
	if c.Role == RoleSuperAdmin {
		return true
	}
	for _, a := range c.AssignedApps {
		if a == appCode {
			return true
		}
	}
	return false
}

func (c *Claims) IsSuperAdmin() bool { return c.Role == RoleSuperAdmin }
func (c *Claims) IsReadOnly() bool   { return c.Role == RoleDeveloper }
