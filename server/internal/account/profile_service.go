package account

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

const maxDisplayNameLength = 32

// ProfileFieldRule 描述单个资料字段的编辑与审核策略。
type ProfileFieldRule struct {
	Editable       bool `json:"editable"`
	RequiresReview bool `json:"requiresReview"`
}

// ProfilePolicy 描述资料字段策略集合及其下发顺序。
type ProfilePolicy struct {
	Fields map[string]ProfileFieldRule
	Order  []string
}

// PendingChanges 描述用户可见的待处理或已驳回的变更请求。
type PendingChanges struct {
	Status        string            `json:"status"`
	Changes       map[string]string `json:"changes"`
	ReviewComment *string           `json:"reviewComment"`
	CreatedAt     time.Time         `json:"createdAt"`
}

// Profile 描述 GET /api/v1/user/profile 的响应结构。
type Profile struct {
	DisplayName    string                      `json:"displayName"`
	AvatarURL      *string                     `json:"avatarUrl"`
	Email          *string                     `json:"email"`
	PendingChanges *PendingChanges             `json:"pendingChanges"`
	FieldPolicies  map[string]ProfileFieldRule `json:"fieldPolicies"`
}

// UpdateProfileResult 描述资料修改的处理结果。
type UpdateProfileResult struct {
	Status        string            `json:"status"`
	AppliedFields map[string]string `json:"appliedFields,omitempty"`
	PendingFields map[string]string `json:"pendingFields,omitempty"`
}

// ProfileReviewSummary 描述管理员审核列表中的一条变更请求。
type ProfileReviewSummary struct {
	ID                   int64      `json:"id"`
	UserID               string     `json:"userId"`
	Username             string     `json:"username"`
	CurrentDisplayName   *string    `json:"currentDisplayName"`
	RequestedDisplayName *string    `json:"requestedDisplayName"`
	Status               string     `json:"status"`
	MachineResult        *string    `json:"machineResult"`
	ReviewerID           *string    `json:"reviewerId"`
	ReviewerName         *string    `json:"reviewerName"`
	ReviewComment        *string    `json:"reviewComment"`
	CreatedAt            time.Time  `json:"createdAt"`
	ReviewedAt           *time.Time `json:"reviewedAt"`
}

// ProfileReviewPage 描述审核列表的分页结果。
type ProfileReviewPage struct {
	Items []ProfileReviewSummary `json:"items"`
	Total int64                  `json:"total"`
	Page  int                    `json:"page"`
	Size  int                    `json:"size"`
}

var profileReviewStatuses = map[string]struct{}{
	"PENDING": {}, "MACHINE_REJECTED": {}, "APPROVED": {}, "REJECTED": {}, "CANCELLED": {},
}

// GetProfile 返回当前用户的自视角资料。
//
// TIPS: 存在 PENDING 请求时返回用户提交的申请值而非账户当前值，否则提交者刷新页面
// 看到旧值会误以为提交失败而重复提交。其他用户看到的仍是账户当前值，两者语义不同。
func (s *Service) GetProfile(ctx context.Context, userID string, policy ProfilePolicy) (Profile, error) {
	stored, err := s.repository.findProfile(ctx, userID)
	if err != nil {
		return Profile{}, err
	}
	request, err := s.repository.findLatestVisibleRequest(ctx, userID)
	if err != nil {
		return Profile{}, err
	}

	value := Profile{
		DisplayName:   stored.DisplayName,
		AvatarURL:     optionalString(stored.AvatarURL),
		Email:         optionalString(stored.Email),
		FieldPolicies: policyFields(policy),
	}
	if request != nil {
		pending := &PendingChanges{
			Status:    request.Status,
			Changes:   request.Changes,
			CreatedAt: request.CreatedAt,
		}
		if request.ReviewComment != "" {
			comment := request.ReviewComment
			pending.ReviewComment = &comment
		}
		value.PendingChanges = pending
		if request.Status == "PENDING" {
			if displayName, ok := request.Changes["displayName"]; ok {
				value.DisplayName = displayName
			}
			if avatarURL, ok := request.Changes["avatarUrl"]; ok {
				value.AvatarURL = optionalString(avatarURL)
			}
		}
	}
	return value, nil
}

// UpdateProfile 按字段策略拆分立即生效与待审字段，并返回处理结果。
func (s *Service) UpdateProfile(ctx context.Context, userID string, requested map[string]string, policy ProfilePolicy, requestID string) (UpdateProfileResult, error) {
	if len(requested) == 0 {
		return UpdateProfileResult{}, fmt.Errorf("%w: 未提交任何可修改字段", ErrInvalidInput)
	}
	normalized := make(map[string]string, len(requested))
	for field, value := range requested {
		rule, known := policy.Fields[field]
		if !known {
			return UpdateProfileResult{}, fmt.Errorf("%w: 未知资料字段 %s", ErrInvalidInput, field)
		}
		if !rule.Editable {
			return UpdateProfileResult{}, fmt.Errorf("%w: 字段 %s 不可修改", ErrInvalidInput, field)
		}
		trimmed := strings.TrimSpace(value)
		if field == "displayName" {
			if trimmed == "" {
				return UpdateProfileResult{}, fmt.Errorf("%w: 展示名不能为空", ErrInvalidInput)
			}
			if utf8.RuneCountInString(trimmed) > maxDisplayNameLength {
				return UpdateProfileResult{}, fmt.Errorf("%w: 展示名不能超过 %d 个字符", ErrInvalidInput, maxDisplayNameLength)
			}
		}
		normalized[field] = trimmed
	}

	stored, err := s.repository.findProfile(ctx, userID)
	if err != nil {
		return UpdateProfileResult{}, err
	}
	oldValues := map[string]string{
		"displayName": stored.DisplayName,
		"avatarUrl":   stored.AvatarURL,
	}

	immediate := make(map[string]string)
	pending := make(map[string]string)
	for field, value := range normalized {
		if policy.Fields[field].RequiresReview {
			pending[field] = value
		} else {
			immediate[field] = value
		}
	}
	if err = s.repository.applyProfileChanges(ctx, userID, immediate, pending, oldValues, requestID); err != nil {
		return UpdateProfileResult{}, err
	}

	switch {
	case len(immediate) > 0 && len(pending) > 0:
		return UpdateProfileResult{Status: "PARTIALLY_APPLIED", AppliedFields: immediate, PendingFields: pending}, nil
	case len(pending) > 0:
		return UpdateProfileResult{Status: "PENDING_REVIEW", PendingFields: pending}, nil
	default:
		return UpdateProfileResult{Status: "APPLIED", AppliedFields: immediate}, nil
	}
}

// ListProfileReviews 分页返回指定状态的资料变更请求。
func (s *Service) ListProfileReviews(ctx context.Context, status string, page, size int, sortDirection string) (ProfileReviewPage, error) {
	status = strings.ToUpper(strings.TrimSpace(status))
	if status == "" {
		status = "PENDING"
	}
	if _, ok := profileReviewStatuses[status]; !ok {
		return ProfileReviewPage{}, fmt.Errorf("%w: 未知审核状态 %s", ErrInvalidInput, status)
	}
	page = max(page, 0)
	size = min(max(size, 1), 100)
	ascending := strings.EqualFold(strings.TrimSpace(sortDirection), "ASC")

	items, total, err := s.repository.listProfileReviews(ctx, status, page, size, ascending)
	if err != nil {
		return ProfileReviewPage{}, err
	}
	return ProfileReviewPage{Items: items, Total: total, Page: page, Size: size}, nil
}

// ApproveProfileReview 通过一条待审请求并把变更写入账户。
func (s *Service) ApproveProfileReview(ctx context.Context, reviewerID string, id int64, requestID string) error {
	return s.repository.decideProfileReview(ctx, reviewerID, id, true, "", requestID)
}

// RejectProfileReview 驳回一条待审请求，审核意见必填。
func (s *Service) RejectProfileReview(ctx context.Context, reviewerID string, id int64, comment, requestID string) error {
	comment = strings.TrimSpace(comment)
	if comment == "" {
		return fmt.Errorf("%w: 驳回必须填写审核意见", ErrInvalidInput)
	}
	return s.repository.decideProfileReview(ctx, reviewerID, id, false, comment, requestID)
}

func policyFields(policy ProfilePolicy) map[string]ProfileFieldRule {
	fields := make(map[string]ProfileFieldRule, len(policy.Fields))
	for field, rule := range policy.Fields {
		fields[field] = rule
	}
	return fields
}

func optionalString(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}
