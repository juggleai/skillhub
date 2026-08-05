package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var errIdentityConflict = errors.New("用户身份已存在")

type localIdentity struct {
	User
	PasswordHash string
}

type persistedSession struct {
	User
	CSRFHash string
}

// IdentityBinding 描述平台用户与外部身份提供方账号的绑定关系。
type IdentityBinding struct {
	ID           int64
	UserID       string
	ProviderCode string
	Subject      string
	LoginName    string
	ExtraJSON    []byte
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Repository 提供本地认证所需的 PostgreSQL 数据访问。
type Repository struct {
	pool *pgxpool.Pool
}

// NewRepository 创建本地认证 repository。
func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

// BindIdentity 新建或更新外部身份绑定，且不允许同一 provider subject 被转绑到其他用户。
func (r *Repository) BindIdentity(ctx context.Context, binding IdentityBinding) (IdentityBinding, error) {
	if len(binding.ExtraJSON) == 0 {
		binding.ExtraJSON = []byte("{}")
	}
	err := r.pool.QueryRow(ctx, `
		INSERT INTO identity_binding(user_id, provider_code, subject, login_name, extra_json)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (provider_code, subject) DO UPDATE
		SET login_name = EXCLUDED.login_name, extra_json = EXCLUDED.extra_json, updated_at = CURRENT_TIMESTAMP
		WHERE identity_binding.user_id = EXCLUDED.user_id
		RETURNING id, created_at, updated_at`, binding.UserID, binding.ProviderCode, binding.Subject, binding.LoginName, binding.ExtraJSON).
		Scan(&binding.ID, &binding.CreatedAt, &binding.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) || isUniqueViolation(err) {
		return IdentityBinding{}, ErrIdentityConflict
	}
	if err != nil {
		return IdentityBinding{}, fmt.Errorf("保存身份绑定: %w", err)
	}
	return binding, nil
}

// FindIdentityBinding 按提供方和 subject 查询身份绑定。
func (r *Repository) FindIdentityBinding(ctx context.Context, providerCode, subject string) (IdentityBinding, error) {
	var binding IdentityBinding
	err := r.pool.QueryRow(ctx, `
		SELECT id, user_id, provider_code, subject, COALESCE(login_name, ''), extra_json, created_at, updated_at
		FROM identity_binding WHERE provider_code = $1 AND subject = $2`, providerCode, subject).Scan(
		&binding.ID, &binding.UserID, &binding.ProviderCode, &binding.Subject, &binding.LoginName,
		&binding.ExtraJSON, &binding.CreatedAt, &binding.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return IdentityBinding{}, ErrInvalidCredentials
	}
	if err != nil {
		return IdentityBinding{}, fmt.Errorf("查询身份绑定: %w", err)
	}
	return binding, nil
}

// ListIdentityBindings 返回用户拥有的全部外部身份绑定。
func (r *Repository) ListIdentityBindings(ctx context.Context, userID string) ([]IdentityBinding, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, user_id, provider_code, subject, COALESCE(login_name, ''), extra_json, created_at, updated_at
		FROM identity_binding WHERE user_id = $1 ORDER BY id`, userID)
	if err != nil {
		return nil, fmt.Errorf("查询用户身份绑定: %w", err)
	}
	defer rows.Close()
	bindings := make([]IdentityBinding, 0)
	for rows.Next() {
		var binding IdentityBinding
		if err := rows.Scan(&binding.ID, &binding.UserID, &binding.ProviderCode, &binding.Subject, &binding.LoginName, &binding.ExtraJSON, &binding.CreatedAt, &binding.UpdatedAt); err != nil {
			return nil, fmt.Errorf("读取用户身份绑定: %w", err)
		}
		bindings = append(bindings, binding)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历用户身份绑定: %w", err)
	}
	return bindings, nil
}

// FindPlatformRoles 返回用户的平台角色；没有显式角色时返回基础 USER 角色。
func (r *Repository) FindPlatformRoles(ctx context.Context, userID string) ([]string, error) {
	return r.findRoles(ctx, userID)
}

// FindUser 按用户 ID 返回可对外展示的账号资料。
func (r *Repository) FindUser(ctx context.Context, userID string) (User, error) {
	var user User
	err := r.pool.QueryRow(ctx, `SELECT id,username,display_name,COALESCE(email,''),COALESCE(avatar_url,''),status FROM user_account WHERE id=$1`, userID).Scan(&user.ID, &user.Username, &user.DisplayName, &user.Email, &user.AvatarURL, &user.Status)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrUnauthorized
	}
	if err != nil {
		return User{}, fmt.Errorf("查询用户: %w", err)
	}
	user.PlatformRoles, err = r.findRoles(ctx, userID)
	return user, err
}

func (r *Repository) createLocalUser(ctx context.Context, user User, passwordHash string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("开启注册事务: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	_, err = tx.Exec(ctx, `
		INSERT INTO user_account(id, username, display_name, email, status)
		VALUES ($1, $2, $3, $4, 'ACTIVE')`,
		user.ID, user.Username, user.DisplayName, user.Email)
	if isUniqueViolation(err) {
		return errIdentityConflict
	}
	if err != nil {
		return fmt.Errorf("创建用户: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO local_credential(user_id, password_hash)
		VALUES ($1, $2)`, user.ID, passwordHash); err != nil {
		return fmt.Errorf("创建本地凭据: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("提交注册事务: %w", err)
	}
	return nil
}

func (r *Repository) findLocalIdentity(ctx context.Context, username string) (localIdentity, error) {
	return r.findLocalIdentityBy(ctx, "lower(u.username) = lower($1)", username)
}

func (r *Repository) findLocalIdentityByUserID(ctx context.Context, userID string) (localIdentity, error) {
	return r.findLocalIdentityBy(ctx, "u.id = $1", userID)
}

func (r *Repository) findLocalIdentityBy(ctx context.Context, predicate, value string) (localIdentity, error) {
	var identity localIdentity
	query := `
		SELECT u.id, u.username, u.display_name, COALESCE(u.email, ''), COALESCE(u.avatar_url, ''),
		       u.status, c.password_hash
		FROM user_account u
		JOIN local_credential c ON c.user_id = u.id
		WHERE ` + predicate
	err := r.pool.QueryRow(ctx, query, value).Scan(
		&identity.ID,
		&identity.Username,
		&identity.DisplayName,
		&identity.Email,
		&identity.AvatarURL,
		&identity.Status,
		&identity.PasswordHash,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return localIdentity{}, ErrInvalidCredentials
	}
	if err != nil {
		return localIdentity{}, fmt.Errorf("查询本地用户: %w", err)
	}
	roles, err := r.findRoles(ctx, identity.ID)
	if err != nil {
		return localIdentity{}, err
	}
	identity.PlatformRoles = roles
	return identity, nil
}

func (r *Repository) updatePassword(ctx context.Context, userID, passwordHash string) error {
	command, err := r.pool.Exec(ctx, `
		UPDATE local_credential
		SET password_hash = $2, password_changed_at = CURRENT_TIMESTAMP, updated_at = CURRENT_TIMESTAMP
		WHERE user_id = $1`, userID, passwordHash)
	if err != nil {
		return fmt.Errorf("更新本地密码: %w", err)
	}
	if command.RowsAffected() != 1 {
		return ErrUnauthorized
	}
	return nil
}

func (r *Repository) createSession(ctx context.Context, tokenHash, csrfHash, userID string, expiresAt time.Time) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO session_record(token_hash, csrf_hash, user_id, expires_at)
		VALUES ($1, $2, $3, $4)`, tokenHash, csrfHash, userID, expiresAt)
	if err != nil {
		return fmt.Errorf("创建登录会话: %w", err)
	}
	return nil
}

func (r *Repository) findBySession(ctx context.Context, tokenHash string) (persistedSession, error) {
	var session persistedSession
	err := r.pool.QueryRow(ctx, `
		SELECT u.id, u.username, u.display_name, COALESCE(u.email, ''), COALESCE(u.avatar_url, ''),
		       u.status, s.csrf_hash
		FROM session_record s
		JOIN user_account u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND s.expires_at > CURRENT_TIMESTAMP`, tokenHash).Scan(
		&session.ID,
		&session.Username,
		&session.DisplayName,
		&session.Email,
		&session.AvatarURL,
		&session.Status,
		&session.CSRFHash,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return persistedSession{}, ErrUnauthorized
	}
	if err != nil {
		return persistedSession{}, fmt.Errorf("查询登录会话: %w", err)
	}
	roles, err := r.findRoles(ctx, session.ID)
	if err != nil {
		return persistedSession{}, err
	}
	session.PlatformRoles = roles
	return session, nil
}

func (r *Repository) deleteSession(ctx context.Context, tokenHash string) error {
	if _, err := r.pool.Exec(ctx, "DELETE FROM session_record WHERE token_hash = $1", tokenHash); err != nil {
		return fmt.Errorf("删除登录会话: %w", err)
	}
	return nil
}

func (r *Repository) findRoles(ctx context.Context, userID string) ([]string, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT r.code
		FROM user_role_binding b
		JOIN role r ON r.id = b.role_id
		WHERE b.user_id = $1
		ORDER BY r.code`, userID)
	if err != nil {
		return nil, fmt.Errorf("查询平台角色: %w", err)
	}
	defer rows.Close()
	roles := make([]string, 0)
	for rows.Next() {
		var role string
		if err := rows.Scan(&role); err != nil {
			return nil, fmt.Errorf("读取平台角色: %w", err)
		}
		roles = append(roles, role)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历平台角色: %w", err)
	}
	if len(roles) == 0 {
		roles = append(roles, "USER")
	}
	return roles, nil
}

func isUniqueViolation(err error) bool {
	var postgresError *pgconn.PgError
	return errors.As(err, &postgresError) && postgresError.Code == "23505"
}
