package token

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	// ErrInvalidInput 表示 Token 请求字段不符合约束。
	ErrInvalidInput = errors.New("Token 参数无效")
	// ErrConflict 表示活动 Token 名称已经存在。
	ErrConflict = errors.New("Token 名称已存在")
	// ErrNotFound 表示 Token 不存在或不属于当前用户。
	ErrNotFound = errors.New("Token 不存在")
	// ErrUnauthorized 表示 Bearer Token 无效、过期或已撤销。
	ErrUnauthorized = errors.New("Bearer Token 无效")
)

var defaultScopes = []string{"skill:read", "skill:publish"}

// Token 描述持久化的个人 API Token；Hash 永不对外序列化。
type Token struct {
	ID         int64
	UserID     string
	Name       string
	Prefix     string
	Hash       string
	Scopes     []string
	ExpiresAt  *time.Time
	LastUsedAt *time.Time
	CreatedAt  time.Time
}

// CreatedToken 描述创建结果，RawToken 仅在本次调用返回。
type CreatedToken struct {
	Token
	RawToken string
}

// AuthenticatedToken 描述通过 Bearer 校验的调用方。
type AuthenticatedToken struct {
	ID            int64
	UserID        string
	Scopes        []string
	PlatformRoles []string
}

// HasScope 判断 Bearer Token 是否拥有指定 scope。
func (t AuthenticatedToken) HasScope(scope string) bool {
	for _, candidate := range t.Scopes {
		if candidate == scope {
			return true
		}
	}
	return false
}

// Service 编排 API Token 生命周期。
type Service struct {
	repository *Repository
	now        func() time.Time
}

// NewService 创建 API Token 服务。
func NewService(repository *Repository) *Service {
	return &Service{repository: repository, now: time.Now}
}

// Create 轮换同名活动 Token，并只返回一次明文密钥。
func (s *Service) Create(ctx context.Context, userID, name string, scopes []string, expiresAt string) (CreatedToken, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 64 {
		return CreatedToken{}, ErrInvalidInput
	}
	expiration, err := parseExpiration(expiresAt, s.now().UTC())
	if err != nil {
		return CreatedToken{}, err
	}
	if len(scopes) == 0 {
		scopes = append([]string(nil), defaultScopes...)
	}
	for _, scope := range scopes {
		if strings.TrimSpace(scope) == "" {
			return CreatedToken{}, ErrInvalidInput
		}
	}
	raw, err := generateRawToken()
	if err != nil {
		return CreatedToken{}, err
	}
	value, err := s.repository.rotate(ctx, Token{
		UserID: userID, Name: name, Prefix: raw[:8], Hash: digest(raw), Scopes: scopes, ExpiresAt: expiration,
	})
	if err != nil {
		return CreatedToken{}, err
	}
	return CreatedToken{Token: value, RawToken: raw}, nil
}

// List 分页返回用户未撤销的 Token。
func (s *Service) List(ctx context.Context, userID string, page, size int) ([]Token, int64, int, int, error) {
	page = max(page, 0)
	size = min(max(size, 1), 100)
	values, total, err := s.repository.list(ctx, userID, page, size)
	return values, total, page, size, err
}

// UpdateExpiration 修改用户活动 Token 的过期时间；空值表示永不过期。
func (s *Service) UpdateExpiration(ctx context.Context, id int64, userID, expiresAt string) (Token, error) {
	expiration, err := parseExpiration(expiresAt, s.now().UTC())
	if err != nil {
		return Token{}, err
	}
	return s.repository.updateExpiration(ctx, id, userID, expiration)
}

// Revoke 幂等撤销用户自己的 Token。
func (s *Service) Revoke(ctx context.Context, id int64, userID string) error {
	return s.repository.revoke(ctx, id, userID)
}

// Authenticate 校验 Bearer 明文、生命周期和所属用户状态，并更新最后使用时间。
func (s *Service) Authenticate(ctx context.Context, rawToken string) (AuthenticatedToken, error) {
	if !strings.HasPrefix(rawToken, "sk_") {
		return AuthenticatedToken{}, ErrUnauthorized
	}
	return s.repository.authenticate(ctx, digest(rawToken), s.now().UTC())
}

func parseExpiration(value string, now time.Time) (*time.Time, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(value))
	if err != nil || !parsed.After(now) {
		return nil, ErrInvalidInput
	}
	parsed = parsed.UTC()
	return &parsed, nil
}

func generateRawToken() (string, error) {
	buffer := make([]byte, 32)
	if _, err := rand.Read(buffer); err != nil {
		return "", fmt.Errorf("生成 API Token: %w", err)
	}
	return "sk_" + base64.RawURLEncoding.EncodeToString(buffer), nil
}

func digest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
