package account

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// profileChangeRequest 描述一条资料变更请求的持久化形态。
type profileChangeRequest struct {
	ID            int64
	UserID        string
	Changes       map[string]string
	Status        string
	MachineResult string
	ReviewComment string
	CreatedAt     time.Time
}

// accountProfile 描述用户资料的账户当前值。
type accountProfile struct {
	DisplayName string
	AvatarURL   string
	Email       string
}

func (r *Repository) findProfile(ctx context.Context, userID string) (accountProfile, error) {
	var value accountProfile
	err := r.pool.QueryRow(ctx, `SELECT display_name,COALESCE(avatar_url,''),COALESCE(email,'')
		FROM user_account WHERE id=$1`, userID).Scan(&value.DisplayName, &value.AvatarURL, &value.Email)
	if errors.Is(err, pgx.ErrNoRows) {
		return accountProfile{}, ErrNotFound
	}
	if err != nil {
		return accountProfile{}, fmt.Errorf("查询用户资料: %w", err)
	}
	return value, nil
}

// findLatestVisibleRequest 返回用户最近一条 PENDING 或 REJECTED 请求，供自助查询回显。
func (r *Repository) findLatestVisibleRequest(ctx context.Context, userID string) (*profileChangeRequest, error) {
	var value profileChangeRequest
	var changes []byte
	var comment *string
	err := r.pool.QueryRow(ctx, `SELECT id,user_id,changes,status,machine_result,review_comment,created_at
		FROM profile_change_request
		WHERE user_id=$1 AND status IN ('PENDING','REJECTED')
		ORDER BY created_at DESC, id DESC LIMIT 1`, userID).Scan(
		&value.ID, &value.UserID, &changes, &value.Status, &value.MachineResult, &comment, &value.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("查询资料变更请求: %w", err)
	}
	// TIPS: 库里的 JSON 若被外部写坏，这里降级为无待审记录，不能让自助查询整体失败。
	if json.Unmarshal(changes, &value.Changes) != nil {
		return nil, nil
	}
	if comment != nil {
		value.ReviewComment = *comment
	}
	return &value, nil
}

// applyProfileChanges 在事务内写入账户字段、落变更请求记录并写审计。
// immediate 为立即生效字段，pending 为待审字段，两者可同时非空。
func (r *Repository) applyProfileChanges(ctx context.Context, userID string, immediate, pending, oldValues map[string]string, requestID string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if len(immediate) > 0 {
		if displayName, ok := immediate["displayName"]; ok {
			command, execErr := tx.Exec(ctx, `UPDATE user_account SET display_name=$2,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, userID, displayName)
			if execErr != nil {
				return fmt.Errorf("更新展示名: %w", execErr)
			}
			if command.RowsAffected() != 1 {
				return ErrNotFound
			}
		}
		if err = insertChangeRequest(ctx, tx, userID, immediate, oldValues, "APPROVED"); err != nil {
			return err
		}
		detail, _ := json.Marshal(map[string]any{"changes": immediate, "oldValues": oldValues})
		if _, err = tx.Exec(ctx, `INSERT INTO audit_log(actor_user_id,action,target_type,target_id,request_id,detail_json)
			VALUES($1,'PROFILE_UPDATE','USER',$1,$2,$3)`, userID, requestID, detail); err != nil {
			return fmt.Errorf("记录资料变更审计: %w", err)
		}
	}

	if len(pending) > 0 {
		// 同一用户至多一条待审记录，新申请覆盖旧申请。
		if _, err = tx.Exec(ctx, `UPDATE profile_change_request SET status='CANCELLED'
			WHERE user_id=$1 AND status='PENDING'`, userID); err != nil {
			return fmt.Errorf("取消既有待审请求: %w", err)
		}
		if err = insertChangeRequest(ctx, tx, userID, pending, oldValues, "PENDING"); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func insertChangeRequest(ctx context.Context, tx pgx.Tx, userID string, changes, oldValues map[string]string, status string) error {
	changesJSON, err := json.Marshal(changes)
	if err != nil {
		return fmt.Errorf("序列化变更内容: %w", err)
	}
	// 只保留本次真正变更字段的旧值快照。
	snapshot := make(map[string]string, len(changes))
	for field := range changes {
		if old, ok := oldValues[field]; ok {
			snapshot[field] = old
		}
	}
	oldJSON, err := json.Marshal(snapshot)
	if err != nil {
		return fmt.Errorf("序列化旧值快照: %w", err)
	}
	// machine_result 恒为 SKIPPED：本仓库不执行机器审核，不得伪造结论。
	if _, err = tx.Exec(ctx, `INSERT INTO profile_change_request(user_id,changes,old_values,status,machine_result)
		VALUES($1,$2,$3,$4,'SKIPPED')`, userID, changesJSON, oldJSON, status); err != nil {
		return fmt.Errorf("保存资料变更请求: %w", err)
	}
	return nil
}

func (r *Repository) listProfileReviews(ctx context.Context, status string, page, size int, ascending bool) ([]ProfileReviewSummary, int64, error) {
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM profile_change_request WHERE status=$1`, status).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("统计资料审核请求: %w", err)
	}
	// PENDING 队列按提交时间排序，已处理队列按审核时间排序。
	orderColumn := "reviewed_at"
	if status == "PENDING" {
		orderColumn = "created_at"
	}
	direction := "DESC"
	if ascending {
		direction = "ASC"
	}
	// TIPS: 两次 LEFT JOIN user_account 分别取提交人与审核人，避免逐行回查造成 N+1。
	query := fmt.Sprintf(`SELECT p.id,p.user_id,u.username,u.display_name,p.changes,p.status,p.machine_result,
			p.reviewer_id,r.display_name,p.review_comment,p.created_at,p.reviewed_at
		FROM profile_change_request p
		JOIN user_account u ON u.id=p.user_id
		LEFT JOIN user_account r ON r.id=p.reviewer_id
		WHERE p.status=$1
		ORDER BY p.%s %s NULLS LAST, p.id %s
		LIMIT $2 OFFSET $3`, orderColumn, direction, direction)
	rows, err := r.pool.Query(ctx, query, status, size, page*size)
	if err != nil {
		return nil, 0, fmt.Errorf("查询资料审核请求: %w", err)
	}
	defer rows.Close()

	items := make([]ProfileReviewSummary, 0)
	for rows.Next() {
		var (
			item         ProfileReviewSummary
			changes      []byte
			currentName  string
			reviewerID   *string
			reviewerName *string
			comment      *string
			reviewedAt   *time.Time
		)
		if err = rows.Scan(&item.ID, &item.UserID, &item.Username, &currentName, &changes, &item.Status,
			&item.MachineResult, &reviewerID, &reviewerName, &comment, &item.CreatedAt, &reviewedAt); err != nil {
			return nil, 0, fmt.Errorf("读取资料审核请求: %w", err)
		}
		item.CurrentDisplayName = &currentName
		var parsed map[string]string
		if json.Unmarshal(changes, &parsed) == nil {
			if requested, ok := parsed["displayName"]; ok {
				item.RequestedDisplayName = &requested
			}
		}
		item.ReviewerID = reviewerID
		item.ReviewerName = reviewerName
		item.ReviewComment = comment
		item.ReviewedAt = reviewedAt
		items = append(items, item)
	}
	return items, total, rows.Err()
}

// decideProfileReview 审核一条 PENDING 请求：approve 时把变更写入账户。
func (r *Repository) decideProfileReview(ctx context.Context, reviewerID string, id int64, approve bool, comment, requestID string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var userID string
	var changes []byte
	// 行锁保证并发审核只有一方成功，另一方看到非 PENDING 状态。
	err = tx.QueryRow(ctx, `SELECT user_id,changes FROM profile_change_request
		WHERE id=$1 AND status='PENDING' FOR UPDATE`, id).Scan(&userID, &changes)
	if errors.Is(err, pgx.ErrNoRows) {
		// 区分"不存在"与"已被处理"，前者 404 后者 409。
		var exists bool
		if scanErr := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM profile_change_request WHERE id=$1)`, id).Scan(&exists); scanErr != nil {
			return fmt.Errorf("确认资料变更请求: %w", scanErr)
		}
		if !exists {
			return ErrNotFound
		}
		return ErrConflict
	}
	if err != nil {
		return fmt.Errorf("加载资料变更请求: %w", err)
	}

	status, action := "REJECTED", "PROFILE_REVIEW_REJECT"
	if approve {
		status, action = "APPROVED", "PROFILE_REVIEW_APPROVE"
		var parsed map[string]string
		if err = json.Unmarshal(changes, &parsed); err != nil {
			return fmt.Errorf("解析变更内容: %w", err)
		}
		if displayName, ok := parsed["displayName"]; ok {
			if _, err = tx.Exec(ctx, `UPDATE user_account SET display_name=$2,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, userID, displayName); err != nil {
				return fmt.Errorf("应用展示名变更: %w", err)
			}
		}
	}

	if _, err = tx.Exec(ctx, `UPDATE profile_change_request
		SET status=$2,reviewer_id=$3,review_comment=$4,reviewed_at=CURRENT_TIMESTAMP WHERE id=$1`,
		id, status, reviewerID, nullableText(comment)); err != nil {
		return fmt.Errorf("更新资料变更请求: %w", err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO audit_log(actor_user_id,action,target_type,target_id,request_id,detail_json)
		VALUES($1,$2,'PROFILE_CHANGE_REQUEST',$3,$4,jsonb_build_object('targetUserId',$5::text))`,
		reviewerID, action, fmt.Sprint(id), requestID, userID); err != nil {
		return fmt.Errorf("记录资料审核审计: %w", err)
	}
	return tx.Commit(ctx)
}

func nullableText(value string) any {
	if value == "" {
		return nil
	}
	return value
}
