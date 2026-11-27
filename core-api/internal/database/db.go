package database

import (
	"context"
	"fmt"
	"regexp"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type DB struct {
	Pool *pgxpool.Pool
}

func Connect(ctx context.Context, dsn string) (*DB, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("connect postgres: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	return &DB{Pool: pool}, nil
}

func (db *DB) Close() {
	db.Pool.Close()
}

// AppCodePattern giới hạn app_code: chữ thường bắt đầu, theo sau là chữ thường/số/gạch dưới, 1-29 ký tự nữa.
var AppCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,29}$`)

// SchemaName suy ra tên schema PostgreSQL an toàn từ app_code đã được validate.
func SchemaName(appCode string) string {
	return "app_" + appCode
}

// WithAppSchema mở một Transaction, đặt search_path cục bộ trỏ vào schema của app
// (Zero Cross-Schema Leakage, mục 3.2) rồi thực thi fn. search_path tự động được
// Postgres reset khi Transaction kết thúc hoặc connection trả về pool.
func (db *DB) WithAppSchema(ctx context.Context, schemaName string, fn func(tx pgx.Tx) error) error {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	if _, err := tx.Exec(ctx, `SELECT set_config('search_path', $1, true)`, schemaName+",public"); err != nil {
		return fmt.Errorf("set search_path: %w", err)
	}
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// WithTx chạy fn trong một Transaction trên schema core (mặc định).
func (db *DB) WithTx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
