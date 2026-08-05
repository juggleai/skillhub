// Package migrations 提供内嵌 PostgreSQL schema 的顺序迁移能力。
package migrations

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const migrationLockID int64 = 7_304_113_227

//go:embed *.sql
var files embed.FS

// Run 按文件名顺序执行所有尚未应用的内嵌迁移。
func Run(ctx context.Context, pool *pgxpool.Pool) error {
	if _, err := pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migration (
			version VARCHAR(64) PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`); err != nil {
		return fmt.Errorf("创建迁移历史表: %w", err)
	}
	if _, err := pool.Exec(ctx, "SELECT pg_advisory_lock($1)", migrationLockID); err != nil {
		return fmt.Errorf("获取迁移锁: %w", err)
	}
	defer releaseLock(pool)

	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		return fmt.Errorf("读取内嵌迁移: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".sql") {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)

	applied, err := appliedVersions(ctx, pool)
	if err != nil {
		return err
	}
	for _, name := range pendingMigrationNames(names, applied) {
		if err := applyMigration(ctx, pool, name); err != nil {
			return err
		}
	}
	return nil
}

func appliedVersions(ctx context.Context, pool *pgxpool.Pool) (map[string]struct{}, error) {
	rows, err := pool.Query(ctx, "SELECT version FROM schema_migration")
	if err != nil {
		return nil, fmt.Errorf("查询迁移历史: %w", err)
	}
	defer rows.Close()
	applied := make(map[string]struct{})
	for rows.Next() {
		var version string
		if err := rows.Scan(&version); err != nil {
			return nil, fmt.Errorf("读取迁移版本: %w", err)
		}
		applied[version] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历迁移历史: %w", err)
	}
	return applied, nil
}

func pendingMigrationNames(names []string, applied map[string]struct{}) []string {
	pending := make([]string, 0, len(names))
	for _, name := range names {
		if _, exists := applied[name]; !exists {
			pending = append(pending, name)
		}
	}
	return pending
}

func applyMigration(ctx context.Context, pool *pgxpool.Pool, name string) error {
	content, err := files.ReadFile(name)
	if err != nil {
		return fmt.Errorf("读取迁移 %s: %w", name, err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("开启迁移 %s: %w", name, err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// TIPS: 基线 SQL 不包含函数体；按分号执行可保持 pgx 扩展协议兼容，并让错误定位到具体语句。
	for index, statement := range splitStatements(string(content)) {
		if _, err := tx.Exec(ctx, statement); err != nil {
			return fmt.Errorf("执行迁移 %s 第 %d 条语句: %w", name, index+1, err)
		}
	}
	if _, err := tx.Exec(ctx, "INSERT INTO schema_migration(version) VALUES ($1)", name); err != nil {
		return fmt.Errorf("记录迁移 %s: %w", name, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("提交迁移 %s: %w", name, err)
	}
	return nil
}

func splitStatements(content string) []string {
	parts := strings.Split(content, ";")
	statements := make([]string, 0, len(parts))
	for _, part := range parts {
		if statement := strings.TrimSpace(part); statement != "" {
			statements = append(statements, statement)
		}
	}
	return statements
}

func releaseLock(pool *pgxpool.Pool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = pool.Exec(ctx, "SELECT pg_advisory_unlock($1)", migrationLockID)
}
