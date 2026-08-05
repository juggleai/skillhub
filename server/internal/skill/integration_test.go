package skill_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/juggle/skillhub/server/internal/auth"
	ns "github.com/juggle/skillhub/server/internal/namespace"
	"github.com/juggle/skillhub/server/internal/skill"
	"github.com/juggle/skillhub/server/internal/storage"
	"github.com/juggle/skillhub/server/migrations"
)

func TestScannerFreeSkillFlowAgainstPostgreSQL(t *testing.T) {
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
	owner, err := authService.Register(ctx, "skill-owner", "skill-owner@example.com", "secure-password")
	if err != nil {
		t.Fatal(err)
	}
	outsider, err := authService.Register(ctx, "skill-outsider", "skill-outsider@example.com", "secure-password")
	if err != nil {
		t.Fatal(err)
	}
	spaceService := ns.NewService(ns.NewRepository(pool))
	if _, err = spaceService.Create(ctx, owner.User.ID, "skill-team", "Skill Team", "", "req-space"); err != nil {
		t.Fatal(err)
	}
	store, err := storage.NewLocalStore(filepath.Join(t.TempDir(), "objects"))
	if err != nil {
		t.Fatal(err)
	}
	service := skill.NewService(skill.NewRepository(pool), store)
	publicResult, err := service.Publish(ctx, owner.User.ID, "global", "PUBLIC", nil, makePackage(t, "Public Skill", "1.0.0"))
	if err != nil {
		t.Fatal(err)
	}
	if publicResult.Status != "PENDING_REVIEW" {
		t.Fatalf("public status=%s", publicResult.Status)
	}
	namespaceResult, err := service.Publish(ctx, owner.User.ID, "skill-team", "NAMESPACE_ONLY", nil, makePackage(t, "Namespace Skill", "1.0.0"))
	if err != nil {
		t.Fatal(err)
	}
	if namespaceResult.Status != "PENDING_REVIEW" {
		t.Fatalf("namespace status=%s", namespaceResult.Status)
	}
	privateResult, err := service.Publish(ctx, owner.User.ID, "skill-team", "PRIVATE", nil, makePackage(t, "Private Skill", "1.0.0"))
	if err != nil {
		t.Fatal(err)
	}
	if privateResult.Status != "UPLOADED" {
		t.Fatalf("private status=%s", privateResult.Status)
	}
	adminResult, err := service.Publish(ctx, owner.User.ID, "global", "PUBLIC", []string{"SUPER_ADMIN"}, makePackage(t, "Admin Skill", "1.0.0"))
	if err != nil {
		t.Fatal(err)
	}
	if adminResult.Status != "PUBLISHED" {
		t.Fatalf("admin status=%s", adminResult.Status)
	}
	var scannerStatuses int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM skill_version WHERE status IN ('SCANNING','SCAN_FAILED')`).Scan(&scannerStatuses); err != nil || scannerStatuses != 0 {
		t.Fatalf("scanner statuses=%d error=%v", scannerStatuses, err)
	}
	var pendingReviews int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM review_task WHERE status='PENDING'`).Scan(&pendingReviews); err != nil || pendingReviews != 2 {
		t.Fatalf("pending reviews=%d error=%v", pendingReviews, err)
	}
	if _, err = service.GetDetail(ctx, outsider.User.ID, "skill-team", "private-skill", nil); !errors.Is(err, skill.ErrForbidden) {
		t.Fatalf("private outsider error=%v", err)
	}
	stream, file, err := service.OpenFile(ctx, "", "global", "admin-skill", "1.0.0", "SKILL.md", nil)
	if err != nil {
		t.Fatal(err)
	}
	stream.Close()
	if file.ContentType != "text/markdown" {
		t.Fatalf("content type=%s", file.ContentType)
	}
	if _, err = service.SetTag(ctx, owner.User.ID, "global", "admin-skill", "stable", "1.0.0", []string{"SUPER_ADMIN"}); err != nil {
		t.Fatal(err)
	}
	resolved, err := service.Resolve(ctx, "", "global", "admin-skill", "", "stable", "", nil)
	if err != nil || resolved.Version != "1.0.0" {
		t.Fatalf("resolved=%#v error=%v", resolved, err)
	}
	search, err := service.Search(ctx, "", "Admin", "", "", "relevance", 0, 10)
	if err != nil || search.Total != 1 {
		t.Fatalf("search total=%d error=%v", search.Total, err)
	}
	if err = service.SetStar(ctx, outsider.User.ID, adminResult.SkillID, true); err != nil {
		t.Fatal(err)
	}
	if err = service.SetRating(ctx, outsider.User.ID, adminResult.SkillID, 5); err != nil {
		t.Fatal(err)
	}
	if err = service.SetSubscription(ctx, outsider.User.ID, adminResult.SkillID, true); err != nil {
		t.Fatal(err)
	}
	if err = service.ChangeSkillStatus(ctx, owner.User.ID, "global", "admin-skill", "ARCHIVED", []string{"SUPER_ADMIN"}); err != nil {
		t.Fatal(err)
	}
	if err = service.ChangeSkillStatus(ctx, owner.User.ID, "global", "admin-skill", "ACTIVE", []string{"SUPER_ADMIN"}); err != nil {
		t.Fatal(err)
	}
}

func makePackage(t *testing.T, name, version string) skill.Package {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	entry, err := writer.Create("SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = entry.Write([]byte("---\nname: " + name + "\ndescription: Integration test\nversion: " + version + "\n---\n# " + name))
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	result, err := skill.ExtractZip(buffer.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return result
}
