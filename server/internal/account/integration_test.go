package account_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/juggle/skillhub/server/internal/account"
	"github.com/juggle/skillhub/server/internal/auth"
	ns "github.com/juggle/skillhub/server/internal/namespace"
	"github.com/juggle/skillhub/server/migrations"
)

type resetCodeCapture struct{ email, code string }

func (s *resetCodeCapture) SendPasswordResetCode(_ context.Context, email, code string) error {
	s.email = email
	s.code = code
	return nil
}

func TestAccountAndNamespaceFlowAgainstPostgreSQL(t *testing.T) {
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
	adminSession, err := authService.Register(ctx, "space-admin", "space-admin@example.com", "secure-password")
	if err != nil {
		t.Fatal(err)
	}
	memberSession, err := authService.Register(ctx, "space-member", "space-member@example.com", "secure-password")
	if err != nil {
		t.Fatal(err)
	}
	sender := &resetCodeCapture{}
	accountService := account.NewService(account.NewRepository(pool), sender)
	if err = accountService.UpdateRole(ctx, adminSession.User.ID, adminSession.User.ID, "USER_ADMIN", "req-role", true); err != nil {
		t.Fatal(err)
	}
	if err = accountService.UpdateStatus(ctx, adminSession.User.ID, memberSession.User.ID, "DISABLED", "req-disable"); err != nil {
		t.Fatal(err)
	}
	if err = accountService.UpdateStatus(ctx, adminSession.User.ID, memberSession.User.ID, "ACTIVE", "req-enable"); err != nil {
		t.Fatal(err)
	}
	if err = accountService.RequestPasswordReset(ctx, "space-member@example.com"); err != nil {
		t.Fatal(err)
	}
	if sender.code == "" {
		t.Fatal("password reset code was not delivered")
	}
	if err = accountService.ConfirmPasswordReset(ctx, sender.email, sender.code, "new-secure-password"); err != nil {
		t.Fatal(err)
	}
	if _, err = authService.Login(ctx, "space-member", "new-secure-password"); err != nil {
		t.Fatalf("login after reset: %v", err)
	}
	namespaceService := ns.NewService(ns.NewRepository(pool))
	space, err := namespaceService.Create(ctx, adminSession.User.ID, "team-space", "Team Space", "Integration namespace", "req-create")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = namespaceService.AddMember(ctx, adminSession.User.ID, space.Slug, ns.MemberInput{UserID: memberSession.User.ID, Role: "MEMBER"}, "req-add", nil); err != nil {
		t.Fatal(err)
	}
	if err = namespaceService.TransferOwnership(ctx, adminSession.User.ID, space.Slug, memberSession.User.ID, "req-transfer"); err != nil {
		t.Fatal(err)
	}
	var ownerCount int
	if err = pool.QueryRow(ctx, "SELECT count(*) FROM namespace_member WHERE namespace_id=$1 AND role='OWNER'", space.ID).Scan(&ownerCount); err != nil || ownerCount != 1 {
		t.Fatalf("owner count=%d error=%v", ownerCount, err)
	}
	if _, err = namespaceService.ChangeStatus(ctx, adminSession.User.ID, space.Slug, "freeze", "req-freeze", nil); err != nil {
		t.Fatal(err)
	}
	if _, err = namespaceService.ChangeStatus(ctx, adminSession.User.ID, space.Slug, "unfreeze", "req-unfreeze", nil); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO user_account(id,username,display_name,status) VALUES('usr_merge_primary','merge-primary','Merge Primary','ACTIVE')`); err != nil {
		t.Fatal(err)
	}
	merge, err := accountService.InitiateMerge(ctx, "usr_merge_primary", "space-member")
	if err != nil {
		t.Fatal(err)
	}
	if err = accountService.VerifyMerge(ctx, "usr_merge_primary", merge.MergeRequestID, merge.VerificationToken); err != nil {
		t.Fatal(err)
	}
	if err = accountService.ConfirmMerge(ctx, "usr_merge_primary", merge.MergeRequestID); err != nil {
		t.Fatal(err)
	}
	var status, mergedTo string
	if err = pool.QueryRow(ctx, "SELECT status,merged_to_user_id FROM user_account WHERE id=$1", memberSession.User.ID).Scan(&status, &mergedTo); err != nil || status != "MERGED" || mergedTo != "usr_merge_primary" {
		t.Fatalf("merged status=%s target=%s error=%v", status, mergedTo, err)
	}
	var auditCount int
	if err = pool.QueryRow(ctx, "SELECT count(*) FROM audit_log WHERE actor_user_id=$1", adminSession.User.ID).Scan(&auditCount); err != nil || auditCount < 5 {
		t.Fatalf("audit count=%d error=%v", auditCount, err)
	}
}
