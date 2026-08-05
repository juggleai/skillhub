// Package access 提供平台角色与命名空间角色授权能力。
package access

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// RoleSuperAdmin 表示平台超级管理员。
	RoleSuperAdmin = "SUPER_ADMIN"
	// NamespaceMember 表示命名空间普通成员。
	NamespaceMember = "MEMBER"
	// NamespaceAdmin 表示命名空间管理员。
	NamespaceAdmin = "ADMIN"
	// NamespaceOwner 表示命名空间所有者。
	NamespaceOwner = "OWNER"
)

// ErrForbidden 表示调用方不具备目标操作所需角色。
var ErrForbidden = errors.New("权限不足")

// Principal 描述授权所需的当前用户身份。
type Principal struct {
	UserID        string
	PlatformRoles []string
}

// Authorizer 根据平台角色和命名空间成员关系执行授权。
type Authorizer struct {
	pool *pgxpool.Pool
}

// NewAuthorizer 创建角色授权器。
func NewAuthorizer(pool *pgxpool.Pool) *Authorizer {
	return &Authorizer{pool: pool}
}

// RequirePlatformRole 要求用户至少拥有一个指定平台角色；超级管理员始终放行。
func (a *Authorizer) RequirePlatformRole(principal Principal, roles ...string) error {
	if slices.Contains(principal.PlatformRoles, RoleSuperAdmin) {
		return nil
	}
	for _, role := range roles {
		if slices.Contains(principal.PlatformRoles, role) {
			return nil
		}
	}
	return ErrForbidden
}

// RequireNamespaceRole 要求用户在命名空间中至少达到指定角色等级；超级管理员始终放行。
func (a *Authorizer) RequireNamespaceRole(ctx context.Context, principal Principal, namespaceID int64, requiredRole string) error {
	if slices.Contains(principal.PlatformRoles, RoleSuperAdmin) {
		return nil
	}
	var actualRole string
	err := a.pool.QueryRow(ctx, `
		SELECT role FROM namespace_member WHERE namespace_id = $1 AND user_id = $2`, namespaceID, principal.UserID).Scan(&actualRole)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrForbidden
	}
	if err != nil {
		return fmt.Errorf("查询命名空间角色: %w", err)
	}
	// TIPS: 使用明确的等级表集中表达 OWNER > ADMIN > MEMBER，避免业务处理器重复判断。
	rank := map[string]int{NamespaceMember: 1, NamespaceAdmin: 2, NamespaceOwner: 3}
	if rank[actualRole] < rank[requiredRole] || rank[requiredRole] == 0 {
		return ErrForbidden
	}
	return nil
}
