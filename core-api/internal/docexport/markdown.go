package docexport

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Markdown dựng file .md hoàn chỉnh theo đúng 7 phần bắt buộc (mục 3.2 tài liệu UI/UX).
func Markdown(d EndpointDoc) []byte {
	var b strings.Builder

	fmt.Fprintf(&b, "# API Document: %s — %s\n\n", d.AppName, d.EndpointCode)
	fmt.Fprintf(&b, "_Tự động xuất bởi dev1002-api-center Admin Dashboard lúc %s._\n\n", d.GeneratedAt.Format("2006-01-02 15:04:05 MST"))

	// Phần 1: Tổng quan Endpoint
	b.WriteString("## Phần 1. Tổng quan Endpoint\n\n")
	fmt.Fprintf(&b, "| Thuộc tính | Giá trị |\n|---|---|\n")
	fmt.Fprintf(&b, "| Ứng dụng | %s (`%s`) |\n", d.AppName, d.AppCode)
	fmt.Fprintf(&b, "| Mã API | `%s` |\n", d.EndpointCode)
	fmt.Fprintf(&b, "| Method | `%s` |\n", d.HTTPMethod)
	fmt.Fprintf(&b, "| Endpoint URL | `%s` |\n", d.FullURL())
	fmt.Fprintf(&b, "| Rate Limit | %d request/phút/thiết bị |\n", d.RateLimitRPM)
	fmt.Fprintf(&b, "| Trạng thái | %s |\n", d.AppStatus)
	if d.Description != "" {
		fmt.Fprintf(&b, "| Mô tả | %s |\n", d.Description)
	}
	b.WriteString("\n")

	// Phần 2: Thông tin Xác thực & Kết nối
	b.WriteString("## Phần 2. Thông tin Xác thực & Kết nối (Authentication)\n\n")
	fmt.Fprintf(&b, "- `X-App-ID`: `%s`\n", d.AppID)
	if d.CredentialsIsFull {
		fmt.Fprintf(&b, "- `X-App-Secret` (⚠️ FULL CREDENTIALS — bảo mật tuyệt đối, không commit lên git): `%s`\n", d.AppSecretDisplay)
	} else {
		fmt.Fprintf(&b, "- `X-App-Secret`: `%s` _(chế độ Masked — liên hệ Admin để lấy giá trị thật)_\n", d.AppSecretDisplay)
	}
	authDesc := "Chỉ yêu cầu chữ ký ứng dụng (App Sign)"
	if d.AuthLevel == "APP_SIGN_USER_JWT" {
		authDesc = "Yêu cầu chữ ký ứng dụng (App Sign) + phiên đăng nhập người dùng (User JWT qua header `Authorization: Bearer <token>`)"
	}
	fmt.Fprintf(&b, "- Mức xác thực: **%s**\n", authDesc)
	b.WriteString("- HTTP Headers bắt buộc: `Content-Type`, `X-App-ID`, `X-Timestamp`, `X-Nonce`, `X-Signature`, `X-Platform`, `X-App-Version`")
	if d.AuthLevel == "APP_SIGN_USER_JWT" {
		b.WriteString(", `Authorization`")
	}
	b.WriteString(".\n")
	if d.RawBody {
		b.WriteString("- ⚠️ `Content-Type` của request này phải là `application/octet-stream` (file nhị phân thuần), **không phải** `application/json`.\n")
	}
	b.WriteString("\n")

	// Phần 3: Quy tắc Ký số HMAC-SHA256 & Code mẫu
	b.WriteString("## Phần 3. Quy tắc Ký số HMAC-SHA256 & Code mẫu\n\n")
	b.WriteString("Canonical String (6 dòng, phân tách bằng `\\n`):\n\n")
	b.WriteString("```\n{HTTP_METHOD}\\n{REQUEST_PATH}\\n{SORTED_QUERY_STRING}\\n{X-TIMESTAMP}\\n{X-NONCE}\\n{SHA256_HEX_OF_RAW_BODY}\n```\n\n")
	fmt.Fprintf(&b, "`X-Signature = HexEncode(HMAC_SHA256(key = app_secret, data = CanonicalString))`.\n\n")
	if d.RawBody {
		b.WriteString("⚠️ **Lưu ý khi Request Body là file nhị phân:** `SHA256_HEX_OF_RAW_BODY` ở trên tính trên đúng " +
			"byte thô của file (không phải JSON, không base64) — hash nguyên văn nội dung file rồi mới ghép vào Canonical String.\n\n")
	}
	b.WriteString(curlSample(d))
	b.WriteString(kotlinSample(d))
	b.WriteString(swiftSample(d))

	// Phần 4: Đặc tả Tham số Đầu vào
	b.WriteString("## Phần 4. Đặc tả Tham số Đầu vào (Parameters)\n\n")
	if d.RawBody {
		b.WriteString("**Request Body là file nhị phân thuần** — gửi thẳng nội dung file (VD: `.zip`, `.kapibackup`...) " +
			"làm toàn bộ request body, **không bọc trong JSON, không base64**. Header `Content-Type: application/octet-stream`.\n\n")
	} else if len(d.Params) == 0 {
		b.WriteString("_Endpoint này không yêu cầu tham số đầu vào._\n\n")
	} else {
		b.WriteString("| Tên trường | Vị trí | Kiểu | Bắt buộc | Validate | Mô tả |\n|---|---|---|---|---|---|\n")
		for _, p := range d.Params {
			required := "Không"
			if p.Required {
				required = "Có"
			}
			validate := "—"
			if len(p.Enum) > 0 {
				validate = strings.Join(p.Enum, " \\| ")
			} else if p.MinLength > 0 || p.MaxLength > 0 {
				validate = fmt.Sprintf("%d–%d ký tự", p.MinLength, p.MaxLength)
			}
			fmt.Fprintf(&b, "| `%s` | %s | %s | %s | %s | %s |\n", p.Name, p.In, p.Type, required, validate, p.Description)
		}
		b.WriteString("\n")
	}

	// Phần 5: Dữ liệu Trả về Thành công
	b.WriteString("## Phần 5. Đặc tả Dữ liệu Trả về Thành công (Success)\n\n")
	if d.RawResponse {
		b.WriteString("**Response Body là file nhị phân thuần** (`Content-Type: application/octet-stream`) — " +
			"chính là nội dung file, không bọc trong envelope JSON chuẩn như các API khác. " +
			"Xem **Mô tả nghiệp vụ** (Phần 1) và **Lịch sử Thay đổi** (Phần 7) để biết chi tiết header riêng " +
			"(VD: thời điểm cập nhật) và mã trạng thái dùng cho các trường hợp đặc biệt (VD: chưa có dữ liệu).\n\n")
	} else {
		b.WriteString("```json\n")
		if len(d.SuccessSample) > 0 {
			var pretty interface{}
			if json.Unmarshal(d.SuccessSample, &pretty) == nil {
				if out, err := json.MarshalIndent(buildEnvelope(true, "SUCCESS", "Yêu cầu được xử lý thành công.", pretty), "", "  "); err == nil {
					b.Write(out)
				}
			}
		} else {
			out, _ := json.MarshalIndent(buildEnvelope(true, "SUCCESS", "Yêu cầu được xử lý thành công.", map[string]interface{}{}), "", "  ")
			b.Write(out)
		}
		b.WriteString("\n```\n\n")
	}

	// Phần 6: Danh mục Mã lỗi & Response Thất bại
	b.WriteString("## Phần 6. Danh mục Mã lỗi & Response Thất bại\n\n")
	b.WriteString("### 6.1. Mã lỗi hệ thống tập trung (Gateway & Security)\n\n")
	b.WriteString("| HTTP | Mã lỗi | Thông báo chuẩn |\n|---|---|---|\n")
	for _, e := range centralErrorCatalog {
		fmt.Fprintf(&b, "| %d | `%s` | %s |\n", e.HTTP, e.Code, e.Message)
	}
	b.WriteString("\n")
	if len(d.BusinessErrors) > 0 {
		b.WriteString("### 6.2. Mã lỗi nghiệp vụ riêng của Endpoint này\n\n")
		b.WriteString("| HTTP | Mã lỗi | Thông báo |\n|---|---|---|\n")
		for _, e := range d.BusinessErrors {
			fmt.Fprintf(&b, "| %d | `%s` | %s |\n", e.HTTPStatus, e.Code, e.Message)
		}
		b.WriteString("\n")
	}

	// Phần 7: Lịch sử Thay đổi
	b.WriteString("## Phần 7. Lịch sử Thay đổi (Changelog)\n\n")
	if len(d.Changelog) == 0 {
		b.WriteString("_Chưa có lịch sử thay đổi được ghi nhận._\n")
	} else {
		b.WriteString("| Phiên bản | Ngày | Ghi chú |\n|---|---|---|\n")
		for _, ch := range d.Changelog {
			fmt.Fprintf(&b, "| %s | %s | %s |\n", ch.Version, ch.Date, ch.Note)
		}
	}
	b.WriteString("\n")

	return []byte(b.String())
}

// MarkdownMulti nối nhiều Endpoint thành 1 file .md duy nhất (nút "Export Toàn Bộ Workspace").
func MarkdownMulti(appName string, docs []EndpointDoc) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "# API Documents — %s (Toàn bộ Workspace)\n\n", appName)
	if len(docs) > 0 {
		fmt.Fprintf(&b, "_Tự động xuất bởi dev1002-api-center Admin Dashboard lúc %s — gồm %d endpoint._\n\n---\n\n",
			docs[0].GeneratedAt.Format("2006-01-02 15:04:05 MST"), len(docs))
	}
	for _, d := range docs {
		b.Write(Markdown(d))
		b.WriteString("\n---\n\n")
	}
	return []byte(b.String())
}

func buildEnvelope(success bool, code, message string, data interface{}) map[string]interface{} {
	return map[string]interface{}{
		"success":    success,
		"code":       code,
		"message":    message,
		"request_id": "req_01JDR9X8K2M4N6P8Q0R2S4T6",
		"timestamp":  1795751880,
		"data":       data,
	}
}

func curlSample(d EndpointDoc) string {
	if d.RawBody {
		return fmt.Sprintf(`**cURL:**
`+"```"+`bash
curl -X %s "%s" \
  -H "Content-Type: application/octet-stream" \
  -H "X-App-ID: %s" \
  -H "X-Timestamp: $(date +%%s)" \
  -H "X-Nonce: $(uuidgen)" \
  -H "X-Platform: android" \
  -H "X-App-Version: 1.0.0" \
  -H "X-Signature: <TÍNH_THEO_CÔNG_THỨC_PHẦN_3, hash trên byte thô của --data-binary>" \
  --data-binary @duong_dan_file_can_gui
`+"```"+`

`, d.HTTPMethod, d.FullURL(), d.AppID)
	}
	return fmt.Sprintf(`**cURL:**
`+"```"+`bash
curl -X %s "%s" \
  -H "Content-Type: application/json" \
  -H "X-App-ID: %s" \
  -H "X-Timestamp: $(date +%%s)" \
  -H "X-Nonce: $(uuidgen)" \
  -H "X-Platform: android" \
  -H "X-App-Version: 1.0.0" \
  -H "X-Signature: <TÍNH_THEO_CÔNG_THỨC_PHẦN_3>" \
  -d '{}'
`+"```"+`

`, d.HTTPMethod, d.FullURL(), d.AppID)
}

func kotlinSample(d EndpointDoc) string {
	return "**Kotlin (Android):**\n```kotlin\n" +
		"val canonical = listOf(method, path, sortedQuery, timestamp, nonce, bodySha256Hex).joinToString(\"\\n\")\n" +
		"val mac = Mac.getInstance(\"HmacSHA256\")\n" +
		"mac.init(SecretKeySpec(appSecret.toByteArray(), \"HmacSHA256\"))\n" +
		"val signature = mac.doFinal(canonical.toByteArray()).joinToString(\"\") { \"%02x\".format(it) }\n" +
		"```\n\n"
}

func swiftSample(d EndpointDoc) string {
	return "**Swift (iOS):**\n```swift\n" +
		"let canonical = [method, path, sortedQuery, timestamp, nonce, bodySha256Hex].joined(separator: \"\\n\")\n" +
		"let key = SymmetricKey(data: appSecret.data(using: .utf8)!)\n" +
		"let signature = HMAC<SHA256>.authenticationCode(for: canonical.data(using: .utf8)!, using: key)\n" +
		"let signatureHex = signature.map { String(format: \"%02x\", $0) }.joined()\n" +
		"```\n\n"
}
