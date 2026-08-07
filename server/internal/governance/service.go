// Package governance 提供审核、提升、举报、审计与通知能力。
package governance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/juggle/skillhub/server/internal/storage"
)

var (
	// ErrNotFound 表示治理资源不存在。
	ErrNotFound = errors.New("治理资源不存在")
	// ErrForbidden 表示调用方无治理权限。
	ErrForbidden = errors.New("治理权限不足")
	// ErrConflict 表示治理任务已被处理或状态冲突。
	ErrConflict = errors.New("治理状态冲突")
	// ErrInvalidInput 表示治理请求参数无效。
	ErrInvalidInput = errors.New("治理参数无效")
)

// Page 描述治理分页结果。
type Page[T any] struct {
	Items []T   `json:"items"`
	Total int64 `json:"total"`
	Page  int   `json:"page"`
	Size  int   `json:"size"`
}

// Review 描述技能审核任务。
type Review struct {
	ID              int64  `json:"id"`
	SkillVersionID  int64  `json:"skillVersionId"`
	Namespace       string `json:"namespace"`
	SkillSlug       string `json:"skillSlug"`
	Version         string `json:"version"`
	Status          string `json:"status"`
	SubmittedBy     string `json:"submittedBy"`
	SubmittedByName string `json:"submittedByName"`
	ReviewedBy      string `json:"reviewedBy"`
	ReviewedByName  string `json:"reviewedByName"`
	ReviewComment   string `json:"reviewComment"`
	SubmittedAt     string `json:"submittedAt"`
	ReviewedAt      string `json:"reviewedAt"`
}

// Promotion 描述提升审核任务。
type Promotion struct {
	ID                       int64  `json:"id"`
	SourceSkillID            int64  `json:"sourceSkillId"`
	SourceSkillDisplayName   string `json:"sourceSkillDisplayName"`
	SourceSkillSummary       string `json:"sourceSkillSummary"`
	SourceNamespace          string `json:"sourceNamespace"`
	SourceSkillSlug          string `json:"sourceSkillSlug"`
	SourceVersion            string `json:"sourceVersion"`
	SourceVersionFileCount   int    `json:"sourceVersionFileCount"`
	SourceVersionTotalSize   int64  `json:"sourceVersionTotalSize"`
	SourceSkillDownloadCount int64  `json:"sourceSkillDownloadCount"`
	SourceSkillStarCount     int64  `json:"sourceSkillStarCount"`
	TargetNamespace          string `json:"targetNamespace"`
	TargetSkillID            *int64 `json:"targetSkillId"`
	Status                   string `json:"status"`
	SubmittedBy              string `json:"submittedBy"`
	SubmittedByName          string `json:"submittedByName"`
	ReviewedBy               string `json:"reviewedBy"`
	ReviewedByName           string `json:"reviewedByName"`
	ReviewComment            string `json:"reviewComment"`
	SubmittedAt              string `json:"submittedAt"`
	ReviewedAt               string `json:"reviewedAt"`
}

// Report 描述技能举报。
type Report struct {
	ID               int64  `json:"id"`
	SkillID          int64  `json:"skillId"`
	Namespace        string `json:"namespace"`
	SkillSlug        string `json:"skillSlug"`
	SkillDisplayName string `json:"skillDisplayName"`
	ReporterID       string `json:"reporterId"`
	Reason           string `json:"reason"`
	Details          string `json:"details"`
	Status           string `json:"status"`
	HandledBy        string `json:"handledBy"`
	HandleComment    string `json:"handleComment"`
	CreatedAt        string `json:"createdAt"`
	HandledAt        string `json:"handledAt"`
}

// Notification 描述用户通知。
type Notification struct {
	ID         int64  `json:"id"`
	Category   string `json:"category"`
	EventType  string `json:"eventType"`
	Title      string `json:"title"`
	BodyJSON   string `json:"bodyJson"`
	EntityType string `json:"entityType"`
	EntityID   int64  `json:"entityId"`
	TargetType string `json:"targetType"`
	TargetID   int64  `json:"targetId"`
	Status     string `json:"status"`
	CreatedAt  string `json:"createdAt"`
	ReadAt     string `json:"readAt"`
}

// Preference 描述通知渠道偏好。
type Preference struct {
	Category string `json:"category"`
	Channel  string `json:"channel"`
	Enabled  bool   `json:"enabled"`
}

// AuditLog 描述管理员可查询的审计事实。
type AuditLog struct {
	ID           string `json:"id"`
	UserID       string `json:"userId"`
	Username     string `json:"username"`
	Action       string `json:"action"`
	Details      string `json:"details"`
	RequestID    string `json:"requestId"`
	ResourceType string `json:"resourceType"`
	ResourceID   string `json:"resourceId"`
	Timestamp    string `json:"timestamp"`
	IPAddress    string `json:"ipAddress"`
}

// Summary 描述治理中心的待处理数量。
type Summary struct {
	PendingReviews      int64 `json:"pendingReviews"`
	PendingPromotions   int64 `json:"pendingPromotions"`
	PendingReports      int64 `json:"pendingReports"`
	UnreadNotifications int64 `json:"unreadNotifications"`
}

// InboxItem 描述治理中心统一待办项。
type InboxItem struct {
	Type      string `json:"type"`
	ID        int64  `json:"id"`
	Title     string `json:"title"`
	Subtitle  string `json:"subtitle"`
	Timestamp string `json:"timestamp"`
	Namespace string `json:"namespace"`
	SkillSlug string `json:"skillSlug"`
}

// ActivityItem 描述治理中心最近操作。
type ActivityItem struct {
	ID               int64  `json:"id"`
	Action           string `json:"action"`
	ActorUserID      string `json:"actorUserId"`
	ActorDisplayName string `json:"actorDisplayName"`
	TargetType       string `json:"targetType"`
	TargetID         string `json:"targetId"`
	Details          string `json:"details"`
	Timestamp        string `json:"timestamp"`
}

// Service 编排审核治理、通知和审计事务。
type Service struct {
	pool  *pgxpool.Pool
	store storage.Store
}

// NewService 创建治理服务。
func NewService(pool *pgxpool.Pool, store storage.Store) *Service {
	return &Service{pool: pool, store: store}
}

// ListReviews 分页返回调用方有权处理的审核任务。
func (s *Service) ListReviews(ctx context.Context, userID, status string, namespaceID int64, page, size int, roles []string) (Page[Review], error) {
	page = max(page, 0)
	size = min(max(size, 1), 100)
	admin := slices.Contains(roles, "SUPER_ADMIN") || slices.Contains(roles, "SKILL_ADMIN")
	where := `r.status=$2 AND ($3=0 OR r.namespace_id=$3) AND ($4 OR EXISTS(SELECT 1 FROM namespace_member m WHERE m.namespace_id=r.namespace_id AND m.user_id=$1 AND m.role IN ('OWNER','ADMIN')))`
	var total int64
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM review_task r WHERE "+where, userID, status, namespaceID, admin).Scan(&total); err != nil {
		return Page[Review]{}, err
	}
	rows, err := s.pool.Query(ctx, `SELECT r.id,r.skill_version_id,n.slug,sk.slug,v.version,r.status,r.submitted_by,su.display_name,COALESCE(r.reviewed_by,''),COALESCE(ru.display_name,''),COALESCE(r.review_comment,''),r.submitted_at::text,COALESCE(r.reviewed_at::text,'') FROM review_task r JOIN skill_version v ON v.id=r.skill_version_id JOIN skill sk ON sk.id=v.skill_id JOIN namespace n ON n.id=r.namespace_id JOIN user_account su ON su.id=r.submitted_by LEFT JOIN user_account ru ON ru.id=r.reviewed_by WHERE `+where+` ORDER BY r.submitted_at DESC LIMIT $5 OFFSET $6`, userID, status, namespaceID, admin, size, page*size)
	if err != nil {
		return Page[Review]{}, err
	}
	defer rows.Close()
	items := make([]Review, 0)
	for rows.Next() {
		var value Review
		if err = rows.Scan(&value.ID, &value.SkillVersionID, &value.Namespace, &value.SkillSlug, &value.Version, &value.Status, &value.SubmittedBy, &value.SubmittedByName, &value.ReviewedBy, &value.ReviewedByName, &value.ReviewComment, &value.SubmittedAt, &value.ReviewedAt); err != nil {
			return Page[Review]{}, err
		}
		items = append(items, value)
	}
	return Page[Review]{Items: items, Total: total, Page: page, Size: size}, rows.Err()
}

// GetReview 返回一个可访问审核任务。
func (s *Service) GetReview(ctx context.Context, userID string, id int64, roles []string) (Review, error) {
	page, err := s.reviewByID(ctx, userID, id, roles)
	return page, err
}

func (s *Service) reviewByID(ctx context.Context, userID string, id int64, roles []string) (Review, error) {
	admin := slices.Contains(roles, "SUPER_ADMIN") || slices.Contains(roles, "SKILL_ADMIN")
	var value Review
	err := s.pool.QueryRow(ctx, `SELECT r.id,r.skill_version_id,n.slug,sk.slug,v.version,r.status,r.submitted_by,su.display_name,COALESCE(r.reviewed_by,''),COALESCE(ru.display_name,''),COALESCE(r.review_comment,''),r.submitted_at::text,COALESCE(r.reviewed_at::text,'') FROM review_task r JOIN skill_version v ON v.id=r.skill_version_id JOIN skill sk ON sk.id=v.skill_id JOIN namespace n ON n.id=r.namespace_id JOIN user_account su ON su.id=r.submitted_by LEFT JOIN user_account ru ON ru.id=r.reviewed_by WHERE r.id=$1 AND ($3 OR r.submitted_by=$2 OR EXISTS(SELECT 1 FROM namespace_member m WHERE m.namespace_id=r.namespace_id AND m.user_id=$2 AND m.role IN ('OWNER','ADMIN')))`, id, userID, admin).Scan(&value.ID, &value.SkillVersionID, &value.Namespace, &value.SkillSlug, &value.Version, &value.Status, &value.SubmittedBy, &value.SubmittedByName, &value.ReviewedBy, &value.ReviewedByName, &value.ReviewComment, &value.SubmittedAt, &value.ReviewedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Review{}, ErrNotFound
	}
	return value, err
}

// DecideReview 并发安全地通过或拒绝待审核任务，并在同一事务写审计和通知。
func (s *Service) DecideReview(ctx context.Context, actorID string, id int64, approve bool, comment, requestID string, roles []string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	admin := slices.Contains(roles, "SUPER_ADMIN") || slices.Contains(roles, "SKILL_ADMIN")
	decision := "REJECTED"
	versionStatus := "REJECTED"
	action := "REVIEW_REJECTED"
	if approve {
		decision = "APPROVED"
		versionStatus = "PUBLISHED"
		action = "REVIEW_APPROVED"
	}
	var versionID, skillID, namespaceID int64
	var submitter, requestedVisibility string
	// TIPS: 条件更新把状态校验与抢占合为一次数据库操作，确保并发审核只有一个请求成功。
	err = tx.QueryRow(ctx, `UPDATE review_task r SET status=$3::varchar,reviewed_by=$2::varchar,review_comment=$4::text,reviewed_at=CURRENT_TIMESTAMP,lock_version=lock_version+1 FROM skill_version v,skill sk WHERE r.id=$1::bigint AND r.status='PENDING' AND v.id=r.skill_version_id AND sk.id=v.skill_id AND ($5::boolean OR EXISTS(SELECT 1 FROM namespace_member m WHERE m.namespace_id=r.namespace_id AND m.user_id=$2::varchar AND m.role IN ('OWNER','ADMIN'))) RETURNING r.skill_version_id,sk.id,r.namespace_id,r.submitted_by,COALESCE(v.requested_visibility,sk.visibility)`, id, actorID, decision, comment, admin).Scan(&versionID, &skillID, &namespaceID, &submitter, &requestedVisibility)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE skill_version SET status=$2::varchar,reject_reason=CASE WHEN $2::varchar='REJECTED' THEN $3::text ELSE NULL END,published_by=CASE WHEN $2::varchar='PUBLISHED' THEN $4::varchar ELSE published_by END,published_at=CASE WHEN $2::varchar='PUBLISHED' THEN CURRENT_TIMESTAMP ELSE published_at END,updated_at=CURRENT_TIMESTAMP WHERE id=$1::bigint AND status='PENDING_REVIEW'`, versionID, versionStatus, comment, actorID); err != nil {
		return err
	}
	if approve {
		if _, err = tx.Exec(ctx, `UPDATE skill SET latest_version_id=$2,visibility=$3,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, skillID, versionID, requestedVisibility); err != nil {
			return err
		}
		if err = rebuildSearch(ctx, tx, skillID); err != nil {
			return err
		}
	}
	if err = writeAudit(ctx, tx, actorID, action, "REVIEW", fmt.Sprint(id), requestID, map[string]any{"skillVersionId": versionID}); err != nil {
		return err
	}
	if err = writeNotification(ctx, tx, submitter, "REVIEW", "REVIEW", fmt.Sprint(id), "Skill review "+strings.ToLower(decision), map[string]any{"status": decision}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// OpenReviewFile 打开审核任务中的文件或 bundle。
func (s *Service) OpenReviewFile(ctx context.Context, userID string, id int64, filePath string, bundle bool, roles []string) (io.ReadCloser, string, error) {
	review, err := s.reviewByID(ctx, userID, id, roles)
	if err != nil {
		return nil, "", err
	}
	var key, contentType string
	if bundle {
		err = s.pool.QueryRow(ctx, "SELECT bundle_key FROM skill_version WHERE id=$1", review.SkillVersionID).Scan(&key)
		contentType = "application/zip"
	} else {
		err = s.pool.QueryRow(ctx, "SELECT storage_key,content_type FROM skill_file WHERE skill_version_id=$1 AND file_path=$2", review.SkillVersionID, filePath).Scan(&key, &contentType)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", ErrNotFound
	}
	if err != nil {
		return nil, "", err
	}
	stream, _, err := s.store.Open(ctx, key)
	return stream, contentType, err
}

// ErrPromotionDuplicatePending 表示该版本已有一条待审批的提升申请。
// 作为 ErrConflict 的子类：调用方既能 errors.Is(err, ErrConflict) 判冲突，
// 也能 errors.Is(err, ErrPromotionDuplicatePending) 拿到精确原因用于用户提示。
var ErrPromotionDuplicatePending = fmt.Errorf("%w: 该版本已有待审批的提升申请", ErrConflict)

// ErrPromotionAlreadyPromoted 表示该版本已成功提升到目标空间，无需重复申请。
var ErrPromotionAlreadyPromoted = fmt.Errorf("%w: 该版本已提升到目标空间", ErrConflict)

// SubmitPromotion 创建团队技能到目标空间的提升请求。
//
// TIPS: 冲突原因细分。之前任何 DB 错误一律 ErrConflict(409)，前端无法区分
// 「已有一条 PENDING」与「已提升过」，导致用户反复点击只能看到笼统的"治理任务状态冲突"。
// 现在先查现有状态做精确预判，再执行 INSERT；INSERT 撞唯一索引时也回退到精确错误。
func (s *Service) SubmitPromotion(ctx context.Context, userID string, sourceSkillID, sourceVersionID, targetNamespaceID int64) error {
	// 1. 精确冲突预检：该版本是否已有提升申请（PENDING 或已 APPROVED）。
	var existingStatus, existingTargetNS string
	_ = s.pool.QueryRow(ctx,
		`SELECT p.status, tn.slug FROM promotion_request p
		 JOIN namespace tn ON tn.id=p.target_namespace_id
		 WHERE p.source_version_id=$1 ORDER BY (p.status='PENDING') DESC, p.submitted_at DESC LIMIT 1`,
		sourceVersionID).Scan(&existingStatus, &existingTargetNS)
	if existingStatus == "PENDING" {
		return ErrPromotionDuplicatePending
	}
	if existingStatus == "APPROVED" {
		return fmt.Errorf("%w: 该版本已提升到 %s", ErrPromotionAlreadyPromoted, existingTargetNS)
	}

	// 2. 执行 INSERT。所有权/状态校验仍交给 SQL 的 WHERE 子句。
	// TIPS: 所有占位符必须显式 cast，否则 PG13 会报 42P08 "inconsistent types deduced
	// for parameter"。根因：$4 同时出现在 SELECT(插入 varchar 列) 和 WHERE(与 varchar 列比较)
	// 两个上下文，pgx 把同一个占位符当成一个 bind 参数，跨上下文统一推断类型失败。
	// 加 ::bigint / ::varchar 后类型确定，PG13/17 均可。PG17 容忍了这种推导，本地复现不出。
	command, err := s.pool.Exec(ctx,
		`INSERT INTO promotion_request(source_skill_id,source_version_id,target_namespace_id,submitted_by)
		 SELECT s.id, v.id, $3::bigint, $4::varchar
		 FROM skill s JOIN skill_version v ON v.skill_id=s.id
		 WHERE s.id=$1::bigint AND v.id=$2::bigint AND s.owner_id=$4::varchar AND v.status='PUBLISHED'`,
		sourceSkillID, sourceVersionID, targetNamespaceID, userID)
	if err != nil {
		// 撞唯一索引 uq_promotion_request_pending（并发下预检后另一个请求先插入）。
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ErrPromotionDuplicatePending
		}
		return fmt.Errorf("%w: %v", ErrConflict, err)
	}
	if command.RowsAffected() != 1 {
		return ErrForbidden
	}
	return nil
}

// ListPromotions 分页查询提升任务。
func (s *Service) ListPromotions(ctx context.Context, status string, page, size int) (Page[Promotion], error) {
	page = max(page, 0)
	size = min(max(size, 1), 100)
	var total int64
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM promotion_request WHERE status=$1", status).Scan(&total); err != nil {
		return Page[Promotion]{}, err
	}
	rows, err := s.pool.Query(ctx, `SELECT p.id,s.id,s.display_name,s.summary,sn.slug,s.slug,v.version,v.file_count,v.total_size,s.download_count,s.star_count,tn.slug,p.target_skill_id,p.status,p.submitted_by,su.display_name,COALESCE(p.reviewed_by,''),COALESCE(ru.display_name,''),COALESCE(p.review_comment,''),p.submitted_at::text,COALESCE(p.reviewed_at::text,'') FROM promotion_request p JOIN skill s ON s.id=p.source_skill_id JOIN namespace sn ON sn.id=s.namespace_id JOIN skill_version v ON v.id=p.source_version_id JOIN namespace tn ON tn.id=p.target_namespace_id JOIN user_account su ON su.id=p.submitted_by LEFT JOIN user_account ru ON ru.id=p.reviewed_by WHERE p.status=$1 ORDER BY p.submitted_at DESC LIMIT $2 OFFSET $3`, status, size, page*size)
	if err != nil {
		return Page[Promotion]{}, err
	}
	defer rows.Close()
	items := make([]Promotion, 0)
	for rows.Next() {
		var value Promotion
		if err = rows.Scan(&value.ID, &value.SourceSkillID, &value.SourceSkillDisplayName, &value.SourceSkillSummary, &value.SourceNamespace, &value.SourceSkillSlug, &value.SourceVersion, &value.SourceVersionFileCount, &value.SourceVersionTotalSize, &value.SourceSkillDownloadCount, &value.SourceSkillStarCount, &value.TargetNamespace, &value.TargetSkillID, &value.Status, &value.SubmittedBy, &value.SubmittedByName, &value.ReviewedBy, &value.ReviewedByName, &value.ReviewComment, &value.SubmittedAt, &value.ReviewedAt); err != nil {
			return Page[Promotion]{}, err
		}
		items = append(items, value)
	}
	return Page[Promotion]{Items: items, Total: total, Page: page, Size: size}, rows.Err()
}

// GetPromotion 返回一个提升任务。
func (s *Service) GetPromotion(ctx context.Context, id int64) (Promotion, error) {
	var value Promotion
	err := s.pool.QueryRow(ctx, `SELECT p.id,s.id,s.display_name,s.summary,sn.slug,s.slug,v.version,v.file_count,v.total_size,s.download_count,s.star_count,tn.slug,p.target_skill_id,p.status,p.submitted_by,su.display_name,COALESCE(p.reviewed_by,''),COALESCE(ru.display_name,''),COALESCE(p.review_comment,''),p.submitted_at::text,COALESCE(p.reviewed_at::text,'') FROM promotion_request p JOIN skill s ON s.id=p.source_skill_id JOIN namespace sn ON sn.id=s.namespace_id JOIN skill_version v ON v.id=p.source_version_id JOIN namespace tn ON tn.id=p.target_namespace_id JOIN user_account su ON su.id=p.submitted_by LEFT JOIN user_account ru ON ru.id=p.reviewed_by WHERE p.id=$1`, id).Scan(&value.ID, &value.SourceSkillID, &value.SourceSkillDisplayName, &value.SourceSkillSummary, &value.SourceNamespace, &value.SourceSkillSlug, &value.SourceVersion, &value.SourceVersionFileCount, &value.SourceVersionTotalSize, &value.SourceSkillDownloadCount, &value.SourceSkillStarCount, &value.TargetNamespace, &value.TargetSkillID, &value.Status, &value.SubmittedBy, &value.SubmittedByName, &value.ReviewedBy, &value.ReviewedByName, &value.ReviewComment, &value.SubmittedAt, &value.ReviewedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Promotion{}, ErrNotFound
	}
	return value, err
}

// DecidePromotion 通过或拒绝提升；通过时物化 global 技能及版本。
func (s *Service) DecidePromotion(ctx context.Context, actorID string, id int64, approve bool, comment, requestID string, roles []string) error {
	if !slices.Contains(roles, "SUPER_ADMIN") && !slices.Contains(roles, "SKILL_ADMIN") {
		return ErrForbidden
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	status := "REJECTED"
	if approve {
		status = "APPROVED"
	}
	var sourceSkillID, sourceVersionID, targetNamespaceID int64
	var submitter string
	err = tx.QueryRow(ctx, `UPDATE promotion_request SET status=$2,reviewed_by=$3,review_comment=$4,reviewed_at=CURRENT_TIMESTAMP,lock_version=lock_version+1 WHERE id=$1 AND status='PENDING' RETURNING source_skill_id,source_version_id,target_namespace_id,submitted_by`, id, status, actorID, comment).Scan(&sourceSkillID, &sourceVersionID, &targetNamespaceID, &submitter)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	if approve {
		var targetSkillID int64
		err = tx.QueryRow(ctx, `INSERT INTO skill(namespace_id,slug,display_name,summary,owner_id,source_skill_id,visibility,created_by,updated_by) SELECT $2,s.slug,s.display_name,s.summary,s.owner_id,s.id,'PUBLIC',$3,$3 FROM skill s WHERE s.id=$1 ON CONFLICT(namespace_id,slug,owner_id) DO UPDATE SET display_name=EXCLUDED.display_name,summary=EXCLUDED.summary,updated_at=CURRENT_TIMESTAMP RETURNING id`, sourceSkillID, targetNamespaceID, actorID).Scan(&targetSkillID)
		if err != nil {
			return err
		}
		var targetVersionID int64
		err = tx.QueryRow(ctx, `INSERT INTO skill_version(skill_id,version,version_sort,changelog,manifest_json,parsed_metadata_json,status,requested_visibility,published_by,published_at,created_by,file_count,total_size,bundle_key,bundle_sha256,bundle_ready,download_ready) SELECT $2,version,version_sort,changelog,manifest_json,parsed_metadata_json,'PUBLISHED','PUBLIC',$3,CURRENT_TIMESTAMP,$3,file_count,total_size,bundle_key,bundle_sha256,bundle_ready,download_ready FROM skill_version WHERE id=$1 ON CONFLICT(skill_id,version) DO UPDATE SET status='PUBLISHED',published_by=$3,published_at=CURRENT_TIMESTAMP RETURNING id`, sourceVersionID, targetSkillID, actorID).Scan(&targetVersionID)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO skill_file(skill_version_id,file_path,content_type,size_bytes,sha256,storage_key,is_entry_file) SELECT $1,file_path,content_type,size_bytes,sha256,storage_key,is_entry_file FROM skill_file WHERE skill_version_id=$2 ON CONFLICT DO NOTHING`, targetVersionID, sourceVersionID); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "UPDATE skill SET latest_version_id=$2 WHERE id=$1", targetSkillID, targetVersionID); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "UPDATE promotion_request SET target_skill_id=$2 WHERE id=$1", id, targetSkillID); err != nil {
			return err
		}
		if err = rebuildSearch(ctx, tx, targetSkillID); err != nil {
			return err
		}
	}
	if err = writeAudit(ctx, tx, actorID, "PROMOTION_"+status, "PROMOTION", fmt.Sprint(id), requestID, nil); err != nil {
		return err
	}
	if err = writeNotification(ctx, tx, submitter, "PROMOTION", "PROMOTION", fmt.Sprint(id), "Promotion "+strings.ToLower(status), nil); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// SubmitReport 创建技能举报。
func (s *Service) SubmitReport(ctx context.Context, userID, namespaceSlug, slug, reason, details string) error {
	if strings.TrimSpace(reason) == "" {
		return ErrInvalidInput
	}
	command, err := s.pool.Exec(ctx, `INSERT INTO skill_report(skill_id,reporter_id,reason,details) SELECT s.id,$3::varchar,$4::varchar,$5::text FROM skill s JOIN namespace n ON n.id=s.namespace_id WHERE n.slug=$1::varchar AND s.slug=$2::varchar AND s.owner_id<>$3::varchar`, namespaceSlug, slug, userID, reason, details)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return ErrForbidden
	}
	return nil
}

// ListReports 分页查询举报。
func (s *Service) ListReports(ctx context.Context, status string, page, size int) (Page[Report], error) {
	page = max(page, 0)
	size = min(max(size, 1), 100)
	var total int64
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM skill_report WHERE status=$1", status).Scan(&total); err != nil {
		return Page[Report]{}, err
	}
	rows, err := s.pool.Query(ctx, `SELECT r.id,r.skill_id,n.slug,s.slug,s.display_name,r.reporter_id,r.reason,COALESCE(r.details,''),r.status,COALESCE(r.handled_by,''),COALESCE(r.handle_comment,''),r.created_at::text,COALESCE(r.handled_at::text,'') FROM skill_report r JOIN skill s ON s.id=r.skill_id JOIN namespace n ON n.id=s.namespace_id WHERE r.status=$1 ORDER BY r.created_at DESC LIMIT $2 OFFSET $3`, status, size, page*size)
	if err != nil {
		return Page[Report]{}, err
	}
	defer rows.Close()
	items := make([]Report, 0)
	for rows.Next() {
		var value Report
		if err = rows.Scan(&value.ID, &value.SkillID, &value.Namespace, &value.SkillSlug, &value.SkillDisplayName, &value.ReporterID, &value.Reason, &value.Details, &value.Status, &value.HandledBy, &value.HandleComment, &value.CreatedAt, &value.HandledAt); err != nil {
			return Page[Report]{}, err
		}
		items = append(items, value)
	}
	return Page[Report]{Items: items, Total: total, Page: page, Size: size}, rows.Err()
}

// DecideReport 解决或驳回举报，并可隐藏或归档目标技能。
func (s *Service) DecideReport(ctx context.Context, actorID string, id int64, resolve bool, disposition, comment, requestID string, roles []string) error {
	if !slices.Contains(roles, "SUPER_ADMIN") && !slices.Contains(roles, "SKILL_ADMIN") {
		return ErrForbidden
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	status := "DISMISSED"
	if resolve {
		status = "RESOLVED"
	}
	var skillID int64
	var reporter string
	err = tx.QueryRow(ctx, `UPDATE skill_report SET status=$2,disposition=$3,handled_by=$4,handle_comment=$5,handled_at=CURRENT_TIMESTAMP WHERE id=$1 AND status='PENDING' RETURNING skill_id,reporter_id`, id, status, disposition, actorID, comment).Scan(&skillID, &reporter)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	if resolve && disposition == "RESOLVE_AND_HIDE" {
		_, err = tx.Exec(ctx, `UPDATE skill SET hidden=TRUE,hidden_at=CURRENT_TIMESTAMP,hidden_by=$2 WHERE id=$1`, skillID, actorID)
	} else if resolve && disposition == "RESOLVE_AND_ARCHIVE" {
		_, err = tx.Exec(ctx, `UPDATE skill SET status='ARCHIVED',updated_at=CURRENT_TIMESTAMP WHERE id=$1`, skillID)
	}
	if err != nil {
		return err
	}
	if err = writeAudit(ctx, tx, actorID, "REPORT_"+status, "REPORT", fmt.Sprint(id), requestID, nil); err != nil {
		return err
	}
	if err = writeNotification(ctx, tx, reporter, "REPORT", "REPORT", fmt.Sprint(id), "Report "+strings.ToLower(status), nil); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// SetSkillHidden 隐藏或恢复技能并写审计。
func (s *Service) SetSkillHidden(ctx context.Context, actorID string, skillID int64, hidden bool, requestID string, roles []string) error {
	if !slices.Contains(roles, "SUPER_ADMIN") && !slices.Contains(roles, "SKILL_ADMIN") {
		return ErrForbidden
	}
	action := "SKILL_UNHIDDEN"
	if hidden {
		action = "SKILL_HIDDEN"
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	command, err := tx.Exec(ctx, `UPDATE skill SET hidden=$2,hidden_at=CASE WHEN $2 THEN CURRENT_TIMESTAMP ELSE NULL END,hidden_by=CASE WHEN $2 THEN $3 ELSE NULL END WHERE id=$1`, skillID, hidden, actorID)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return ErrNotFound
	}
	if err = writeAudit(ctx, tx, actorID, action, "SKILL", fmt.Sprint(skillID), requestID, nil); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// YankVersion 将版本标记为不可下载，并清理 latest 指针。
func (s *Service) YankVersion(ctx context.Context, actorID string, versionID int64, requestID string, roles []string) error {
	if !slices.Contains(roles, "SUPER_ADMIN") && !slices.Contains(roles, "SKILL_ADMIN") {
		return ErrForbidden
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var skillID int64
	if err = tx.QueryRow(ctx, `UPDATE skill_version SET status='YANKED',download_ready=FALSE,updated_at=CURRENT_TIMESTAMP WHERE id=$1 AND status='PUBLISHED' RETURNING skill_id`, versionID).Scan(&skillID); errors.Is(err, pgx.ErrNoRows) {
		return ErrConflict
	} else if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE skill SET latest_version_id=NULL WHERE id=$1 AND latest_version_id=$2`, skillID, versionID); err != nil {
		return err
	}
	if err = writeAudit(ctx, tx, actorID, "VERSION_YANKED", "SKILL_VERSION", fmt.Sprint(versionID), requestID, nil); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// WithdrawReview 允许提交者撤回仍待处理的审核任务。
func (s *Service) WithdrawReview(ctx context.Context, userID string, id int64) error {
	command, err := s.pool.Exec(ctx, `WITH withdrawn AS (UPDATE review_task SET status='WITHDRAWN',reviewed_at=CURRENT_TIMESTAMP WHERE id=$1 AND submitted_by=$2 AND status='PENDING' RETURNING skill_version_id) UPDATE skill_version SET status='UPLOADED',updated_at=CURRENT_TIMESTAMP WHERE id IN (SELECT skill_version_id FROM withdrawn)`, id, userID)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return ErrConflict
	}
	return nil
}

// GetSummary 返回治理中心计数。
func (s *Service) GetSummary(ctx context.Context, userID string) (Summary, error) {
	var value Summary
	err := s.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM review_task WHERE status='PENDING'),(SELECT count(*) FROM promotion_request WHERE status='PENDING'),(SELECT count(*) FROM skill_report WHERE status='PENDING'),(SELECT count(*) FROM notification WHERE user_id=$1 AND read_at IS NULL)`, userID).Scan(&value.PendingReviews, &value.PendingPromotions, &value.PendingReports, &value.UnreadNotifications)
	return value, err
}

// ListInbox 合并返回审核、提升与举报待办。
func (s *Service) ListInbox(ctx context.Context, itemType string, page, size int) (Page[InboxItem], error) {
	page = max(page, 0)
	size = min(max(size, 1), 100)
	itemType = strings.ToUpper(strings.TrimSpace(itemType))
	if itemType == "" {
		itemType = "ALL"
	}
	query := `WITH inbox AS (
SELECT 'REVIEW' AS type,r.id,'Review '||n.slug||'/'||s.slug AS title,v.version AS subtitle,r.submitted_at AS ts,n.slug AS namespace,s.slug AS skill_slug FROM review_task r JOIN skill_version v ON v.id=r.skill_version_id JOIN skill s ON s.id=v.skill_id JOIN namespace n ON n.id=s.namespace_id WHERE r.status='PENDING'
UNION ALL SELECT 'PROMOTION' AS type,p.id,'Promote '||n.slug||'/'||s.slug AS title,v.version AS subtitle,p.submitted_at AS ts,n.slug AS namespace,s.slug AS skill_slug FROM promotion_request p JOIN skill s ON s.id=p.source_skill_id JOIN skill_version v ON v.id=p.source_version_id JOIN namespace n ON n.id=s.namespace_id WHERE p.status='PENDING'
UNION ALL SELECT 'REPORT' AS type,r.id,'Report '||n.slug||'/'||s.slug AS title,r.reason AS subtitle,r.created_at AS ts,n.slug AS namespace,s.slug AS skill_slug FROM skill_report r JOIN skill s ON s.id=r.skill_id JOIN namespace n ON n.id=s.namespace_id WHERE r.status='PENDING')`
	where := ` WHERE ($1='ALL' OR type=$1)`
	var total int64
	if err := s.pool.QueryRow(ctx, query+` SELECT count(*) FROM inbox`+where, itemType).Scan(&total); err != nil {
		return Page[InboxItem]{}, err
	}
	rows, err := s.pool.Query(ctx, query+` SELECT type,id,title,subtitle,ts::text,namespace,skill_slug FROM inbox`+where+` ORDER BY ts DESC LIMIT $2 OFFSET $3`, itemType, size, page*size)
	if err != nil {
		return Page[InboxItem]{}, err
	}
	defer rows.Close()
	items := make([]InboxItem, 0)
	for rows.Next() {
		var value InboxItem
		if err = rows.Scan(&value.Type, &value.ID, &value.Title, &value.Subtitle, &value.Timestamp, &value.Namespace, &value.SkillSlug); err != nil {
			return Page[InboxItem]{}, err
		}
		items = append(items, value)
	}
	return Page[InboxItem]{Items: items, Total: total, Page: page, Size: size}, rows.Err()
}

// ListActivity 返回最近治理审计活动。
func (s *Service) ListActivity(ctx context.Context, page, size int) (Page[ActivityItem], error) {
	page = max(page, 0)
	size = min(max(size, 1), 100)
	where := ` WHERE action LIKE 'REVIEW_%' OR action LIKE 'PROMOTION_%' OR action LIKE 'REPORT_%' OR action LIKE 'SKILL_%' OR action LIKE 'VERSION_%'`
	var total int64
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log`+where).Scan(&total); err != nil {
		return Page[ActivityItem]{}, err
	}
	rows, err := s.pool.Query(ctx, `SELECT a.id,a.action,COALESCE(a.actor_user_id,''),COALESCE(u.display_name,''),COALESCE(a.target_type,''),COALESCE(a.target_id,''),a.detail_json::text,a.created_at::text FROM audit_log a LEFT JOIN user_account u ON u.id=a.actor_user_id`+where+` ORDER BY a.created_at DESC LIMIT $1 OFFSET $2`, size, page*size)
	if err != nil {
		return Page[ActivityItem]{}, err
	}
	defer rows.Close()
	items := make([]ActivityItem, 0)
	for rows.Next() {
		var value ActivityItem
		if err = rows.Scan(&value.ID, &value.Action, &value.ActorUserID, &value.ActorDisplayName, &value.TargetType, &value.TargetID, &value.Details, &value.Timestamp); err != nil {
			return Page[ActivityItem]{}, err
		}
		items = append(items, value)
	}
	return Page[ActivityItem]{Items: items, Total: total, Page: page, Size: size}, rows.Err()
}

// ListNotifications 分页返回用户通知。
func (s *Service) ListNotifications(ctx context.Context, userID, category string, page, size int) (Page[Notification], error) {
	page = max(page, 0)
	size = min(max(size, 1), 100)
	where := ` WHERE user_id=$1 AND ($2='' OR category=$2)`
	var total int64
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM notification`+where, userID, category).Scan(&total); err != nil {
		return Page[Notification]{}, err
	}
	rows, err := s.pool.Query(ctx, `SELECT id,category,category,title,content_json::text,COALESCE(target_type,''),COALESCE(NULLIF(target_id,''),'0')::bigint,COALESCE(target_type,''),COALESCE(NULLIF(target_id,''),'0')::bigint,CASE WHEN read_at IS NULL THEN 'UNREAD' ELSE 'READ' END,created_at::text,COALESCE(read_at::text,'') FROM notification`+where+` ORDER BY created_at DESC LIMIT $3 OFFSET $4`, userID, category, size, page*size)
	if err != nil {
		return Page[Notification]{}, err
	}
	defer rows.Close()
	items := make([]Notification, 0)
	for rows.Next() {
		var value Notification
		if err = rows.Scan(&value.ID, &value.Category, &value.EventType, &value.Title, &value.BodyJSON, &value.EntityType, &value.EntityID, &value.TargetType, &value.TargetID, &value.Status, &value.CreatedAt, &value.ReadAt); err != nil {
			return Page[Notification]{}, err
		}
		items = append(items, value)
	}
	return Page[Notification]{Items: items, Total: total, Page: page, Size: size}, rows.Err()
}

// UnreadCount 返回用户未读通知数。
func (s *Service) UnreadCount(ctx context.Context, userID string) (int64, error) {
	var count int64
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM notification WHERE user_id=$1 AND read_at IS NULL`, userID).Scan(&count)
	return count, err
}

// MarkNotificationRead 标记一条通知为已读并返回最新内容。
func (s *Service) MarkNotificationRead(ctx context.Context, userID string, id int64) (Notification, error) {
	var value Notification
	err := s.pool.QueryRow(ctx, `UPDATE notification SET read_at=COALESCE(read_at,CURRENT_TIMESTAMP) WHERE id=$1 AND user_id=$2 RETURNING id,category,category,title,content_json::text,COALESCE(target_type,''),COALESCE(NULLIF(target_id,''),'0')::bigint,COALESCE(target_type,''),COALESCE(NULLIF(target_id,''),'0')::bigint,'READ',created_at::text,read_at::text`, id, userID).Scan(&value.ID, &value.Category, &value.EventType, &value.Title, &value.BodyJSON, &value.EntityType, &value.EntityID, &value.TargetType, &value.TargetID, &value.Status, &value.CreatedAt, &value.ReadAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Notification{}, ErrNotFound
	}
	return value, err
}

// MarkAllNotificationsRead 标记用户全部通知为已读。
func (s *Service) MarkAllNotificationsRead(ctx context.Context, userID string) (int64, error) {
	command, err := s.pool.Exec(ctx, `UPDATE notification SET read_at=CURRENT_TIMESTAMP WHERE user_id=$1 AND read_at IS NULL`, userID)
	return command.RowsAffected(), err
}

// DeleteReadNotification 删除一条已读通知。
func (s *Service) DeleteReadNotification(ctx context.Context, userID string, id int64) error {
	command, err := s.pool.Exec(ctx, `DELETE FROM notification WHERE id=$1 AND user_id=$2 AND read_at IS NOT NULL`, id, userID)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return ErrConflict
	}
	return nil
}

// GetPreferences 返回通知偏好；未配置时返回常用站内通知默认值。
func (s *Service) GetPreferences(ctx context.Context, userID string) ([]Preference, error) {
	rows, err := s.pool.Query(ctx, `SELECT category,channel,enabled FROM notification_preference WHERE user_id=$1 ORDER BY category,channel`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := make([]Preference, 0)
	for rows.Next() {
		var value Preference
		if err = rows.Scan(&value.Category, &value.Channel, &value.Enabled); err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	if len(values) == 0 {
		for _, category := range []string{"PUBLISH", "REVIEW", "PROMOTION", "REPORT"} {
			values = append(values, Preference{Category: category, Channel: "IN_APP", Enabled: true})
		}
	}
	return values, rows.Err()
}

// UpdatePreferences 原子覆盖用户通知偏好。
func (s *Service) UpdatePreferences(ctx context.Context, userID string, values []Preference) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, value := range values {
		if strings.TrimSpace(value.Category) == "" || strings.TrimSpace(value.Channel) == "" {
			return ErrInvalidInput
		}
		if _, err = tx.Exec(ctx, `INSERT INTO notification_preference(user_id,category,channel,enabled) VALUES($1,$2,$3,$4) ON CONFLICT(user_id,category,channel) DO UPDATE SET enabled=EXCLUDED.enabled,updated_at=CURRENT_TIMESTAMP`, userID, value.Category, value.Channel, value.Enabled); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// ListAuditLogs 分页查询审计日志。
func (s *Service) ListAuditLogs(ctx context.Context, action, userID, requestID, ipAddress, resourceType, resourceID, startTime, endTime string, page, size int) (Page[AuditLog], error) {
	page = max(page, 0)
	size = min(max(size, 1), 100)
	where := ` WHERE ($1='' OR a.action=$1) AND ($2='' OR a.actor_user_id=$2) AND ($3='' OR a.request_id=$3) AND ($4='' OR a.client_ip=$4) AND ($5='' OR a.target_type=$5) AND ($6='' OR a.target_id=$6) AND ($7='' OR a.created_at>=NULLIF($7,'')::timestamptz) AND ($8='' OR a.created_at<=NULLIF($8,'')::timestamptz)`
	var total int64
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log a`+where, action, userID, requestID, ipAddress, resourceType, resourceID, startTime, endTime).Scan(&total); err != nil {
		return Page[AuditLog]{}, err
	}
	rows, err := s.pool.Query(ctx, `SELECT a.id::text,COALESCE(a.actor_user_id,''),COALESCE(u.username,''),a.action,a.detail_json::text,COALESCE(a.request_id,''),COALESCE(a.target_type,''),COALESCE(a.target_id,''),a.created_at::text,COALESCE(a.client_ip,'') FROM audit_log a LEFT JOIN user_account u ON u.id=a.actor_user_id`+where+` ORDER BY a.created_at DESC LIMIT $9 OFFSET $10`, action, userID, requestID, ipAddress, resourceType, resourceID, startTime, endTime, size, page*size)
	if err != nil {
		return Page[AuditLog]{}, err
	}
	defer rows.Close()
	items := make([]AuditLog, 0)
	for rows.Next() {
		var value AuditLog
		if err = rows.Scan(&value.ID, &value.UserID, &value.Username, &value.Action, &value.Details, &value.RequestID, &value.ResourceType, &value.ResourceID, &value.Timestamp, &value.IPAddress); err != nil {
			return Page[AuditLog]{}, err
		}
		items = append(items, value)
	}
	return Page[AuditLog]{Items: items, Total: total, Page: page, Size: size}, rows.Err()
}

// RebuildSearchIndex 重建全部已发布技能的搜索文档。
func (s *Service) RebuildSearchIndex(ctx context.Context, roles []string) error {
	if !slices.Contains(roles, "SUPER_ADMIN") {
		return ErrForbidden
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, `TRUNCATE skill_search_document`); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO skill_search_document(skill_id,namespace_slug,skill_slug,title,summary,keywords,search_vector) SELECT s.id,n.slug,s.slug,s.display_name,s.summary,s.slug,to_tsvector('simple',coalesce(s.display_name,'')||' '||coalesce(s.summary,'')||' '||s.slug) FROM skill s JOIN namespace n ON n.id=s.namespace_id JOIN skill_version v ON v.id=s.latest_version_id WHERE s.status='ACTIVE' AND s.hidden=FALSE AND v.status='PUBLISHED'`)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func rebuildSearch(ctx context.Context, tx pgx.Tx, skillID int64) error {
	_, err := tx.Exec(ctx, `INSERT INTO skill_search_document(skill_id,namespace_slug,skill_slug,title,summary,keywords,search_vector) SELECT s.id,n.slug,s.slug,s.display_name,s.summary,s.slug,to_tsvector('simple',coalesce(s.display_name,'')||' '||coalesce(s.summary,'')||' '||s.slug) FROM skill s JOIN namespace n ON n.id=s.namespace_id WHERE s.id=$1 ON CONFLICT(skill_id) DO UPDATE SET title=EXCLUDED.title,summary=EXCLUDED.summary,search_vector=EXCLUDED.search_vector,updated_at=CURRENT_TIMESTAMP`, skillID)
	return err
}
func writeAudit(ctx context.Context, tx pgx.Tx, actor, action, targetType, targetID, requestID string, details any) error {
	payload, _ := json.Marshal(details)
	if details == nil {
		payload = []byte("{}")
	}
	_, err := tx.Exec(ctx, `INSERT INTO audit_log(actor_user_id,action,target_type,target_id,request_id,detail_json) VALUES($1,$2,$3,$4,$5,$6)`, actor, action, targetType, targetID, requestID, payload)
	return err
}
func writeNotification(ctx context.Context, tx pgx.Tx, userID, category, targetType, targetID, title string, content any) error {
	payload, _ := json.Marshal(content)
	if content == nil {
		payload = []byte("{}")
	}
	_, err := tx.Exec(ctx, `INSERT INTO notification(user_id,category,target_type,target_id,title,content_json) VALUES($1,$2,$3,$4,$5,$6)`, userID, category, targetType, targetID, title, payload)
	return err
}
