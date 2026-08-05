package migrations

import (
	"reflect"
	"testing"
)

func TestPendingMigrationNamesIsIdempotent(t *testing.T) {
	names := []string{"001_identity_namespace.sql", "002_skill_governance.sql", "003_social_notification.sql", "004_api_token_constraints.sql"}
	applied := map[string]struct{}{"001_identity_namespace.sql": {}}
	want := []string{"002_skill_governance.sql", "003_social_notification.sql", "004_api_token_constraints.sql"}
	if got := pendingMigrationNames(names, applied); !reflect.DeepEqual(got, want) {
		t.Fatalf("pendingMigrationNames() = %#v, want %#v", got, want)
	}
	for _, name := range names {
		applied[name] = struct{}{}
	}
	if got := pendingMigrationNames(names, applied); len(got) != 0 {
		t.Fatalf("pendingMigrationNames() = %#v, want empty", got)
	}
}

func TestSplitStatements(t *testing.T) {
	got := splitStatements("CREATE TABLE a(id BIGINT);\nINSERT INTO a VALUES (1);\n")
	if len(got) != 2 {
		t.Fatalf("splitStatements() = %#v", got)
	}
}
