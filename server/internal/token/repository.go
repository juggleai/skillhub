// Package token 提供个人 API Token 的签发、持久化与校验能力。
package token

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository 提供 API Token 的 PostgreSQL 数据访问能力。
type Repository struct {
	pool *pgxpool.Pool
}

// NewRepository 创建 API Token repository。
func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func (r *Repository) rotate(ctx context.Context, value Token) (Token, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Token{}, fmt.Errorf("开启 Token 轮换事务: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// TIPS: 锁定同名活动 Token，确保并发创建时始终只有一个可用密钥。
	if _, err := tx.Exec(ctx, `
		UPDATE api_token SET revoked_at = CURRENT_TIMESTAMP
		WHERE user_id = $1 AND lower(name) = lower($2) AND revoked_at IS NULL`, value.UserID, value.Name); err != nil {
		return Token{}, fmt.Errorf("撤销同名 Token: %w", err)
	}
	scopes, err := json.Marshal(value.Scopes)
	if err != nil {
		return Token{}, fmt.Errorf("序列化 Token scope: %w", err)
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO api_token(user_id, name, token_prefix, token_hash, scope_json, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, created_at`, value.UserID, value.Name, value.Prefix, value.Hash, scopes, value.ExpiresAt).
		Scan(&value.ID, &value.CreatedAt)
	if isUniqueViolation(err) {
		return Token{}, ErrConflict
	}
	if err != nil {
		return Token{}, fmt.Errorf("创建 API Token: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Token{}, fmt.Errorf("提交 Token 轮换事务: %w", err)
	}
	return value, nil
}

func (r *Repository) list(ctx context.Context, userID string, page, size int) ([]Token, int64, error) {
	var total int64
	if err := r.pool.QueryRow(ctx, `
		SELECT count(*) FROM api_token WHERE user_id = $1 AND revoked_at IS NULL`, userID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("统计 API Token: %w", err)
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id, user_id, name, token_prefix, scope_json, expires_at, last_used_at, created_at
		FROM api_token
		WHERE user_id = $1 AND revoked_at IS NULL
		ORDER BY created_at DESC
		LIMIT $2 OFFSET $3`, userID, size, page*size)
	if err != nil {
		return nil, 0, fmt.Errorf("查询 API Token: %w", err)
	}
	defer rows.Close()
	tokens := make([]Token, 0)
	for rows.Next() {
		var value Token
		var scopes []byte
		if err := rows.Scan(&value.ID, &value.UserID, &value.Name, &value.Prefix, &scopes, &value.ExpiresAt, &value.LastUsedAt, &value.CreatedAt); err != nil {
			return nil, 0, fmt.Errorf("读取 API Token: %w", err)
		}
		if err := json.Unmarshal(scopes, &value.Scopes); err != nil {
			return nil, 0, fmt.Errorf("解析 API Token scope: %w", err)
		}
		tokens = append(tokens, value)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("遍历 API Token: %w", err)
	}
	return tokens, total, nil
}

func (r *Repository) updateExpiration(ctx context.Context, id int64, userID string, expiresAt *time.Time) (Token, error) {
	var value Token
	var scopes []byte
	err := r.pool.QueryRow(ctx, `
		UPDATE api_token SET expires_at = $3
		WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL
		RETURNING id, user_id, name, token_prefix, scope_json, expires_at, last_used_at, created_at`, id, userID, expiresAt).
		Scan(&value.ID, &value.UserID, &value.Name, &value.Prefix, &scopes, &value.ExpiresAt, &value.LastUsedAt, &value.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Token{}, ErrNotFound
	}
	if err != nil {
		return Token{}, fmt.Errorf("更新 Token 有效期: %w", err)
	}
	if err := json.Unmarshal(scopes, &value.Scopes); err != nil {
		return Token{}, fmt.Errorf("解析 API Token scope: %w", err)
	}
	return value, nil
}

func (r *Repository) revoke(ctx context.Context, id int64, userID string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE api_token SET revoked_at = COALESCE(revoked_at, CURRENT_TIMESTAMP)
		WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		return fmt.Errorf("撤销 API Token: %w", err)
	}
	return nil
}

func (r *Repository) authenticate(ctx context.Context, tokenHash string, now time.Time) (AuthenticatedToken, error) {
	var value AuthenticatedToken
	var scopes []byte
	err := r.pool.QueryRow(ctx, `
		WITH valid_token AS (
			UPDATE api_token t SET last_used_at = $2
			FROM user_account u
			WHERE t.token_hash = $1 AND t.user_id = u.id AND u.status = 'ACTIVE'
			  AND t.revoked_at IS NULL AND (t.expires_at IS NULL OR t.expires_at > $2)
			RETURNING t.id, t.user_id, t.scope_json
		)
		SELECT vt.id, vt.user_id, vt.scope_json,
		       COALESCE(array_agg(r.code ORDER BY r.code) FILTER (WHERE r.code IS NOT NULL), ARRAY['USER']::varchar[])
		FROM valid_token vt
		LEFT JOIN user_role_binding b ON b.user_id = vt.user_id
		LEFT JOIN role r ON r.id = b.role_id
		GROUP BY vt.id, vt.user_id, vt.scope_json`, tokenHash, now).
		Scan(&value.ID, &value.UserID, &scopes, &value.PlatformRoles)
	if errors.Is(err, pgx.ErrNoRows) {
		return AuthenticatedToken{}, ErrUnauthorized
	}
	if err != nil {
		return AuthenticatedToken{}, fmt.Errorf("校验 Bearer Token: %w", err)
	}
	if err := json.Unmarshal(scopes, &value.Scopes); err != nil {
		return AuthenticatedToken{}, fmt.Errorf("解析 Bearer Token scope: %w", err)
	}
	return value, nil
}

func isUniqueViolation(err error) bool {
	var postgresError *pgconn.PgError
	return errors.As(err, &postgresError) && postgresError.Code == "23505"
}
