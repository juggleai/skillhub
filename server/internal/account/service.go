// Package account 提供用户治理、密码重置与账号合并用例。
package account

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/mail"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

var (
	// ErrInvalidInput 表示账号请求参数无效。
	ErrInvalidInput = errors.New("账号参数无效")
	// ErrNotFound 表示目标用户或请求不存在。
	ErrNotFound = errors.New("账号资源不存在")
	// ErrForbidden 表示调用方没有治理权限。
	ErrForbidden = errors.New("账号操作无权限")
	// ErrConflict 表示账号状态或唯一约束冲突。
	ErrConflict = errors.New("账号状态冲突")
	// ErrInvalidCode 表示一次性验证码无效或过期。
	ErrInvalidCode = errors.New("验证码无效或过期")
)

// UserSummary 描述管理员用户列表中的用户摘要。
type UserSummary struct {
	ID            string    `json:"id"`
	Username      string    `json:"username"`
	Email         string    `json:"email"`
	Status        string    `json:"status"`
	PlatformRoles []string  `json:"platformRoles"`
	CreatedAt     time.Time `json:"createdAt"`
}

// Page 描述用户分页结果。
type Page struct {
	Items []UserSummary `json:"items"`
	Total int64         `json:"total"`
	Page  int           `json:"page"`
	Size  int           `json:"size"`
}

// MergeResult 描述账号合并发起结果。
type MergeResult struct {
	MergeRequestID    int64     `json:"mergeRequestId"`
	SecondaryUserID   string    `json:"secondaryUserId"`
	VerificationToken string    `json:"verificationToken"`
	ExpiresAt         time.Time `json:"expiresAt"`
}

// ResetCodeSender 定义密码重置验证码投递边界。
type ResetCodeSender interface {
	// SendPasswordResetCode 向用户投递一次性验证码。
	SendPasswordResetCode(context.Context, string, string) error
}

// NoopResetCodeSender 在未配置邮件服务时丢弃投递；数据库流程仍保持安全可测试。
type NoopResetCodeSender struct{}

// SendPasswordResetCode 实现无外部副作用的占位投递。
func (NoopResetCodeSender) SendPasswordResetCode(context.Context, string, string) error { return nil }

// Service 编排用户治理、密码重置和账号合并。
type Service struct {
	repository *Repository
	sender     ResetCodeSender
	now        func() time.Time
}

// NewService 创建账号服务。
func NewService(repository *Repository, sender ResetCodeSender) *Service {
	if sender == nil {
		sender = NoopResetCodeSender{}
	}
	return &Service{repository: repository, sender: sender, now: time.Now}
}

// ListUsers 分页查询用户与平台角色。
func (s *Service) ListUsers(ctx context.Context, search, status string, page, size int) (Page, error) {
	page = max(page, 0)
	size = min(max(size, 1), 100)
	items, total, err := s.repository.listUsers(ctx, strings.TrimSpace(search), strings.ToUpper(strings.TrimSpace(status)), page, size)
	return Page{Items: items, Total: total, Page: page, Size: size}, err
}

// UpdateStatus 审批、启用或禁用用户并记录审计。
func (s *Service) UpdateStatus(ctx context.Context, actorID, userID, status, requestID string) error {
	status = strings.ToUpper(strings.TrimSpace(status))
	if status != "ACTIVE" && status != "DISABLED" {
		return ErrInvalidInput
	}
	return s.repository.updateStatus(ctx, actorID, userID, status, requestID)
}

// UpdateRole 替换用户显式平台角色并记录审计；USER 表示删除显式角色。
func (s *Service) UpdateRole(ctx context.Context, actorID, userID, role, requestID string, actorIsSuperAdmin bool) error {
	role = strings.ToUpper(strings.TrimSpace(role))
	if role == "" || (role == "SUPER_ADMIN" && !actorIsSuperAdmin) {
		return ErrForbidden
	}
	return s.repository.updateRole(ctx, actorID, userID, role, requestID, actorIsSuperAdmin)
}

// RequestPasswordReset 创建一次性验证码；不存在或不合格邮箱保持幂等成功。
func (s *Service) RequestPasswordReset(ctx context.Context, email string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email {
		return ErrInvalidInput
	}
	userID, eligible, err := s.repository.findResetUser(ctx, email)
	if err != nil || !eligible {
		return err
	}
	code, err := verificationCode()
	if err != nil {
		return err
	}
	if err := s.repository.createReset(ctx, userID, digest(code), s.now().UTC().Add(15*time.Minute)); err != nil {
		return err
	}
	return s.sender.SendPasswordResetCode(ctx, email, code)
}

// ConfirmPasswordReset 校验一次性验证码并更新密码。
func (s *Service) ConfirmPasswordReset(ctx context.Context, email, code, newPassword string) error {
	if len(newPassword) < 8 || len([]byte(newPassword)) > 72 || strings.TrimSpace(code) == "" {
		return ErrInvalidInput
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("生成重置密码摘要: %w", err)
	}
	return s.repository.consumeReset(ctx, strings.ToLower(strings.TrimSpace(email)), digest(code), string(passwordHash), s.now().UTC())
}

// AdminTriggerPasswordReset 为指定用户生成一次性验证码并投递。
func (s *Service) AdminTriggerPasswordReset(ctx context.Context, actorID, userID, requestID string) error {
	email, eligible, err := s.repository.resetTarget(ctx, userID)
	if err != nil {
		return err
	}
	if !eligible {
		return ErrInvalidInput
	}
	code, err := verificationCode()
	if err != nil {
		return err
	}
	if err := s.repository.createAdminReset(ctx, actorID, userID, digest(code), s.now().UTC().Add(15*time.Minute), requestID); err != nil {
		return err
	}
	return s.sender.SendPasswordResetCode(ctx, email, code)
}

// InitiateMerge 创建账号合并请求并只返回一次验证密钥。
func (s *Service) InitiateMerge(ctx context.Context, primaryUserID, secondaryIdentifier string) (MergeResult, error) {
	secondaryIdentifier = strings.TrimSpace(secondaryIdentifier)
	if secondaryIdentifier == "" {
		return MergeResult{}, ErrInvalidInput
	}
	token, err := randomToken(24)
	if err != nil {
		return MergeResult{}, err
	}
	expiresAt := s.now().UTC().Add(30 * time.Minute)
	result, err := s.repository.initiateMerge(ctx, primaryUserID, secondaryIdentifier, digest(token), expiresAt)
	if err != nil {
		return MergeResult{}, err
	}
	result.VerificationToken = token
	return result, nil
}

// VerifyMerge 验证账号合并的一次性密钥。
func (s *Service) VerifyMerge(ctx context.Context, primaryUserID string, requestID int64, rawToken string) error {
	return s.repository.verifyMerge(ctx, primaryUserID, requestID, digest(rawToken), s.now().UTC())
}

// ConfirmMerge 在单事务内完成账号资源迁移并标记次账号已合并。
func (s *Service) ConfirmMerge(ctx context.Context, primaryUserID string, requestID int64) error {
	return s.repository.confirmMerge(ctx, primaryUserID, requestID, s.now().UTC())
}

func verificationCode() (string, error) {
	value, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", fmt.Errorf("生成验证码: %w", err)
	}
	return fmt.Sprintf("%06d", value.Int64()), nil
}

func randomToken(size int) (string, error) {
	buffer := make([]byte, size)
	if _, err := rand.Read(buffer); err != nil {
		return "", fmt.Errorf("生成合并密钥: %w", err)
	}
	return hex.EncodeToString(buffer), nil
}

func digest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
