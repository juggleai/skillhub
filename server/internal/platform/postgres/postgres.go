// Package postgres 提供 PostgreSQL 连接池与事务边界。
package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// DB 封装 SkillHub 使用的 PostgreSQL 连接池。
type DB struct {
	pool *pgxpool.Pool
}

// Open 创建连接池并验证 PostgreSQL 可用性。
func Open(ctx context.Context, databaseURL string) (*DB, error) {
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("解析数据库连接配置: %w", err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("创建数据库连接池: %w", err)
	}
	database := &DB{pool: pool}
	if err := database.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return database, nil
}

// Pool 返回底层 pgx 连接池，供 repository 和 migration 使用。
func (d *DB) Pool() *pgxpool.Pool {
	return d.pool
}

// Ping 检查 PostgreSQL 连接是否可用。
func (d *DB) Ping(ctx context.Context) error {
	if err := d.pool.Ping(ctx); err != nil {
		return fmt.Errorf("检查数据库连接: %w", err)
	}
	return nil
}

// Close 关闭连接池并释放连接。
func (d *DB) Close() {
	d.pool.Close()
}

// WithinTx 在单个事务中执行函数，并根据返回结果提交或回滚。
func (d *DB) WithinTx(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := d.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("开启数据库事务: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("提交数据库事务: %w", err)
	}
	return nil
}
