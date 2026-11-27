package config

import (
	"fmt"
	"os"
)

// Config tổng hợp toàn bộ biến môi trường cần thiết cho Core API.
type Config struct {
	AppEnv  string
	AppPort string

	DBHost     string
	DBPort     string
	DBName     string
	DBUser     string
	DBPassword string

	RedisHost     string
	RedisPort     string
	RedisPassword string

	AdminJWTSecret      string
	SecretEncryptionKey string
	PublicAPIBaseURL    string
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// Load đọc cấu hình từ biến môi trường tiến trình (nạp qua .env trong docker-compose).
func Load() (*Config, error) {
	c := &Config{
		AppEnv:  env("APP_ENV", "development"),
		AppPort: env("APP_PORT", "8080"),

		DBHost:     env("DB_HOST", "127.0.0.1"),
		DBPort:     env("DB_PORT", "5432"),
		DBName:     env("DB_NAME", "dev1002_center"),
		DBUser:     env("DB_USER", "dev1002_admin"),
		DBPassword: os.Getenv("DB_PASSWORD"),

		RedisHost:     env("REDIS_HOST", "127.0.0.1"),
		RedisPort:     env("REDIS_PORT", "6379"),
		RedisPassword: os.Getenv("REDIS_PASSWORD"),

		AdminJWTSecret:      os.Getenv("ADMIN_JWT_SECRET"),
		SecretEncryptionKey: os.Getenv("SECRET_ENCRYPTION_KEY"),
		PublicAPIBaseURL:    env("PUBLIC_API_BASE_URL", "https://api.yourdomain.com"),
	}

	if c.AdminJWTSecret == "" {
		return nil, fmt.Errorf("ADMIN_JWT_SECRET is required")
	}
	if c.SecretEncryptionKey == "" {
		return nil, fmt.Errorf("SECRET_ENCRYPTION_KEY is required")
	}
	return c, nil
}

func (c *Config) DatabaseURL() string {
	return fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=disable",
		c.DBUser, c.DBPassword, c.DBHost, c.DBPort, c.DBName)
}

func (c *Config) RedisAddr() string {
	return fmt.Sprintf("%s:%s", c.RedisHost, c.RedisPort)
}
