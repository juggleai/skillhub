package access

import (
	"errors"
	"testing"
)

func TestRequirePlatformRole(t *testing.T) {
	authorizer := &Authorizer{}
	if err := authorizer.RequirePlatformRole(Principal{PlatformRoles: []string{"USER_ADMIN"}}, "USER_ADMIN"); err != nil {
		t.Fatalf("RequirePlatformRole() error = %v", err)
	}
	if err := authorizer.RequirePlatformRole(Principal{PlatformRoles: []string{RoleSuperAdmin}}, "SKILL_ADMIN"); err != nil {
		t.Fatalf("super admin RequirePlatformRole() error = %v", err)
	}
	if err := authorizer.RequirePlatformRole(Principal{PlatformRoles: []string{"USER"}}, "USER_ADMIN"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("RequirePlatformRole() error = %v, want ErrForbidden", err)
	}
}
