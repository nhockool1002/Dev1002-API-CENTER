package docexport

import (
	"fmt"
	"strings"
)

// OrderFormTemplate dựng file Markdown mẫu (rỗng, sẵn điền) để một App gửi yêu cầu phát
// triển API mới cho đội ngũ dev1002-api-center. App tải về, điền đầy đủ thông tin (mô tả,
// tham số, response mong muốn...) rồi gửi lại — đội dev chỉ cần đọc file này và cài đặt
// (workspaces.RegisterEndpoint) đúng theo yêu cầu, không cần trao đổi qua lại nhiều lần.
func OrderFormTemplate(appCode, appName, baseURL string) []byte {
	var b strings.Builder

	fmt.Fprintf(&b, "# Order Format — Yêu Cầu Phát Triển API Mới\n\n")
	fmt.Fprintf(&b, "| Thông tin | Giá trị |\n|---|---|\n")
	fmt.Fprintf(&b, "| Ứng dụng | %s (`%s`) |\n", appName, appCode)
	fmt.Fprintf(&b, "| Base URL | `%s/api/v1/%s` |\n", baseURL, appCode)
	b.WriteString("| Người yêu cầu | _____________________ |\n")
	b.WriteString("| Ngày yêu cầu | _____________________ |\n\n")

	b.WriteString("> **Hướng dẫn:** Điền đầy đủ các mục bên dưới rồi gửi file này cho đội ngũ " +
		"dev1002-api-center. Đội dev sẽ dựa đúng theo thông tin đã điền để cài đặt (code) và kích " +
		"hoạt API cho ứng dụng của bạn — không cần thao tác gì thêm trên Admin Dashboard.\n\n")

	b.WriteString("## 1. Thông tin định danh API\n\n")
	b.WriteString("- **Mã API đề xuất** (endpoint_code, chữ IN HOA, không dấu, VD: `GET_PROFILE`): ")
	b.WriteString("_____________________\n")
	b.WriteString("- **HTTP Method** (chọn 1): [ ] GET&nbsp;&nbsp;[ ] POST&nbsp;&nbsp;[ ] PUT&nbsp;&nbsp;[ ] DELETE&nbsp;&nbsp;[ ] PATCH\n")
	fmt.Fprintf(&b, "- **Đường dẫn đề xuất** (phần sau `/api/v1/%s`, VD: `/profile`): _____________________\n", appCode)
	b.WriteString("- **Mức xác thực cần dùng** (chọn 1):\n")
	b.WriteString("  - [ ] Chỉ chữ ký ứng dụng (**App Sign**) — API không cần biết ai đang dùng, chỉ cần xác nhận đúng app.\n")
	b.WriteString("  - [ ] Chữ ký ứng dụng **+** Đăng nhập người dùng (**App Sign + User JWT**) — API cần biết chính xác user nào " +
		"đang gọi (bắt buộc user đã đăng nhập qua API Login trước đó).\n\n")

	b.WriteString("## 2. Mô tả nghiệp vụ\n\n")
	b.WriteString("_API này dùng để làm gì? Mô tả càng chi tiết càng tốt — tình huống sử dụng, luồng thao tác của người dùng, " +
		"vì sao cần API này._\n\n")
	b.WriteString("```\n\n\n\n```\n\n")

	b.WriteString("## 3. Tham số Đầu vào (Request Body)\n\n")
	b.WriteString("_Liệt kê từng trường dữ liệu App cần gửi lên. Thêm/xóa dòng tùy số lượng tham số thực tế._\n\n")
	b.WriteString("| Tên trường | Kiểu dữ liệu (string/number/boolean/object) | Bắt buộc? (Có/Không) | Ràng buộc (độ dài, giá trị cho phép...) | Mô tả |\n")
	b.WriteString("|---|---|---|---|---|\n")
	b.WriteString("| _VD: username_ | _string_ | _Có_ | _3-32 ký tự_ | _Tên đăng nhập của user_ |\n")
	for i := 0; i < 4; i++ {
		b.WriteString("|  |  |  |  |  |\n")
	}
	b.WriteString("\n_Nếu API không cần tham số đầu vào, ghi rõ: \"Không có tham số\"._\n\n")

	b.WriteString("## 4. Dữ liệu Trả về khi Thành công (Response)\n\n")
	b.WriteString("_Mô tả hoặc viết mẫu JSON cho phần `data` trong response. Càng cụ thể, đội dev càng dễ cài đặt đúng ý._\n\n")
	b.WriteString("```json\n{\n\n}\n```\n\n")

	b.WriteString("## 5. Các Trường hợp Lỗi Nghiệp vụ Riêng (nếu có)\n\n")
	b.WriteString("_Những lỗi đặc thù của API này mà hệ thống chưa có sẵn (VD: \"Mã giảm giá đã hết hạn\", \"Tài khoản đã bị khóa\"...). " +
		"Bỏ trống nếu không có lỗi riêng — các lỗi hệ thống chung (sai chữ ký, thiếu tham số, vượt rate limit...) đã được xử lý sẵn, " +
		"không cần khai báo lại._\n\n")
	b.WriteString("| Tình huống lỗi | HTTP Status đề xuất | Thông báo hiển thị |\n")
	b.WriteString("|---|---|---|\n")
	fmt.Fprintf(&b, "| _VD: Email đã tồn tại_ | _409_ | _\"Email này đã được đăng ký.\"_ |\n")
	for i := 0; i < 3; i++ {
		b.WriteString("|  |  |  |\n")
	}
	b.WriteString("\n")

	b.WriteString("## 6. Ghi chú thêm\n\n")
	b.WriteString("```\n\n\n```\n\n")

	b.WriteString("---\n")
	b.WriteString("_Sau khi điền xong, gửi file này cho đội ngũ dev1002-api-center để được triển khai. " +
		"API sau khi cài đặt xong sẽ tự xuất hiện trong danh sách API của Workspace này trên Admin Dashboard._\n")

	return []byte(b.String())
}
