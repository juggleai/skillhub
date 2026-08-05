package account

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository 提供用户治理、密码重置与账号合并的数据访问。
type Repository struct{ pool *pgxpool.Pool }

// NewRepository 创建账号 repository。
func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

func (r *Repository) listUsers(ctx context.Context, search, status string, page, size int) ([]UserSummary, int64, error) {
	pattern := "%" + strings.ToLower(search) + "%"
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM user_account
		WHERE ($1 = '' OR lower(username) LIKE $3 OR lower(COALESCE(email,'')) LIKE $3)
		AND ($2 = '' OR status = $2)`, search, status, pattern).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("统计用户: %w", err)
	}
	rows, err := r.pool.Query(ctx, `SELECT u.id,u.username,COALESCE(u.email,''),u.status,u.created_at,
		COALESCE(array_agg(ro.code ORDER BY ro.code) FILTER (WHERE ro.code IS NOT NULL),ARRAY['USER']::varchar[])
		FROM user_account u LEFT JOIN user_role_binding b ON b.user_id=u.id LEFT JOIN role ro ON ro.id=b.role_id
		WHERE ($1 = '' OR lower(u.username) LIKE $3 OR lower(COALESCE(u.email,'')) LIKE $3) AND ($2 = '' OR u.status=$2)
		GROUP BY u.id ORDER BY u.created_at DESC LIMIT $4 OFFSET $5`, search, status, pattern, size, page*size)
	if err != nil {
		return nil, 0, fmt.Errorf("查询用户: %w", err)
	}
	defer rows.Close()
	items := make([]UserSummary, 0)
	for rows.Next() {
		var value UserSummary
		if err := rows.Scan(&value.ID, &value.Username, &value.Email, &value.Status, &value.CreatedAt, &value.PlatformRoles); err != nil {
			return nil, 0, fmt.Errorf("读取用户: %w", err)
		}
		items = append(items, value)
	}
	return items, total, rows.Err()
}

func (r *Repository) updateStatus(ctx context.Context, actorID, userID, status, requestID string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	command, err := tx.Exec(ctx, `UPDATE user_account SET status=$2,updated_at=CURRENT_TIMESTAMP WHERE id=$1 AND system_account=FALSE`, userID, status)
	if err != nil {
		return fmt.Errorf("更新用户状态: %w", err)
	}
	if command.RowsAffected() != 1 {
		return ErrNotFound
	}
	if _, err = tx.Exec(ctx, `INSERT INTO audit_log(actor_user_id,action,target_type,target_id,request_id,detail_json) VALUES($1,'USER_STATUS_UPDATED','USER',$2,$3,jsonb_build_object('status',$4::text))`, actorID, userID, requestID, status); err != nil {
		return fmt.Errorf("记录用户状态审计: %w", err)
	}
	return tx.Commit(ctx)
}

func (r *Repository) updateRole(ctx context.Context, actorID, userID, role, requestID string, actorIsSuperAdmin bool) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var system bool
	if err = tx.QueryRow(ctx, "SELECT system_account FROM user_account WHERE id=$1 FOR UPDATE", userID).Scan(&system); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if system {
		return ErrForbidden
	}
	var targetSuper bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM user_role_binding b JOIN role r ON r.id=b.role_id WHERE b.user_id=$1 AND r.code='SUPER_ADMIN')`, userID).Scan(&targetSuper); err != nil {
		return err
	}
	if targetSuper && !actorIsSuperAdmin {
		return ErrForbidden
	}
	if _, err = tx.Exec(ctx, "DELETE FROM user_role_binding WHERE user_id=$1", userID); err != nil {
		return err
	}
	if role != "USER" {
		command, execErr := tx.Exec(ctx, `INSERT INTO user_role_binding(user_id,role_id) SELECT $1,id FROM role WHERE code=$2`, userID, role)
		if execErr != nil {
			return execErr
		}
		if command.RowsAffected() != 1 {
			return ErrInvalidInput
		}
	}
	if _, err = tx.Exec(ctx, `INSERT INTO audit_log(actor_user_id,action,target_type,target_id,request_id,detail_json) VALUES($1,'USER_ROLE_UPDATED','USER',$2,$3,jsonb_build_object('role',$4::text))`, actorID, userID, requestID, role); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *Repository) findResetUser(ctx context.Context, email string) (string, bool, error) {
	var id string
	err := r.pool.QueryRow(ctx, `SELECT u.id FROM user_account u JOIN local_credential c ON c.user_id=u.id WHERE lower(u.email)=lower($1) AND u.status='ACTIVE' AND u.system_account=FALSE`, email).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return id, true, nil
}

func (r *Repository) resetTarget(ctx context.Context, userID string) (string, bool, error) {
	var email string
	err := r.pool.QueryRow(ctx, `SELECT COALESCE(u.email,'') FROM user_account u JOIN local_credential c ON c.user_id=u.id WHERE u.id=$1 AND u.status='ACTIVE' AND u.system_account=FALSE`, userID).Scan(&email)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, ErrNotFound
	}
	if err != nil {
		return "", false, err
	}
	return email, email != "", nil
}

func (r *Repository) createReset(ctx context.Context, userID, hash string, expires time.Time) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, `UPDATE password_reset_request SET used_at=CURRENT_TIMESTAMP WHERE user_id=$1 AND used_at IS NULL`, userID); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO password_reset_request(user_id,token_hash,expires_at) VALUES($1,$2,$3)`, userID, hash, expires); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *Repository) createAdminReset(ctx context.Context, actorID, userID, hash string, expires time.Time, requestID string) error {
	if err := r.createReset(ctx, userID, hash, expires); err != nil {
		return err
	}
	_, err := r.pool.Exec(ctx, `INSERT INTO audit_log(actor_user_id,action,target_type,target_id,request_id) VALUES($1,'PASSWORD_RESET_REQUESTED','USER',$2,$3)`, actorID, userID, requestID)
	return err
}

func (r *Repository) consumeReset(ctx context.Context, email, hash, passwordHash string, now time.Time) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var requestID int64
	var userID string
	err = tx.QueryRow(ctx, `SELECT pr.id,pr.user_id FROM password_reset_request pr JOIN user_account u ON u.id=pr.user_id WHERE lower(u.email)=lower($1) AND pr.token_hash=$2 AND pr.used_at IS NULL AND pr.expires_at>$3 ORDER BY pr.created_at DESC LIMIT 1 FOR UPDATE OF pr`, email, hash, now).Scan(&requestID, &userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrInvalidCode
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE local_credential SET password_hash=$2,password_changed_at=$3,updated_at=$3 WHERE user_id=$1`, userID, passwordHash, now); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE password_reset_request SET used_at=$2 WHERE user_id=$1 AND used_at IS NULL`, userID, now); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM session_record WHERE user_id=$1`, userID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *Repository) initiateMerge(ctx context.Context, primary, identifier, hash string, expires time.Time) (MergeResult, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return MergeResult{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var secondary string
	if strings.Contains(identifier, ":") {
		parts := strings.SplitN(identifier, ":", 2)
		err = tx.QueryRow(ctx, `SELECT user_id FROM identity_binding WHERE provider_code=$1 AND subject=$2`, parts[0], parts[1]).Scan(&secondary)
	} else {
		err = tx.QueryRow(ctx, `SELECT id FROM user_account WHERE lower(username)=lower($1)`, identifier).Scan(&secondary)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return MergeResult{}, ErrNotFound
	}
	if err != nil {
		return MergeResult{}, err
	}
	if secondary == primary {
		return MergeResult{}, ErrInvalidInput
	}
	var primaryStatus, secondaryStatus string
	var bothCredentials bool
	if err = tx.QueryRow(ctx, `SELECT p.status,s.status,EXISTS(SELECT 1 FROM local_credential WHERE user_id=p.id) AND EXISTS(SELECT 1 FROM local_credential WHERE user_id=s.id) FROM user_account p,user_account s WHERE p.id=$1 AND s.id=$2`, primary, secondary).Scan(&primaryStatus, &secondaryStatus, &bothCredentials); err != nil {
		return MergeResult{}, ErrNotFound
	}
	if primaryStatus != "ACTIVE" || secondaryStatus != "ACTIVE" || bothCredentials {
		return MergeResult{}, ErrConflict
	}
	var result MergeResult
	err = tx.QueryRow(ctx, `INSERT INTO account_merge_request(source_user_id,target_user_id,verification_token_hash,expires_at) VALUES($1,$2,$3,$4) RETURNING id,expires_at`, secondary, primary, hash, expires).Scan(&result.MergeRequestID, &result.ExpiresAt)
	if err != nil {
		return MergeResult{}, err
	}
	result.SecondaryUserID = secondary
	if err = tx.Commit(ctx); err != nil {
		return MergeResult{}, err
	}
	return result, nil
}

func (r *Repository) verifyMerge(ctx context.Context, primary string, id int64, hash string, now time.Time) error {
	command, err := r.pool.Exec(ctx, `UPDATE account_merge_request SET status='VERIFIED',verified_at=$4 WHERE id=$1 AND target_user_id=$2 AND verification_token_hash=$3 AND status='PENDING' AND expires_at>$4`, id, primary, hash, now)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return ErrInvalidCode
	}
	return nil
}

func (r *Repository) confirmMerge(ctx context.Context, primary string, id int64, now time.Time) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var secondary string
	err = tx.QueryRow(ctx, `SELECT source_user_id FROM account_merge_request WHERE id=$1 AND target_user_id=$2 AND status='VERIFIED' FOR UPDATE`, id, primary).Scan(&secondary)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	// TIPS: 先合并可能冲突的关系表，再迁移一对一凭据，避免唯一约束留下半完成状态。
	steps := []struct {
		query string
		args  []any
	}{
		{`UPDATE identity_binding SET user_id=$1,updated_at=$3 WHERE user_id=$2`, []any{primary, secondary, now}},
		{`UPDATE api_token SET revoked_at=COALESCE(revoked_at,$3) WHERE user_id=$2 AND revoked_at IS NULL AND lower(name) IN (SELECT lower(name) FROM api_token WHERE user_id=$1 AND revoked_at IS NULL)`, []any{primary, secondary, now}},
		{`UPDATE api_token SET user_id=$1 WHERE user_id=$2`, []any{primary, secondary}},
		{`INSERT INTO user_role_binding(user_id,role_id) SELECT $1,role_id FROM user_role_binding WHERE user_id=$2 ON CONFLICT DO NOTHING`, []any{primary, secondary}},
		{`DELETE FROM user_role_binding WHERE user_id=$1`, []any{secondary}},
		{`WITH moved AS (DELETE FROM namespace_member WHERE user_id=$2 RETURNING namespace_id,role) INSERT INTO namespace_member(namespace_id,user_id,role) SELECT namespace_id,$1,role FROM moved ON CONFLICT(namespace_id,user_id) DO UPDATE SET role=CASE WHEN EXCLUDED.role='OWNER' THEN 'OWNER' WHEN namespace_member.role='OWNER' THEN 'OWNER' WHEN EXCLUDED.role='ADMIN' THEN 'ADMIN' ELSE namespace_member.role END`, []any{primary, secondary}},
		{`UPDATE local_credential SET user_id=$1 WHERE user_id=$2`, []any{primary, secondary}},
		{`UPDATE user_account SET status='MERGED',merged_to_user_id=$1,updated_at=$3 WHERE id=$2`, []any{primary, secondary, now}},
		{`UPDATE account_merge_request SET status='COMPLETED',completed_at=$2,verification_token_hash=md5(id::text || clock_timestamp()::text) || md5(clock_timestamp()::text || id::text) WHERE id=$1`, []any{id, now}},
	}
	for index, step := range steps {
		if _, err = tx.Exec(ctx, step.query, step.args...); err != nil {
			return fmt.Errorf("合并账号步骤 %d: %w", index+1, err)
		}
	}
	return tx.Commit(ctx)
}
