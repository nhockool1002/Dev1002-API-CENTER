package workspaces

import "github.com/redis/go-redis/v9"

// globalRedisClient cho phép business handler (HandlerFunc) của từng app tự áp dụng rate
// limit/cơ chế riêng bằng Redis (VD: giới hạn ~2 req/giây/user cho API MFA của kbookmark)
// mà không cần đổi chữ ký HandlerFunc — cùng kiểu package-level state như globalStorageStore.
var globalRedisClient *redis.Client

// SetRedisClient được gọi đúng 1 lần ở cmd/server/main.go, ngay sau khi dựng Redis client.
func SetRedisClient(rdb *redis.Client) {
	globalRedisClient = rdb
}

// Redis trả về Redis client dùng chung cho toàn hệ thống.
func Redis() *redis.Client {
	return globalRedisClient
}
