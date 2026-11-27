package database

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/jackc/pgx/v5"
)

// RunCoreMigrations thực thi tuần tự các file .sql trong migrations/core khi server khởi động
// (idempotent nhờ IF NOT EXISTS / ON CONFLICT trong từng file).
func (db *DB) RunCoreMigrations(ctx context.Context, dir string) error {
	files, err := sqlFilesSorted(dir)
	if err != nil {
		return err
	}
	for _, f := range files {
		sqlBytes, err := os.ReadFile(f)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", f, err)
		}
		if _, err := db.Pool.Exec(ctx, string(sqlBytes)); err != nil {
			return fmt.Errorf("apply migration %s: %w", f, err)
		}
	}
	return nil
}

// RunAppTemplateMigrations tạo schema mới cho app_code và áp dụng bộ migration nền tảng
// (users, devices, app_configs) bên trong cùng Transaction đã set search_path.
func (db *DB) RunAppTemplateMigrations(ctx context.Context, tx pgx.Tx, templateDir string) error {
	files, err := sqlFilesSorted(templateDir)
	if err != nil {
		return err
	}
	for _, f := range files {
		sqlBytes, err := os.ReadFile(f)
		if err != nil {
			return fmt.Errorf("read app template migration %s: %w", f, err)
		}
		if _, err := tx.Exec(ctx, string(sqlBytes)); err != nil {
			return fmt.Errorf("apply app template migration %s: %w", f, err)
		}
	}
	return nil
}

func sqlFilesSorted(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read migrations dir %s: %w", dir, err)
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".sql" {
			files = append(files, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(files)
	return files, nil
}
