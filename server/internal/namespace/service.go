// Package namespace 提供命名空间生命周期和成员管理能力。
package namespace

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	// ErrInvalidInput 表示命名空间请求参数无效。
	ErrInvalidInput = errors.New("命名空间参数无效")
	// ErrNotFound 表示命名空间或成员不存在。
	ErrNotFound = errors.New("命名空间资源不存在")
	// ErrForbidden 表示调用方没有目标命名空间权限。
	ErrForbidden = errors.New("命名空间权限不足")
	// ErrConflict 表示命名空间状态或成员关系冲突。
	ErrConflict = errors.New("命名空间状态冲突")
)

var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{2,63}$`)

// Namespace 描述命名空间及其生命周期状态。
type Namespace struct {
	ID          int64  `json:"id"`
	Slug        string `json:"slug"`
	DisplayName string `json:"displayName"`
	Status      string `json:"status"`
	Description string `json:"description"`
	Type        string `json:"type"`
	AvatarURL   string `json:"avatarUrl"`
	CreatedBy   string `json:"createdBy"`
	CreatedAt   string `json:"createdAt"`
	UpdatedAt   string `json:"updatedAt"`
}

// ManagedNamespace 描述当前用户可管理的命名空间及可用操作。
type ManagedNamespace struct {
	Namespace
	CurrentUserRole string `json:"currentUserRole"`
	Immutable       bool   `json:"immutable"`
	CanFreeze       bool   `json:"canFreeze"`
	CanUnfreeze     bool   `json:"canUnfreeze"`
	CanArchive      bool   `json:"canArchive"`
	CanRestore      bool   `json:"canRestore"`
	CanDelete       bool   `json:"canDelete"`
}

// Member 描述命名空间成员。
type Member struct {
	ID          int64  `json:"id"`
	UserID      string `json:"userId"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
	Role        string `json:"role"`
	CreatedAt   string `json:"createdAt"`
}

// Candidate 描述可被添加到空间的用户。
type Candidate struct {
	UserID      string `json:"userId"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
	Status      string `json:"status"`
}

// MemberInput 描述新增成员请求。
type MemberInput struct {
	UserID string `json:"userId"`
	Role   string `json:"role"`
}

// BatchResult 描述一个批量成员操作结果。
type BatchResult struct {
	UserID  string `json:"userId"`
	Role    string `json:"role"`
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
}

// BatchResponse 汇总批量成员操作结果。
type BatchResponse struct {
	TotalCount   int           `json:"totalCount"`
	SuccessCount int           `json:"successCount"`
	FailureCount int           `json:"failureCount"`
	Results      []BatchResult `json:"results"`
}

// Page 描述通用分页结果。
type Page[T any] struct {
	Items []T   `json:"items"`
	Total int64 `json:"total"`
	Page  int   `json:"page"`
	Size  int   `json:"size"`
}

// Repository 提供命名空间 PostgreSQL 数据访问。
type Repository struct{ pool *pgxpool.Pool }

// NewRepository 创建命名空间 repository。
func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

// Service 编排命名空间生命周期、成员和授权规则。
type Service struct{ repository *Repository }

// NewService 创建命名空间服务。
func NewService(repository *Repository) *Service { return &Service{repository: repository} }

// NormalizeSlug 规范化并校验命名空间 slug。
func NormalizeSlug(value string) (string, error) {
	value = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(value), "@"))
	if !slugPattern.MatchString(value) {
		return "", ErrInvalidInput
	}
	return value, nil
}

// List 公开分页查询未归档命名空间。
func (s *Service) List(ctx context.Context, page, size int) (Page[Namespace], error) {
	page = max(page, 0)
	size = min(max(size, 1), 100)
	items, total, err := s.repository.list(ctx, page, size)
	return Page[Namespace]{Items: items, Total: total, Page: page, Size: size}, err
}

// ListMine 返回用户加入的命名空间及操作能力。
func (s *Service) ListMine(ctx context.Context, userID string) ([]ManagedNamespace, error) {
	return s.repository.listMine(ctx, userID)
}

// Get 按 slug 查询未删除命名空间。
func (s *Service) Get(ctx context.Context, slug string) (Namespace, error) {
	slug, err := NormalizeSlug(slug)
	if err != nil {
		return Namespace{}, err
	}
	return s.repository.get(ctx, slug)
}

// Create 创建 TEAM 命名空间并将调用方设为唯一 OWNER。
func (s *Service) Create(ctx context.Context, userID, slug, displayName, description, requestID string) (Namespace, error) {
	slug, err := NormalizeSlug(slug)
	if err != nil || slug == "global" || strings.TrimSpace(displayName) == "" {
		return Namespace{}, ErrInvalidInput
	}
	return s.repository.create(ctx, userID, slug, strings.TrimSpace(displayName), strings.TrimSpace(description), requestID)
}

// Update 更新命名空间展示信息。
func (s *Service) Update(ctx context.Context, userID, slug, displayName, description, requestID string, roles []string) (Namespace, error) {
	slug, err := NormalizeSlug(slug)
	if err != nil {
		return Namespace{}, err
	}
	if displayName != "" {
		displayName = strings.TrimSpace(displayName)
	}
	return s.repository.update(ctx, userID, slug, displayName, description, requestID, roles)
}

// ChangeStatus 执行冻结、解冻、归档或恢复状态转换。
func (s *Service) ChangeStatus(ctx context.Context, userID, slug, action, requestID string, roles []string) (Namespace, error) {
	slug, err := NormalizeSlug(slug)
	if err != nil {
		return Namespace{}, err
	}
	return s.repository.changeStatus(ctx, userID, slug, action, requestID, roles)
}

// Delete 删除已归档且没有技能的 TEAM 命名空间。
func (s *Service) Delete(ctx context.Context, userID, slug, requestID string, roles []string) error {
	slug, err := NormalizeSlug(slug)
	if err != nil {
		return err
	}
	return s.repository.delete(ctx, userID, slug, requestID, roles)
}

// ListMembers 分页返回命名空间成员。
func (s *Service) ListMembers(ctx context.Context, userID, slug string, page, size int, roles []string) (Page[Member], error) {
	slug, err := NormalizeSlug(slug)
	if err != nil {
		return Page[Member]{}, err
	}
	page = max(page, 0)
	size = min(max(size, 1), 100)
	items, total, err := s.repository.listMembers(ctx, userID, slug, page, size, roles)
	return Page[Member]{Items: items, Total: total, Page: page, Size: size}, err
}

// SearchCandidates 搜索尚未加入命名空间的 ACTIVE 用户。
func (s *Service) SearchCandidates(ctx context.Context, userID, slug, search string, size int, roles []string) ([]Candidate, error) {
	slug, err := NormalizeSlug(slug)
	if err != nil {
		return nil, err
	}
	return s.repository.searchCandidates(ctx, userID, slug, strings.TrimSpace(search), min(max(size, 1), 50), roles)
}

// AddMember 添加 ADMIN 或 MEMBER 成员。
func (s *Service) AddMember(ctx context.Context, actorID, slug string, input MemberInput, requestID string, roles []string) (Member, error) {
	slug, err := NormalizeSlug(slug)
	if err != nil {
		return Member{}, err
	}
	input.Role = strings.ToUpper(strings.TrimSpace(input.Role))
	if input.UserID == "" || (input.Role != "ADMIN" && input.Role != "MEMBER") {
		return Member{}, ErrInvalidInput
	}
	return s.repository.addMember(ctx, actorID, slug, input, requestID, roles)
}

// BatchAddMembers 逐项添加成员并返回每项结果。
func (s *Service) BatchAddMembers(ctx context.Context, actorID, slug string, inputs []MemberInput, requestID string, roles []string) BatchResponse {
	result := BatchResponse{TotalCount: len(inputs), Results: make([]BatchResult, 0, len(inputs))}
	for _, input := range inputs {
		_, err := s.AddMember(ctx, actorID, slug, input, requestID, roles)
		item := BatchResult{UserID: input.UserID, Role: strings.ToUpper(input.Role), Success: err == nil}
		if err != nil {
			item.Error = err.Error()
			result.FailureCount++
		} else {
			result.SuccessCount++
		}
		result.Results = append(result.Results, item)
	}
	return result
}

// UpdateMemberRole 更新非 OWNER 成员的角色。
func (s *Service) UpdateMemberRole(ctx context.Context, actorID, slug, userID, role, requestID string, roles []string) (Member, error) {
	slug, err := NormalizeSlug(slug)
	if err != nil {
		return Member{}, err
	}
	role = strings.ToUpper(strings.TrimSpace(role))
	if role != "ADMIN" && role != "MEMBER" {
		return Member{}, ErrInvalidInput
	}
	return s.repository.updateMemberRole(ctx, actorID, slug, userID, role, requestID, roles)
}

// RemoveMember 移除非 OWNER 成员。
func (s *Service) RemoveMember(ctx context.Context, actorID, slug, userID, requestID string, roles []string) error {
	slug, err := NormalizeSlug(slug)
	if err != nil {
		return err
	}
	return s.repository.removeMember(ctx, actorID, slug, userID, requestID, roles)
}

// TransferOwnership 原子转移唯一 OWNER，并将原 OWNER 降为 ADMIN。
func (s *Service) TransferOwnership(ctx context.Context, ownerID, slug, newOwnerID, requestID string) error {
	slug, err := NormalizeSlug(slug)
	if err != nil || newOwnerID == "" || newOwnerID == ownerID {
		return ErrInvalidInput
	}
	return s.repository.transferOwnership(ctx, ownerID, slug, newOwnerID, requestID)
}
