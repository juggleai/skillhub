package migrations

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestRunAgainstPostgreSQL(t *testing.T) {
	databaseURL := os.Getenv("SKILLHUB_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SKILLHUB_TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("pgxpool.New() error = %v", err)
	}
	defer pool.Close()

	if err := Run(ctx, pool); err != nil {
		t.Fatalf("first Run() error = %v", err)
	}
	if err := Run(ctx, pool); err != nil {
		t.Fatalf("second Run() error = %v", err)
	}

	// TIPS: 期望值从内嵌迁移文件推导而非硬编码，新增迁移不会误伤该用例；
	// 断言的是"全部迁移都被应用且重复 Run 不重复记录"。
	entries, err := files.ReadDir(".")
	if err != nil {
		t.Fatalf("read embedded migrations: %v", err)
	}
	expected := 0
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".sql") {
			expected++
		}
	}
	var migrationCount int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM schema_migration").Scan(&migrationCount); err != nil {
		t.Fatalf("query migration count: %v", err)
	}
	if migrationCount != expected {
		t.Fatalf("migration count = %d, want %d", migrationCount, expected)
	}

	var scannerTable *string
	if err := pool.QueryRow(ctx, "SELECT to_regclass('public.security_audit')::text").Scan(&scannerTable); err != nil {
		t.Fatalf("query scanner table: %v", err)
	}
	if scannerTable != nil {
		t.Fatalf("security_audit table exists: %s", *scannerTable)
	}

	rows, err := pool.Query(ctx, `
		SELECT pg_get_constraintdef(oid)
		FROM pg_constraint
		WHERE conrelid = 'skill_version'::regclass AND contype = 'c'`)
	if err != nil {
		t.Fatalf("query skill version constraints: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var definition string
		if err := rows.Scan(&definition); err != nil {
			t.Fatalf("scan constraint: %v", err)
		}
		if strings.Contains(definition, "SCANNING") || strings.Contains(definition, "SCAN_FAILED") {
			t.Fatalf("scanner status remains in constraint: %s", definition)
		}
	}
}
