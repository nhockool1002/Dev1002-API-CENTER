// Command server khởi chạy dev1002-api-center Core API: Admin Dashboard API
// (control-plane, /admin/*) và Gateway đa ứng dụng (data-plane, /api/v1/*).
package main

import (
	"context"
	"log"
	"os/signal"
	"syscall"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/redis/go-redis/v9"

	"dev1002-api-center/core-api/internal/admin"
	"dev1002-api-center/core-api/internal/adminauth"
	"dev1002-api-center/core-api/internal/config"
	"dev1002-api-center/core-api/internal/cryptoutil"
	"dev1002-api-center/core-api/internal/database"
	"dev1002-api-center/core-api/internal/license"
	"dev1002-api-center/core-api/internal/middleware"
	"dev1002-api-center/core-api/internal/response"
	"dev1002-api-center/core-api/internal/storage"
	"dev1002-api-center/core-api/internal/workspaces"

	apperrors "dev1002-api-center/core-api/internal/errors"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	db, err := database.Connect(ctx, cfg.DatabaseURL())
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer db.Close()

	if err := db.RunCoreMigrations(ctx, "migrations/core"); err != nil {
		log.Fatalf("core migrations: %v", err)
	}

	rdb := redis.NewClient(&redis.Options{
		Addr:     cfg.RedisAddr(),
		Password: cfg.RedisPassword,
	})
	if err := rdb.Ping(ctx).Err(); err != nil {
		log.Fatalf("redis: %v", err)
	}
	defer rdb.Close()

	enc, err := cryptoutil.NewEncryptor(cfg.SecretEncryptionKey)
	if err != nil {
		log.Fatalf("encryptor: %v", err)
	}

	store := workspaces.NewAppStore(db, rdb, enc)
	workspaces.SetRedisClient(rdb)
	registry := workspaces.NewRegistry()
	if err := workspaces.ApplyMigrations(ctx, db); err != nil {
		log.Printf("apply app migrations: %v", err)
	}
	if err := workspaces.ApplyUserLockColumns(ctx, db); err != nil {
		log.Printf("apply user lock columns: %v", err)
	}
	if err := workspaces.SyncEndpoints(ctx, db); err != nil {
		log.Printf("sync endpoints: %v", err)
	}
	issuer := adminauth.NewIssuer(cfg.AdminJWTSecret)
	storageStore := storage.NewStore(db, enc)
	workspaces.SetStorageStore(storageStore)
	licenseStore := license.NewStore(db, rdb, enc, cfg.SecretEncryptionKey)
	adminHandlers := admin.New(db, rdb, store, issuer, enc, cfg, storageStore, licenseStore)

	app := fiber.New(fiber.Config{
		AppName:               "dev1002-api-center",
		DisableStartupMessage: cfg.AppEnv == "production",
		ErrorHandler:          fiberErrorHandler,
		// 520MB: đủ cho các API truyền file nhị phân thuần lớn (VD: backup ghi chú của
		// kapinotes, tối đa 500MB + 20MB dư). Nhớ tăng tương ứng client_max_body_size ở
		// Nginx (aaPanel) nếu thấp hơn giá trị này.
		BodyLimit: 520 * 1024 * 1024,
	})
	app.Use(cors.New())
	app.Use(middleware.RequestIDLogger(db, rdb))

	app.Get("/healthz", func(c *fiber.Ctx) error {
		return response.Success(c, "OK", fiber.Map{"service": "dev1002-api-center", "status": "healthy"})
	})

	// Control-plane: Admin Dashboard API.
	adminHandlers.RegisterRoutes(app, issuer)

	// Data-plane: Gateway đa ứng dụng — Workspace Guard -> Endpoint Resolver ->
	// Signature & Anti-Replay -> Rate Limiter -> Schema Router & Handler Execution.
	app.All("/api/v1/:app_code/*",
		middleware.WorkspaceGuard(store),
		middleware.EndpointResolver(store),
		middleware.SignatureAntiReplay(store),
		middleware.RateLimiter(store),
		middleware.Dispatch(db, store, registry),
	)

	go func() {
		addr := ":" + cfg.AppPort
		log.Printf("dev1002-api-center listening on %s (env=%s)", addr, cfg.AppEnv)
		if err := app.Listen(addr); err != nil {
			log.Fatalf("listen: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("shutting down gracefully...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = app.ShutdownWithContext(shutdownCtx)
}

func fiberErrorHandler(c *fiber.Ctx, err error) error {
	if appErr, ok := err.(*apperrors.AppError); ok {
		return response.Fail(c, appErr)
	}
	if fiberErr, ok := err.(*fiber.Error); ok {
		return response.Fail(c, apperrors.New(fiberErr.Code, "SYS_HTTP_ERROR", fiberErr.Message))
	}
	log.Printf("unhandled error: %v", err)
	return response.Fail(c, apperrors.ErrInternal)
}
