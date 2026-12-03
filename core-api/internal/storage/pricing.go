package storage

// StandardStorageUSDPerGBMonth là đơn giá lưu trữ Cloudflare R2 Standard (USD/GB/tháng),
// theo bảng giá công khai tại https://developers.cloudflare.com/r2/pricing/ (không có phí
// egress). Chưa trừ hạn mức miễn phí 10GB/tháng: hạn mức này tính theo toàn bộ bucket dùng
// chung cho mọi app, không có cách chia hợp lý về cho riêng từng app, nên số liệu trả về là
// chi phí lưu trữ "thô" của riêng app đó nếu tính độc lập — chỉ mang tính ước tính tham khảo.
const StandardStorageUSDPerGBMonth = 0.015

const bytesPerGB = 1024 * 1024 * 1024

// EstimateMonthlyStorageCostUSD ước tính chi phí lưu trữ R2 hàng tháng của một app dựa trên
// tổng dung lượng (bytes) hiện có trong folder riêng của app đó.
func EstimateMonthlyStorageCostUSD(totalBytes int64) float64 {
	gb := float64(totalBytes) / float64(bytesPerGB)
	return gb * StandardStorageUSDPerGBMonth
}
