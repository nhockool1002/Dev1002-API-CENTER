// Package tramtailieu247 (auth.go) — Nhóm A: Auth & Tài khoản (A1-A7).
package tramtailieu247

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/crypto/bcrypt"

	"dev1002-api-center/core-api/internal/cryptoutil"
	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

const (
	accessTokenTTL  = 15 * time.Minute
	refreshTokenTTL = 30 * 24 * time.Hour
)

var emailRegex = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "REGISTER", HTTPMethod: "POST", RoutePath: "/auth/register",
		Description: "Đăng ký tài khoản member mới bằng email/password.",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "email", In: "body", Type: "string", Required: true, MaxLength: 255},
			{Name: "password", In: "body", Type: "string", Required: true, MinLength: 8, MaxLength: 64},
			{Name: "display_name", In: "body", Type: "string", Required: true, MinLength: 2, MaxLength: 50},
		},
		SuccessSample: map[string]interface{}{
			"user_id": "uuid", "email": "a@b.com", "role": "member", "access_token": "...", "refresh_token": "...",
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "TRAM_AUTH_EMAIL_TAKEN", HTTPStatus: 409, Message: "Email này đã được đăng ký."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo API đăng ký."}},
		Handler:   handleRegister,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "LOGIN", HTTPMethod: "POST", RoutePath: "/auth/login",
		Description: "Đăng nhập email/password, trả JWT.",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "email", In: "body", Type: "string", Required: true},
			{Name: "password", In: "body", Type: "string", Required: true},
		},
		SuccessSample: map[string]interface{}{
			"user_id": "uuid", "role": "member", "access_token": "...", "refresh_token": "...",
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "TRAM_AUTH_BAD_CREDENTIALS", HTTPStatus: 401, Message: "Email hoặc mật khẩu không đúng."},
			{Code: "TRAM_AUTH_LOCKED", HTTPStatus: 403, Message: "Tài khoản của bạn đã bị khóa."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo API đăng nhập."}},
		Handler:   handleLogin,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "LOGIN_GOOGLE", HTTPMethod: "POST", RoutePath: "/auth/google",
		Description: "Đăng nhập/đăng ký bằng Google OAuth id_token.",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "id_token", In: "body", Type: "string", Required: true},
		},
		SuccessSample: map[string]interface{}{
			"user_id": "uuid", "role": "member", "is_new_user": false, "access_token": "...", "refresh_token": "...",
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "TRAM_AUTH_GOOGLE_TOKEN_INVALID", HTTPStatus: 401, Message: "id_token Google không hợp lệ hoặc đã hết hạn."},
			{Code: "TRAM_AUTH_LOCKED", HTTPStatus: 403, Message: "Tài khoản của bạn đã bị khóa."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo đăng nhập Google."}},
		Handler:   handleLoginGoogle,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "REFRESH_TOKEN", HTTPMethod: "POST", RoutePath: "/auth/refresh",
		Description: "Đổi refresh_token còn hạn lấy 1 cặp access_token/refresh_token mới (rotation).",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "refresh_token", In: "body", Type: "string", Required: true},
		},
		SuccessSample: map[string]interface{}{"access_token": "...", "refresh_token": "..."},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "TRAM_AUTH_REFRESH_EXPIRED", HTTPStatus: 401, Message: "Phiên đăng nhập đã hết hạn, vui lòng đăng nhập lại."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo refresh token."}},
		Handler:   handleRefreshToken,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_PROFILE", HTTPMethod: "GET", RoutePath: "/users/me",
		Description: "Lấy thông tin cá nhân.", AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: profileSample(),
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo GET_PROFILE."}},
		Handler:       handleGetProfile,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "UPDATE_PROFILE", HTTPMethod: "PUT", RoutePath: "/users/me",
		Description: "Cập nhật tên hiển thị/avatar.", AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "display_name", In: "body", Type: "string", MinLength: 2, MaxLength: 50},
			{Name: "avatar_url", In: "body", Type: "string", MaxLength: 500},
		},
		SuccessSample: profileSample(),
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo UPDATE_PROFILE."}},
		Handler:       handleUpdateProfile,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "REQUEST_COLLABORATOR", HTTPMethod: "POST", RoutePath: "/users/me/collaborator-request",
		Description: "Member xin nâng cấp lên Cộng tác viên.", AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "reason", In: "body", Type: "string", MaxLength: 2000},
			{Name: "school_or_org", In: "body", Type: "string", MaxLength: 255},
		},
		SuccessSample: map[string]interface{}{"request_id": "uuid", "status": "pending_admin"},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "TRAM_AUTH_COLLAB_REQUEST_PENDING", HTTPStatus: 409, Message: "Bạn đã gửi yêu cầu, vui lòng chờ admin xét duyệt."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo yêu cầu CTV."}},
		Handler:   handleRequestCollaborator,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "ADMIN_LIST_USERS", HTTPMethod: "GET", RoutePath: "/admin/users",
		Description: "Admin xem danh sách user.", AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{"total": 1, "items": []interface{}{map[string]interface{}{
			"user_id": "uuid", "email": "a@b.com", "display_name": "...", "role": "member", "status": "active", "created_at": "...",
		}}},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo danh sách user."}},
		Handler:   handleAdminListUsers,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "ADMIN_UPDATE_USER_ROLE", HTTPMethod: "PATCH", RoutePath: "/admin/users/:id/role",
		Description: "Admin đổi vai trò user (duyệt cộng tác viên/biên tập viên).", AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "role", In: "body", Type: "string", Required: true, Enum: []string{roleMember, roleCollaborator, roleEditor, roleAdmin}},
		},
		SuccessSample: map[string]interface{}{"user_id": "uuid", "role": "collaborator"},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo đổi vai trò."}},
		Handler:       handleAdminUpdateUserRole,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "ADMIN_SET_USER_STATUS", HTTPMethod: "PATCH", RoutePath: "/admin/users/:id/status",
		Description: "Admin khóa/mở tài khoản user.", AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "status", In: "body", Type: "string", Required: true, Enum: []string{"active", "locked"}},
			{Name: "reason", In: "body", Type: "string", MaxLength: 500},
		},
		SuccessSample: map[string]interface{}{"user_id": "uuid", "status": "active"},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo khóa/mở user."}},
		Handler:       handleAdminSetUserStatus,
	})
}

func profileSample() map[string]interface{} {
	return map[string]interface{}{
		"user_id": "uuid", "email": "a@b.com", "display_name": "...", "avatar_url": nil, "role": "member", "created_at": "...",
	}
}

type userRecord struct {
	id          string
	email       string
	displayName string
	avatarURL   *string
	role        string
	createdAt   time.Time
}

func (u userRecord) toProfile() map[string]interface{} {
	var avatar interface{}
	if u.avatarURL != nil {
		avatar = *u.avatarURL
	}
	return map[string]interface{}{
		"user_id": u.id, "email": u.email, "display_name": u.displayName,
		"avatar_url": avatar, "role": u.role, "created_at": u.createdAt,
	}
}

func handleRegister(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	email := strings.ToLower(strings.TrimSpace(stringField(body, "email")))
	password := stringField(body, "password")
	displayName := strings.TrimSpace(stringField(body, "display_name"))

	if !emailRegex.MatchString(email) {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "Email không đúng định dạng.")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, apperrors.ErrInternal
	}

	var userID string
	row := tx.QueryRow(c.Context(),
		`INSERT INTO users (email, password_hash, display_name, role) VALUES ($1,$2,$3,$4) RETURNING id`,
		email, string(hash), displayName, roleMember)
	if err := row.Scan(&userID); err != nil {
		if workspaces.IsUniqueViolation(err) {
			return nil, apperrors.New(409, "TRAM_AUTH_EMAIL_TAKEN", "Email này đã được đăng ký.")
		}
		return nil, apperrors.ErrInternal
	}

	accessToken, refreshToken, aerr := issueTokenPair(c, tx, app.AppSecret, userID)
	if aerr != nil {
		return nil, aerr
	}
	return map[string]interface{}{
		"user_id": userID, "email": email, "role": roleMember,
		"access_token": accessToken, "refresh_token": refreshToken,
	}, nil
}

func handleLogin(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	email := strings.ToLower(strings.TrimSpace(stringField(body, "email")))
	password := stringField(body, "password")

	var userID, role, hash string
	var lockedAt *time.Time
	row := tx.QueryRow(c.Context(),
		`SELECT id, role, COALESCE(password_hash,''), locked_at FROM users WHERE LOWER(email) = $1`, email)
	if err := row.Scan(&userID, &role, &hash, &lockedAt); err != nil {
		return nil, apperrors.New(401, "TRAM_AUTH_BAD_CREDENTIALS", "Email hoặc mật khẩu không đúng.")
	}
	if hash == "" || bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return nil, apperrors.New(401, "TRAM_AUTH_BAD_CREDENTIALS", "Email hoặc mật khẩu không đúng.")
	}
	if lockedAt != nil {
		return nil, apperrors.New(403, "TRAM_AUTH_LOCKED", "Tài khoản của bạn đã bị khóa.")
	}

	accessToken, refreshToken, aerr := issueTokenPair(c, tx, app.AppSecret, userID)
	if aerr != nil {
		return nil, aerr
	}
	return map[string]interface{}{
		"user_id": userID, "role": role, "access_token": accessToken, "refresh_token": refreshToken,
	}, nil
}

type googleTokenInfo struct {
	Sub           string `json:"sub"`
	Email         string `json:"email"`
	EmailVerified string `json:"email_verified"`
	Name          string `json:"name"`
	Picture       string `json:"picture"`
	Aud           string `json:"aud"`
}

// verifyGoogleIDToken xác minh id_token qua endpoint tokeninfo chính thức của Google (chữ
// ký/hết hạn đã được Google kiểm tra), tránh phải tự quản lý JWKS/public key trong service.
func verifyGoogleIDToken(idToken string) (*googleTokenInfo, error) {
	endpoint := "https://oauth2.googleapis.com/tokeninfo?id_token=" + url.QueryEscape(idToken)
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, apperrors.New(401, "TRAM_AUTH_GOOGLE_TOKEN_INVALID", "id_token Google không hợp lệ hoặc đã hết hạn.")
	}
	var info googleTokenInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return nil, err
	}
	if info.Sub == "" {
		return nil, apperrors.New(401, "TRAM_AUTH_GOOGLE_TOKEN_INVALID", "id_token Google không hợp lệ hoặc đã hết hạn.")
	}
	return &info, nil
}

func handleLoginGoogle(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	idToken := stringField(body, "id_token")
	info, err := verifyGoogleIDToken(idToken)
	if err != nil {
		if aerr, ok := err.(*apperrors.AppError); ok {
			return nil, aerr
		}
		return nil, apperrors.New(401, "TRAM_AUTH_GOOGLE_TOKEN_INVALID", "id_token Google không hợp lệ hoặc đã hết hạn.")
	}

	var userID, role string
	var lockedAt *time.Time
	isNewUser := false

	row := tx.QueryRow(c.Context(), `SELECT id, role, locked_at FROM users WHERE google_sub = $1`, info.Sub)
	if row.Scan(&userID, &role, &lockedAt) != nil {
		// Chưa từng đăng nhập Google với sub này — thử liên kết vào tài khoản email/password
		// đã tồn tại (nếu trùng email) trước khi tạo user mới, tránh dựa vào lỗi vi phạm
		// ràng buộc UNIQUE để điều khiển luồng (transaction sẽ bị abort nếu làm vậy).
		email := strings.ToLower(strings.TrimSpace(info.Email))
		if email != "" {
			linkRow := tx.QueryRow(c.Context(),
				`UPDATE users SET google_sub = $1, updated_at = NOW() WHERE LOWER(email) = $2 AND google_sub IS NULL
				 RETURNING id, role, locked_at`, info.Sub, email)
			if linkRow.Scan(&userID, &role, &lockedAt) == nil {
				goto issue
			}
		}

		displayName := info.Name
		if displayName == "" {
			displayName = email
		}
		insertRow := tx.QueryRow(c.Context(), `
			INSERT INTO users (email, display_name, avatar_url, role, google_sub)
			VALUES (NULLIF($1,''), $2, NULLIF($3,''), $4, $5) RETURNING id, role`,
			email, displayName, info.Picture, roleMember, info.Sub)
		if err := insertRow.Scan(&userID, &role); err != nil {
			return nil, apperrors.ErrInternal
		}
		isNewUser = true
	}
issue:

	if lockedAt != nil {
		return nil, apperrors.New(403, "TRAM_AUTH_LOCKED", "Tài khoản của bạn đã bị khóa.")
	}

	accessToken, refreshToken, aerr := issueTokenPair(c, tx, app.AppSecret, userID)
	if aerr != nil {
		return nil, aerr
	}
	return map[string]interface{}{
		"user_id": userID, "role": role, "is_new_user": isNewUser,
		"access_token": accessToken, "refresh_token": refreshToken,
	}, nil
}

func handleRefreshToken(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	raw := stringField(body, "refresh_token")
	tokenHash := cryptoutil.SHA256Hex([]byte(raw))

	var tokenID, userID string
	row := tx.QueryRow(c.Context(), `
		SELECT id, user_id FROM refresh_tokens
		WHERE token_hash = $1 AND revoked_at IS NULL AND expires_at > NOW()`, tokenHash)
	if err := row.Scan(&tokenID, &userID); err != nil {
		return nil, apperrors.New(401, "TRAM_AUTH_REFRESH_EXPIRED", "Phiên đăng nhập đã hết hạn, vui lòng đăng nhập lại.")
	}

	var lockedAt *time.Time
	if err := tx.QueryRow(c.Context(), `SELECT locked_at FROM users WHERE id = $1`, userID).Scan(&lockedAt); err != nil {
		return nil, apperrors.ErrInternal
	}
	if lockedAt != nil {
		return nil, apperrors.New(403, "TRAM_AUTH_LOCKED", "Tài khoản của bạn đã bị khóa.")
	}

	if _, err := tx.Exec(c.Context(), `UPDATE refresh_tokens SET revoked_at = NOW() WHERE id = $1`, tokenID); err != nil {
		return nil, apperrors.ErrInternal
	}

	accessToken, refreshToken, aerr := issueTokenPair(c, tx, app.AppSecret, userID)
	if aerr != nil {
		return nil, aerr
	}
	return map[string]interface{}{"access_token": accessToken, "refresh_token": refreshToken}, nil
}

func loadProfile(c *fiber.Ctx, tx pgx.Tx, userID string) (*userRecord, *apperrors.AppError) {
	var u userRecord
	u.id = userID
	row := tx.QueryRow(c.Context(),
		`SELECT COALESCE(email,''), COALESCE(display_name,''), avatar_url, role, created_at FROM users WHERE id = $1`, userID)
	if err := row.Scan(&u.email, &u.displayName, &u.avatarURL, &u.role, &u.createdAt); err != nil {
		return nil, apperrors.ErrInternal
	}
	return &u, nil
}

func handleGetProfile(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	u, aerr := loadProfile(c, tx, currentUserID(c))
	if aerr != nil {
		return nil, aerr
	}
	return u.toProfile(), nil
}

func handleUpdateProfile(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	if _, ok := body["display_name"]; ok {
		if _, err := tx.Exec(c.Context(), `UPDATE users SET display_name = $1, updated_at = NOW() WHERE id = $2`,
			strings.TrimSpace(stringField(body, "display_name")), userID); err != nil {
			return nil, apperrors.ErrInternal
		}
	}
	if _, ok := body["avatar_url"]; ok {
		if _, err := tx.Exec(c.Context(), `UPDATE users SET avatar_url = NULLIF($1,''), updated_at = NOW() WHERE id = $2`,
			stringField(body, "avatar_url"), userID); err != nil {
			return nil, apperrors.ErrInternal
		}
	}
	u, aerr := loadProfile(c, tx, userID)
	if aerr != nil {
		return nil, aerr
	}
	return u.toProfile(), nil
}

func handleRequestCollaborator(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	var requestID string
	row := tx.QueryRow(c.Context(),
		`INSERT INTO collaborator_requests (user_id, reason, school_or_org) VALUES ($1,$2,$3) RETURNING id`,
		userID, stringField(body, "reason"), stringField(body, "school_or_org"))
	if err := row.Scan(&requestID); err != nil {
		if workspaces.IsUniqueViolation(err) {
			return nil, apperrors.New(409, "TRAM_AUTH_COLLAB_REQUEST_PENDING", "Bạn đã gửi yêu cầu, vui lòng chờ admin xét duyệt.")
		}
		return nil, apperrors.ErrInternal
	}
	return map[string]interface{}{"request_id": requestID, "status": docStatusPendingAdmin}, nil
}

func handleAdminListUsers(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	if aerr := requireUserRole(c, tx, currentUserID(c), roleAdmin); aerr != nil {
		return nil, aerr
	}
	roleFilter := c.Query("role")
	statusFilter := c.Query("status")
	page := c.QueryInt("page", 1)
	pageSize := c.QueryInt("page_size", 20)
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}

	where := "WHERE ($1 = '' OR role = $1) AND ($2 = '' OR ($2 = 'locked' AND locked_at IS NOT NULL) OR ($2 = 'active' AND locked_at IS NULL))"
	var total int
	if err := tx.QueryRow(c.Context(), "SELECT COUNT(*) FROM users "+where, roleFilter, statusFilter).Scan(&total); err != nil {
		return nil, apperrors.ErrInternal
	}

	rows, err := tx.Query(c.Context(), `
		SELECT id, COALESCE(email,''), COALESCE(display_name,''), role, locked_at, created_at
		FROM users `+where+` ORDER BY created_at DESC LIMIT $3 OFFSET $4`,
		roleFilter, statusFilter, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	items := []map[string]interface{}{}
	for rows.Next() {
		var id, email, displayName, role string
		var lockedAt *time.Time
		var createdAt time.Time
		if err := rows.Scan(&id, &email, &displayName, &role, &lockedAt, &createdAt); err != nil {
			return nil, apperrors.ErrInternal
		}
		status := "active"
		if lockedAt != nil {
			status = "locked"
		}
		items = append(items, map[string]interface{}{
			"user_id": id, "email": email, "display_name": displayName, "role": role,
			"status": status, "created_at": createdAt,
		})
	}
	return map[string]interface{}{"total": total, "page": page, "items": items}, nil
}

func handleAdminUpdateUserRole(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	adminID := currentUserID(c)
	if aerr := requireUserRole(c, tx, adminID, roleAdmin); aerr != nil {
		return nil, aerr
	}
	targetID := workspaces.PathParam(c, "id")
	newRole := stringField(body, "role")

	tag, err := tx.Exec(c.Context(), `UPDATE users SET role = $1, updated_at = NOW() WHERE id = $2`, newRole, targetID)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	if tag.RowsAffected() == 0 {
		return nil, apperrors.ErrNotFound
	}

	if newRole == roleCollaborator {
		if _, err := tx.Exec(c.Context(), `
			UPDATE collaborator_requests SET status = 'approved', reviewed_at = NOW(), reviewed_by = $1
			WHERE user_id = $2 AND status = 'pending_admin'`, adminID, targetID); err != nil {
			return nil, apperrors.ErrInternal
		}
	}
	return map[string]interface{}{"user_id": targetID, "role": newRole}, nil
}

func handleAdminSetUserStatus(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	adminID := currentUserID(c)
	if aerr := requireUserRole(c, tx, adminID, roleAdmin); aerr != nil {
		return nil, aerr
	}
	targetID := workspaces.PathParam(c, "id")
	status := stringField(body, "status")

	var tag pgconn.CommandTag
	var err error
	if status == "locked" {
		reason := stringField(body, "reason")
		if reason == "" {
			reason = "Bị khóa bởi quản trị viên."
		}
		tag, err = tx.Exec(c.Context(),
			`UPDATE users SET locked_at = NOW(), locked_reason = $1, locked_by = $2, updated_at = NOW() WHERE id = $3`,
			reason, adminID, targetID)
	} else {
		tag, err = tx.Exec(c.Context(),
			`UPDATE users SET locked_at = NULL, locked_reason = NULL, locked_by = NULL, updated_at = NOW() WHERE id = $1`,
			targetID)
	}
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	if tag.RowsAffected() == 0 {
		return nil, apperrors.ErrNotFound
	}
	return map[string]interface{}{"user_id": targetID, "status": status}, nil
}

// issueTokenPair cấp access_token (JWT ngắn hạn ký bằng app_secret riêng của app) +
// refresh_token (chuỗi ngẫu nhiên dài hạn, lưu DB dưới dạng băm SHA-256, có rotation).
func issueTokenPair(c *fiber.Ctx, tx pgx.Tx, appSecret, userID string) (accessToken, refreshToken string, aerr *apperrors.AppError) {
	claims := jwt.MapClaims{
		"sub": userID, "app_code": appCode, "iat": time.Now().Unix(), "exp": time.Now().Add(accessTokenTTL).Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	accessToken, err := token.SignedString([]byte(appSecret))
	if err != nil {
		return "", "", apperrors.ErrInternal
	}

	refreshToken, err = generateRefreshToken()
	if err != nil {
		return "", "", apperrors.ErrInternal
	}
	tokenHash := cryptoutil.SHA256Hex([]byte(refreshToken))
	if _, err := tx.Exec(c.Context(),
		`INSERT INTO refresh_tokens (user_id, token_hash, expires_at) VALUES ($1,$2,$3)`,
		userID, tokenHash, time.Now().Add(refreshTokenTTL)); err != nil {
		return "", "", apperrors.ErrInternal
	}
	return accessToken, refreshToken, nil
}

func generateRefreshToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
