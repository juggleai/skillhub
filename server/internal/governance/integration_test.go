package governance_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/juggle/skillhub/server/internal/auth"
	"github.com/juggle/skillhub/server/internal/governance"
	"github.com/juggle/skillhub/server/internal/skill"
	"github.com/juggle/skillhub/server/internal/storage"
	"github.com/juggle/skillhub/server/migrations"
)

func TestReviewAndNotificationFlowAgainstPostgreSQL(t *testing.T) {
	databaseURL := os.Getenv("SKILLHUB_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SKILLHUB_TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err = migrations.Run(ctx, pool); err != nil {
		t.Fatal(err)
	}
	authService := auth.NewService(auth.NewRepository(pool), time.Hour)
	owner, err := authService.Register(ctx, "governance-owner", "governance-owner@example.com", "secure-password")
	if err != nil {
		t.Fatal(err)
	}
	reviewer, err := authService.Register(ctx, "governance-reviewer", "governance-reviewer@example.com", "secure-password")
	if err != nil {
		t.Fatal(err)
	}
	reporter, err := authService.Register(ctx, "governance-reporter", "governance-reporter@example.com", "secure-password")
	if err != nil {
		t.Fatal(err)
	}
	store, err := storage.NewLocalStore(filepath.Join(t.TempDir(), "objects"))
	if err != nil {
		t.Fatal(err)
	}
	skillService := skill.NewService(skill.NewRepository(pool), store)
	published, err := skillService.Publish(ctx, owner.User.ID, "global", "PUBLIC", nil, governancePackage(t))
	if err != nil {
		t.Fatal(err)
	}
	var reviewID int64
	if err = pool.QueryRow(ctx, `SELECT id FROM review_task WHERE skill_version_id=(SELECT id FROM skill_version WHERE skill_id=$1 AND version='1.0.0') AND status='PENDING'`, published.SkillID).Scan(&reviewID); err != nil {
		t.Fatal(err)
	}
	service := governance.NewService(pool, store)

	// TIPS: 两个审核请求同时竞争同一条 PENDING 记录，数据库条件更新必须保证只有一个成功。
	results := make(chan error, 2)
	var wait sync.WaitGroup
	for range 2 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			results <- service.DecideReview(ctx, reviewer.User.ID, reviewID, true, "approved", "req-concurrent", []string{"SKILL_ADMIN"})
		}()
	}
	wait.Wait()
	close(results)
	var successes, conflicts int
	for decisionErr := range results {
		switch {
		case decisionErr == nil:
			successes++
		case errors.Is(decisionErr, governance.ErrConflict):
			conflicts++
		default:
			t.Fatalf("unexpected decision error: %v", decisionErr)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("successes=%d conflicts=%d", successes, conflicts)
	}
	var versionStatus string
	if err = pool.QueryRow(ctx, `SELECT status FROM skill_version WHERE skill_id=$1 AND version='1.0.0'`, published.SkillID).Scan(&versionStatus); err != nil || versionStatus != "PUBLISHED" {
		t.Fatalf("version status=%s error=%v", versionStatus, err)
	}
	if err = service.SubmitReport(ctx, reporter.User.ID, "global", "governance-flow", "QUALITY", "needs review"); err != nil {
		t.Fatal(err)
	}
	reports, err := service.ListReports(ctx, "PENDING", 0, 20)
	if err != nil || len(reports.Items) == 0 {
		t.Fatalf("reports=%#v error=%v", reports, err)
	}
	if err = service.DecideReport(ctx, reviewer.User.ID, reports.Items[0].ID, true, "RESOLVE_ONLY", "handled", "req-report", []string{"SKILL_ADMIN"}); err != nil {
		t.Fatal(err)
	}
	notifications, err := service.ListNotifications(ctx, owner.User.ID, "", 0, 20)
	if err != nil || len(notifications.Items) != 1 || notifications.Items[0].Status != "UNREAD" {
		t.Fatalf("notifications=%#v error=%v", notifications, err)
	}
	if _, err = service.MarkNotificationRead(ctx, owner.User.ID, notifications.Items[0].ID); err != nil {
		t.Fatal(err)
	}
	if count, countErr := service.UnreadCount(ctx, owner.User.ID); countErr != nil || count != 0 {
		t.Fatalf("unread=%d error=%v", count, countErr)
	}
	var scannerStatuses int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM skill_version WHERE status IN ('SCANNING','SCAN_FAILED')`).Scan(&scannerStatuses); err != nil || scannerStatuses != 0 {
		t.Fatalf("scanner statuses=%d error=%v", scannerStatuses, err)
	}
}

func governancePackage(t *testing.T) skill.Package {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	entry, err := writer.Create("SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = entry.Write([]byte("---\nname: Governance Flow\ndescription: Governance integration test\nversion: 1.0.0\n---\n# Governance"))
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	result, err := skill.ExtractZip(buffer.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return result
}
