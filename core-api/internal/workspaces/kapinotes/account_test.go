package kapinotes

import (
	"testing"

	"dev1002-api-center/core-api/internal/workspaces"
)

// TestAccountDeleteEndpointContract đóng băng đúng "hợp đồng" API theo Order Format: method
// DELETE, path /account, bắt buộc đăng nhập (APP_SIGN_USER_JWT), và mã lỗi/thông báo sai mật
// khẩu đúng chữ "Mật khẩu không đúng." với HTTP 401 — sai 1 trong các giá trị này là vi phạm
// order đã gửi, cần phát hiện ngay ở build, không phải lúc chạy tay.
func TestAccountDeleteEndpointContract(t *testing.T) {
	var spec *workspaces.EndpointSpec
	for _, s := range workspaces.RegisteredSpecs() {
		if s.AppCode == appCode && s.EndpointCode == "ACCOUNT_DELETE" {
			sCopy := s
			spec = &sCopy
			break
		}
	}
	if spec == nil {
		t.Fatal("ACCOUNT_DELETE chưa được RegisterEndpoint")
	}
	if spec.HTTPMethod != "DELETE" {
		t.Errorf("HTTPMethod = %q, want DELETE", spec.HTTPMethod)
	}
	if spec.RoutePath != "/account" {
		t.Errorf("RoutePath = %q, want /account", spec.RoutePath)
	}
	if spec.AuthLevel != "APP_SIGN_USER_JWT" || !spec.RequireUserJWT {
		t.Errorf("AuthLevel/RequireUserJWT = %q/%v, want APP_SIGN_USER_JWT/true", spec.AuthLevel, spec.RequireUserJWT)
	}
	if spec.Handler == nil {
		t.Error("Handler is nil")
	}

	foundWrongPassword := false
	for _, be := range spec.BusinessErrors {
		if be.Code == "KAPINOTES_ACCOUNT_001" {
			foundWrongPassword = true
			if be.HTTPStatus != 401 {
				t.Errorf("KAPINOTES_ACCOUNT_001 HTTPStatus = %d, want 401", be.HTTPStatus)
			}
			if be.Message != "Mật khẩu không đúng." {
				t.Errorf("KAPINOTES_ACCOUNT_001 Message = %q, want %q", be.Message, "Mật khẩu không đúng.")
			}
		}
	}
	if !foundWrongPassword {
		t.Error("thiếu BusinessError KAPINOTES_ACCOUNT_001 (sai mật khẩu)")
	}

	passwordParam := false
	for _, p := range spec.RequestSchema {
		if p.Name == "password" {
			passwordParam = true
			if !p.Required {
				t.Error("tham số password phải Required=true")
			}
		}
	}
	if !passwordParam {
		t.Error("thiếu tham số password trong RequestSchema")
	}
}

func TestStringFieldAccountDelete(t *testing.T) {
	body := map[string]interface{}{"password": "secret123", "other": 42}
	if got := stringField(body, "password"); got != "secret123" {
		t.Errorf("stringField(password) = %q, want secret123", got)
	}
	if got := stringField(body, "missing"); got != "" {
		t.Errorf("stringField(missing) = %q, want empty", got)
	}
	if got := stringField(body, "other"); got != "" {
		t.Errorf("stringField(other, non-string value) = %q, want empty", got)
	}
}
