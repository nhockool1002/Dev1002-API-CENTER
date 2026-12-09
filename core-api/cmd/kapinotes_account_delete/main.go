// Command kapinotes_account_delete là phương án TẠM THỜI để xoá tay 1 tài khoản KapiNotes
// theo đúng quy tắc hard-delete của API ACCOUNT_DELETE (internal/workspaces/kapinotes/account.go)
// — dùng cho các yêu cầu xoá đến qua email (nhut.nguyenminh.it@gmail.com, tiêu đề "KapiNotes
// account deletion") trước khi app có API này, hoặc để admin xử lý ngay nếu client gặp trục trặc.
//
// Gọi thẳng kapinotes.HardDeleteAccountData (CÙNG một hàm mà API ACCOUNT_DELETE dùng) để không
// có 2 đường xoá dữ liệu lệch nhau — xoá file sao lưu + mọi PDF chia sẻ trên R2 rồi xoá bản ghi
// users (CASCADE lo devices/shared_notes). Không ký HMAC/đi qua Gateway vì đây là job nội bộ do
// admin tự chạy trên máy chủ, giống cmd/seedimport.
//
// Cách dùng:
//
//	go run ./cmd/kapinotes_account_delete -username <username>
//
// In ra JSON kết quả: {"username":...,"user_id":...,"deleted":true,"deleted_at":"..."}.
// Không tìm thấy username -> báo lỗi rõ ràng, không làm gì khác.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"dev1002-api-center/core-api/internal/config"
	"dev1002-api-center/core-api/internal/cryptoutil"
	"dev1002-api-center/core-api/internal/database"
	"dev1002-api-center/core-api/internal/storage"
	"dev1002-api-center/core-api/internal/workspaces/kapinotes"
)

const appCode = "kapinotes"

func main() {
	username := flag.String("username", "", "Username KapiNotes cần xoá vĩnh viễn (bắt buộc)")
	confirm := flag.Bool("yes", false, "Xác nhận thực sự xoá — thiếu cờ này chỉ in ra thông tin tài khoản rồi dừng (dry-run)")
	flag.Parse()

	u := strings.ToLower(strings.TrimSpace(*username))
	if u == "" {
		log.Fatal("usage: kapinotes_account_delete -username <username> [-yes]")
	}

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	ctx := context.Background()
	db, err := database.Connect(ctx, cfg.DatabaseURL())
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer db.Close()

	enc, err := cryptoutil.NewEncryptor(cfg.SecretEncryptionKey)
	if err != nil {
		log.Fatalf("encryptor: %v", err)
	}
	storageStore := storage.NewStore(db, enc)
	set, err := storageStore.Load(ctx)
	if err != nil {
		log.Fatalf("load storage settings: %v", err)
	}

	schema := database.SchemaName(appCode)

	var userID string
	lookupErr := db.WithAppSchema(ctx, schema, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT id FROM users WHERE username = $1`, u).Scan(&userID)
	})
	if lookupErr != nil {
		if errors.Is(lookupErr, pgx.ErrNoRows) {
			log.Fatalf("không tìm thấy username %q trong kapinotes — không có gì để xoá", u)
		}
		log.Fatalf("tra cứu username %q: %v", u, lookupErr)
	}

	fmt.Printf("Tìm thấy tài khoản: username=%s user_id=%s\n", u, userID)
	if !*confirm {
		fmt.Println("Dry-run (không truyền -yes) — chưa xoá gì cả. Chạy lại kèm -yes để xoá vĩnh viễn.")
		return
	}

	deletedAt := time.Now().UTC()
	deleteErr := db.WithAppSchema(ctx, schema, func(tx pgx.Tx) error {
		return kapinotes.HardDeleteAccountData(ctx, tx, set, userID)
	})
	if deleteErr != nil {
		log.Fatalf("xoá tài khoản %q thất bại (không có gì bị xoá, transaction đã rollback): %v", u, deleteErr)
	}

	out, _ := json.Marshal(map[string]interface{}{
		"username":   u,
		"user_id":    userID,
		"deleted":    true,
		"deleted_at": deletedAt.Format(time.RFC3339),
	})
	fmt.Println(string(out))
}
