// Package admin hiện thực toàn bộ API phục vụ Admin Dashboard (control-plane):
// SCR-01..SCR-07 theo "Đặc tả Giao diện & Chức năng Admin Dashboard".
package admin

import (
	"github.com/gofiber/fiber/v2"
	"github.com/redis/go-redis/v9"

	"dev1002-api-center/core-api/internal/adminauth"
	"dev1002-api-center/core-api/internal/config"
	"dev1002-api-center/core-api/internal/cryptoutil"
	"dev1002-api-center/core-api/internal/database"
	"dev1002-api-center/core-api/internal/license"
	"dev1002-api-center/core-api/internal/storage"
	"dev1002-api-center/core-api/internal/workspaces"
)

type Handlers struct {
	DB      *database.DB
	Redis   *redis.Client
	Store   *workspaces.AppStore
	Issuer  *adminauth.Issuer
	Enc     *cryptoutil.Encryptor
	Cfg     *config.Config
	Storage *storage.Store
	License *license.Store
}

func New(db *database.DB, rdb *redis.Client, store *workspaces.AppStore, issuer *adminauth.Issuer, enc *cryptoutil.Encryptor, cfg *config.Config, storageStore *storage.Store, licenseStore *license.Store) *Handlers {
	return &Handlers{DB: db, Redis: rdb, Store: store, Issuer: issuer, Enc: enc, Cfg: cfg, Storage: storageStore, License: licenseStore}
}

func claimsFrom(c *fiber.Ctx) *adminauth.Claims {
	return c.Locals("admin_claims").(*adminauth.Claims)
}
