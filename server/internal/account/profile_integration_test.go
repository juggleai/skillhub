package account_test

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/juggle/skillhub/server/internal/account"
	"github.com/juggle/skillhub/server/internal/auth"
	"github.com/juggle/skillhub/server/migrations"
)

// immediatePolicy 对应人工审核关闭的默认部署形态。
var immediatePolicy = account.ProfilePolicy{
	Fields: map[string]account.ProfileFieldRule{
		"displayName": {Editable: true, RequiresReview: false},
		"email":       {Editable: false, RequiresReview: false},
	},
	Order: []string{"displayName", "email"},
}

// reviewPolicy 对应显式开启人工审核的部署形态。
var reviewPolicy = account.ProfilePolicy{
	Fields: map[string]account.ProfileFieldRule{
		"displayName": {Editable: true, RequiresReview: true},
		"email":       {Editable: false, RequiresReview: false},
	},
	Order: []string{"displayName", "email"},
}

func profileTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	databaseURL := os.Getenv("SKILLHUB_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SKILLHUB_TEST_DATABASE_URL is not configured")
	}
	pool, err := pgxpool.New(context.Background(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err = migrations.Run(context.Background(), pool); err != nil {
		t.Fatal(err)
	}
	return pool
}

// newProfileUser 注册一个测试用户。
//
// TIPS: 用户名带纳秒后缀，保证同一个库上重复跑测试不会撞 username 唯一约束，
// 不依赖每次执行前手工重建测试库。
func newProfileUser(t *testing.T, pool *pgxpool.Pool, prefix string) (string, *account.Service) {
	t.Helper()
	username := fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
	session, err := auth.NewService(auth.NewRepository(pool), time.Hour).Register(
		context.Background(), username, username+"@example.com", "secure-password")
	if err != nil {
		t.Fatal(err)
	}
	return session.User.ID, account.NewService(account.NewRepository(pool), nil)
}

func TestProfileImmediateUpdate(t *testing.T) {
	pool := profileTestPool(t)
	ctx := context.Background()
	userID, service := newProfileUser(t, pool, "profile-immediate")

	result, err := service.UpdateProfile(ctx, userID, map[string]string{"displayName": "新名字"}, immediatePolicy, "req-1")
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "APPLIED" {
		t.Fatalf("期望 APPLIED，实际 %s", result.Status)
	}

	profile, err := service.GetProfile(ctx, userID, immediatePolicy)
	if err != nil {
		t.Fatal(err)
	}
	if profile.DisplayName != "新名字" {
		t.Fatalf("展示名未写入账户，实际 %q", profile.DisplayName)
	}
	if profile.PendingChanges != nil {
		t.Fatalf("立即生效不应产生待审记录，实际 %+v", profile.PendingChanges)
	}
	// 立即生效路径必须留下审计。
	var auditCount int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE actor_user_id=$1 AND action='PROFILE_UPDATE'`, userID).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 {
		t.Fatalf("期望 1 条 PROFILE_UPDATE 审计，实际 %d", auditCount)
	}
	// 审核队列必须为空。
	page, err := service.ListProfileReviews(ctx, "PENDING", 0, 20, "DESC")
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range page.Items {
		if item.UserID == userID {
			t.Fatal("人工审核关闭时不应出现待审记录")
		}
	}
}

func TestProfilePendingReviewFlow(t *testing.T) {
	pool := profileTestPool(t)
	ctx := context.Background()
	userID, service := newProfileUser(t, pool, "profile-review")
	reviewerID, _ := newProfileUser(t, pool, "profile-reviewer")

	result, err := service.UpdateProfile(ctx, userID, map[string]string{"displayName": "待审名"}, reviewPolicy, "req-2")
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "PENDING_REVIEW" {
		t.Fatalf("期望 PENDING_REVIEW，实际 %s", result.Status)
	}

	// 待审期间自助查询回显申请值，账户值未变。
	profile, err := service.GetProfile(ctx, userID, reviewPolicy)
	if err != nil {
		t.Fatal(err)
	}
	if profile.DisplayName != "待审名" {
		t.Fatalf("待审期间应回显申请值，实际 %q", profile.DisplayName)
	}
	if profile.PendingChanges == nil || profile.PendingChanges.Status != "PENDING" {
		t.Fatalf("应返回 PENDING 记录，实际 %+v", profile.PendingChanges)
	}
	var stored string
	if err = pool.QueryRow(ctx, `SELECT display_name FROM user_account WHERE id=$1`, userID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == "待审名" {
		t.Fatal("待审期间不得写入账户")
	}

	page, err := service.ListProfileReviews(ctx, "PENDING", 0, 20, "DESC")
	if err != nil {
		t.Fatal(err)
	}
	var target *account.ProfileReviewSummary
	for index := range page.Items {
		if page.Items[index].UserID == userID {
			target = &page.Items[index]
		}
	}
	if target == nil {
		t.Fatal("待审列表缺少刚提交的请求")
	}
	if target.RequestedDisplayName == nil || *target.RequestedDisplayName != "待审名" {
		t.Fatalf("申请展示名不正确: %+v", target.RequestedDisplayName)
	}
	if target.MachineResult == nil || *target.MachineResult != "SKIPPED" {
		t.Fatalf("机器审核结果必须恒为 SKIPPED，实际 %+v", target.MachineResult)
	}
	if target.Username == "" {
		t.Fatal("列表必须带出提交人用户名")
	}

	if err = service.ApproveProfileReview(ctx, reviewerID, target.ID, "req-3"); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `SELECT display_name FROM user_account WHERE id=$1`, userID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != "待审名" {
		t.Fatalf("通过后应写入账户，实际 %q", stored)
	}
	// 重复审核必须冲突。
	if err = service.ApproveProfileReview(ctx, reviewerID, target.ID, "req-4"); err == nil {
		t.Fatal("重复审核应返回错误")
	}
}

func TestProfileRejectRequiresComment(t *testing.T) {
	pool := profileTestPool(t)
	ctx := context.Background()
	userID, service := newProfileUser(t, pool, "profile-reject")
	reviewerID, _ := newProfileUser(t, pool, "profile-rejecter")

	if _, err := service.UpdateProfile(ctx, userID, map[string]string{"displayName": "被驳回名"}, reviewPolicy, "req-5"); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := pool.QueryRow(ctx, `SELECT id FROM profile_change_request WHERE user_id=$1 AND status='PENDING'`, userID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if err := service.RejectProfileReview(ctx, reviewerID, id, "   ", "req-6"); err == nil {
		t.Fatal("缺少审核意见时应拒绝")
	}
	if err := service.RejectProfileReview(ctx, reviewerID, id, "名称不合规", "req-7"); err != nil {
		t.Fatal(err)
	}

	profile, err := service.GetProfile(ctx, userID, reviewPolicy)
	if err != nil {
		t.Fatal(err)
	}
	if profile.PendingChanges == nil || profile.PendingChanges.Status != "REJECTED" {
		t.Fatalf("应返回 REJECTED 记录，实际 %+v", profile.PendingChanges)
	}
	if profile.PendingChanges.ReviewComment == nil || *profile.PendingChanges.ReviewComment != "名称不合规" {
		t.Fatalf("应返回审核意见，实际 %+v", profile.PendingChanges.ReviewComment)
	}
	// 驳回后展示名回落账户当前值，不再回显申请值。
	if profile.DisplayName == "被驳回名" {
		t.Fatal("驳回后不应继续回显申请值")
	}
}

func TestProfilePendingRequestSuperseded(t *testing.T) {
	pool := profileTestPool(t)
	ctx := context.Background()
	userID, service := newProfileUser(t, pool, "profile-supersede")

	if _, err := service.UpdateProfile(ctx, userID, map[string]string{"displayName": "第一次"}, reviewPolicy, "req-8"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.UpdateProfile(ctx, userID, map[string]string{"displayName": "第二次"}, reviewPolicy, "req-9"); err != nil {
		t.Fatal(err)
	}
	var pendingCount, cancelledCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status='PENDING'), count(*) FILTER (WHERE status='CANCELLED')
		FROM profile_change_request WHERE user_id=$1`, userID).Scan(&pendingCount, &cancelledCount); err != nil {
		t.Fatal(err)
	}
	if pendingCount != 1 {
		t.Fatalf("同一用户至多一条待审，实际 %d", pendingCount)
	}
	if cancelledCount != 1 {
		t.Fatalf("旧请求应被置为 CANCELLED，实际 %d", cancelledCount)
	}
	profile, err := service.GetProfile(ctx, userID, reviewPolicy)
	if err != nil {
		t.Fatal(err)
	}
	if profile.DisplayName != "第二次" {
		t.Fatalf("应回显最新申请值，实际 %q", profile.DisplayName)
	}
}

func TestProfileRejectsInvalidInput(t *testing.T) {
	pool := profileTestPool(t)
	ctx := context.Background()
	userID, service := newProfileUser(t, pool, "profile-invalid")

	cases := []struct {
		name    string
		changes map[string]string
	}{
		{"空请求", map[string]string{}},
		{"只读字段", map[string]string{"email": "new@example.com"}},
		{"未知字段", map[string]string{"nickname": "x"}},
		{"空展示名", map[string]string{"displayName": "   "}},
		{"超长展示名", map[string]string{"displayName": "很长的名字很长的名字很长的名字很长的名字很长的名字很长的名字很长的名字"}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := service.UpdateProfile(ctx, userID, testCase.changes, immediatePolicy, "req-invalid"); err == nil {
				t.Fatal("应返回参数错误")
			}
		})
	}
	// 任何一次失败都不得留下变更记录。
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM profile_change_request WHERE user_id=$1`, userID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("非法请求不应产生变更记录，实际 %d", count)
	}
}

func TestProfileReviewAuditAndStatusFilter(t *testing.T) {
	pool := profileTestPool(t)
	ctx := context.Background()
	userID, service := newProfileUser(t, pool, "profile-audit")
	reviewerID, _ := newProfileUser(t, pool, "profile-auditor")

	if _, err := service.UpdateProfile(ctx, userID, map[string]string{"displayName": "审计名"}, reviewPolicy, "req-10"); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := pool.QueryRow(ctx, `SELECT id FROM profile_change_request WHERE user_id=$1 AND status='PENDING'`, userID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if err := service.ApproveProfileReview(ctx, reviewerID, id, "req-11"); err != nil {
		t.Fatal(err)
	}

	var auditCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_log
		WHERE actor_user_id=$1 AND action='PROFILE_REVIEW_APPROVE' AND target_id=$2`,
		reviewerID, strconv.FormatInt(id, 10)).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 {
		t.Fatalf("期望 1 条审核审计，实际 %d", auditCount)
	}

	// 已处理请求按 APPROVED 状态可查，且带出审核人展示名。
	page, err := service.ListProfileReviews(ctx, "APPROVED", 0, 20, "DESC")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range page.Items {
		if item.ID == id {
			found = true
			if item.ReviewerName == nil || *item.ReviewerName == "" {
				t.Fatal("已处理请求必须带出审核人展示名")
			}
			if item.ReviewedAt == nil {
				t.Fatal("已处理请求必须带出审核时间")
			}
		}
	}
	if !found {
		t.Fatal("APPROVED 过滤未返回刚通过的请求")
	}

	if _, err = service.ListProfileReviews(ctx, "NOT_A_STATUS", 0, 20, "DESC"); err == nil {
		t.Fatal("未知状态应返回参数错误")
	}
}
