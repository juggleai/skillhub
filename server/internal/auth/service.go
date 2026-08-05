// Package auth 提供本地账号、Web Session 与认证上下文能力。
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

var (
	// ErrInvalidInput 表示认证请求字段不符合约束。
	ErrInvalidInput = errors.New("认证参数无效")
	// ErrIdentityConflict 表示用户名或邮箱已经被使用。
	ErrIdentityConflict = errors.New("用户名或邮箱已存在")
	// ErrInvalidCredentials 表示用户名或密码不匹配。
	ErrInvalidCredentials = errors.New("用户名或密码错误")
	// ErrUnauthorized 表示请求没有有效登录会话。
	ErrUnauthorized = errors.New("未登录或会话已过期")
	// ErrUserDisabled 表示用户当前不可登录。
	ErrUserDisabled = errors.New("用户已被禁用")
	// ErrCSRF 表示会话的 CSRF 凭据不匹配。
	ErrCSRF = errors.New("CSRF 校验失败")
)

var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{2,63}$`)

// User 描述认证成功后暴露给 Web 的当前用户。
type User struct {
	ID            string
	Username      string
	DisplayName   string
	Email         string
	AvatarURL     string
	Status        string
	PlatformRoles []string
}

// Session 描述新创建的 Web 登录会话。
type Session struct {
	User      User
	Token     string
	CSRFToken string
	ExpiresAt time.Time
}

// Service 编排本地认证、密码校验和 Session 生命周期。
type Service struct {
	repository *Repository
	sessionTTL time.Duration
	now        func() time.Time
}

// NewService 创建认证服务。
func NewService(repository *Repository, sessionTTL time.Duration) *Service {
	return &Service{repository: repository, sessionTTL: sessionTTL, now: time.Now}
}

// Register 创建本地用户并直接建立登录会话。
func (s *Service) Register(ctx context.Context, username, email, password string) (Session, error) {
	username = strings.TrimSpace(username)
	email = strings.ToLower(strings.TrimSpace(email))
	if err := validateRegistration(username, email, password); err != nil {
		return Session{}, err
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return Session{}, fmt.Errorf("生成密码摘要: %w", err)
	}
	user := User{
		ID:            "usr_" + randomToken(16),
		Username:      username,
		DisplayName:   username,
		Email:         email,
		Status:        "ACTIVE",
		PlatformRoles: []string{},
	}
	if err := s.repository.createLocalUser(ctx, user, string(passwordHash)); errors.Is(err, errIdentityConflict) {
		return Session{}, ErrIdentityConflict
	} else if err != nil {
		return Session{}, err
	}
	return s.newSession(ctx, user)
}

// Login 校验本地凭据并建立新的登录会话。
func (s *Service) Login(ctx context.Context, username, password string) (Session, error) {
	identity, err := s.repository.findLocalIdentity(ctx, strings.TrimSpace(username))
	if err != nil {
		return Session{}, err
	}
	if identity.Status != "ACTIVE" {
		return Session{}, ErrUserDisabled
	}
	if bcrypt.CompareHashAndPassword([]byte(identity.PasswordHash), []byte(password)) != nil {
		return Session{}, ErrInvalidCredentials
	}
	return s.newSession(ctx, identity.User)
}

// ChangePassword 校验当前会话和原密码后更新本地密码。
func (s *Service) ChangePassword(ctx context.Context, sessionToken, currentPassword, newPassword string) error {
	user, err := s.CurrentUser(ctx, sessionToken)
	if err != nil {
		return err
	}
	if len(newPassword) < 8 || len([]byte(newPassword)) > 72 {
		return fmt.Errorf("%w: 新密码长度需为 8-72 字节", ErrInvalidInput)
	}
	identity, err := s.repository.findLocalIdentityByUserID(ctx, user.ID)
	if err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(identity.PasswordHash), []byte(currentPassword)) != nil {
		return ErrInvalidCredentials
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("生成密码摘要: %w", err)
	}
	return s.repository.updatePassword(ctx, user.ID, string(passwordHash))
}

// CurrentUser 根据原始 Session token 返回当前用户。
func (s *Service) CurrentUser(ctx context.Context, token string) (User, error) {
	if token == "" {
		return User{}, ErrUnauthorized
	}
	session, err := s.repository.findBySession(ctx, digest(token))
	if err != nil {
		return User{}, err
	}
	if session.Status != "ACTIVE" {
		return User{}, ErrUserDisabled
	}
	return session.User, nil
}

// FindUser 按用户 ID 返回账号资料，供已认证的非 Session 调用方使用。
func (s *Service) FindUser(ctx context.Context, userID string) (User, error) {
	return s.repository.FindUser(ctx, userID)
}

// ValidateCSRF 校验登录会话绑定的 CSRF token。
func (s *Service) ValidateCSRF(ctx context.Context, sessionToken, csrfToken string) error {
	if sessionToken == "" || csrfToken == "" {
		return ErrCSRF
	}
	session, err := s.repository.findBySession(ctx, digest(sessionToken))
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare([]byte(session.CSRFHash), []byte(digest(csrfToken))) != 1 {
		return ErrCSRF
	}
	return nil
}

// Logout 撤销当前 Session；空 token 和已撤销 token 均幂等成功。
func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return s.repository.deleteSession(ctx, digest(token))
}

func (s *Service) newSession(ctx context.Context, user User) (Session, error) {
	token := randomToken(32)
	csrfToken := randomToken(24)
	expiresAt := s.now().UTC().Add(s.sessionTTL)
	if err := s.repository.createSession(ctx, digest(token), digest(csrfToken), user.ID, expiresAt); err != nil {
		return Session{}, err
	}
	return Session{User: user, Token: token, CSRFToken: csrfToken, ExpiresAt: expiresAt}, nil
}

func validateRegistration(username, email, password string) error {
	if !usernamePattern.MatchString(username) {
		return fmt.Errorf("%w: 用户名需为 3-64 位字母、数字、点、下划线或连字符", ErrInvalidInput)
	}
	parsedEmail, err := mail.ParseAddress(email)
	if err != nil || !strings.EqualFold(parsedEmail.Address, email) {
		return fmt.Errorf("%w: 邮箱格式不正确", ErrInvalidInput)
	}
	if len(password) < 8 || len([]byte(password)) > 72 {
		return fmt.Errorf("%w: 密码长度需为 8-72 字节", ErrInvalidInput)
	}
	return nil
}

func digest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func randomToken(size int) string {
	buffer := make([]byte, size)
	if _, err := rand.Read(buffer); err != nil {
		panic(fmt.Sprintf("生成安全随机数失败: %v", err))
	}
	return hex.EncodeToString(buffer)
}
