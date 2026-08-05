package namespace

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

const namespaceColumns = `n.id,n.slug,n.display_name,n.status,COALESCE(n.description,''),n.type,COALESCE(n.avatar_url,''),COALESCE(n.created_by,''),n.created_at::text,n.updated_at::text`

func scanNamespace(row pgx.Row) (Namespace, error) {
	var n Namespace
	err := row.Scan(&n.ID, &n.Slug, &n.DisplayName, &n.Status, &n.Description, &n.Type, &n.AvatarURL, &n.CreatedBy, &n.CreatedAt, &n.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Namespace{}, ErrNotFound
	}
	return n, err
}

func (r *Repository) list(ctx context.Context, page, size int) ([]Namespace, int64, error) {
	var total int64
	if err := r.pool.QueryRow(ctx, "SELECT count(*) FROM namespace WHERE status<>'ARCHIVED'").Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.pool.Query(ctx, "SELECT "+namespaceColumns+" FROM namespace n WHERE n.status<>'ARCHIVED' ORDER BY n.type,n.slug LIMIT $1 OFFSET $2", size, page*size)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := make([]Namespace, 0)
	for rows.Next() {
		value, err := scanNamespace(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, value)
	}
	return items, total, rows.Err()
}

func (r *Repository) get(ctx context.Context, slug string) (Namespace, error) {
	return scanNamespace(r.pool.QueryRow(ctx, "SELECT "+namespaceColumns+" FROM namespace n WHERE n.slug=$1", slug))
}

func (r *Repository) listMine(ctx context.Context, userID string) ([]ManagedNamespace, error) {
	rows, err := r.pool.Query(ctx, "SELECT "+namespaceColumns+",m.role FROM namespace n JOIN namespace_member m ON m.namespace_id=n.id WHERE m.user_id=$1 ORDER BY n.type,n.slug", userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ManagedNamespace, 0)
	for rows.Next() {
		var value ManagedNamespace
		if err := rows.Scan(&value.ID, &value.Slug, &value.DisplayName, &value.Status, &value.Description, &value.Type, &value.AvatarURL, &value.CreatedBy, &value.CreatedAt, &value.UpdatedAt, &value.CurrentUserRole); err != nil {
			return nil, err
		}
		value.Immutable = value.Type == "GLOBAL"
		value.CanFreeze = !value.Immutable && value.Status == "ACTIVE" && manageRole(value.CurrentUserRole)
		value.CanUnfreeze = !value.Immutable && value.Status == "FROZEN" && manageRole(value.CurrentUserRole)
		value.CanArchive = !value.Immutable && value.Status != "ARCHIVED" && manageRole(value.CurrentUserRole)
		value.CanRestore = !value.Immutable && value.Status == "ARCHIVED" && manageRole(value.CurrentUserRole)
		value.CanDelete = value.CanRestore
		items = append(items, value)
	}
	return items, rows.Err()
}

func (r *Repository) create(ctx context.Context, userID, slug, name, description, requestID string) (Namespace, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Namespace{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	value, err := scanNamespace(tx.QueryRow(ctx, "INSERT INTO namespace(slug,display_name,type,description,created_by) VALUES($1,$2,'TEAM',$3,$4) RETURNING "+strings.ReplaceAll(namespaceColumns, "n.", ""), slug, name, description, userID))
	if err != nil {
		return Namespace{}, ErrConflict
	}
	if _, err = tx.Exec(ctx, "INSERT INTO namespace_member(namespace_id,user_id,role) VALUES($1,$2,'OWNER')", value.ID, userID); err != nil {
		return Namespace{}, err
	}
	if err = audit(ctx, tx, userID, "NAMESPACE_CREATED", value.ID, requestID); err != nil {
		return Namespace{}, err
	}
	return value, tx.Commit(ctx)
}

func (r *Repository) role(ctx context.Context, queryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, slug, userID string) (int64, string, string, error) {
	var id int64
	var role, typ string
	err := queryer.QueryRow(ctx, `SELECT n.id,COALESCE(m.role,''),n.type FROM namespace n LEFT JOIN namespace_member m ON m.namespace_id=n.id AND m.user_id=$2 WHERE n.slug=$1`, slug, userID).Scan(&id, &role, &typ)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, "", "", ErrNotFound
	}
	return id, role, typ, err
}

func allowed(role string, platformRoles []string) bool {
	return manageRole(role) || slices.Contains(platformRoles, "SUPER_ADMIN")
}
func manageRole(role string) bool { return role == "OWNER" || role == "ADMIN" }

func (r *Repository) update(ctx context.Context, userID, slug, name, description, requestID string, roles []string) (Namespace, error) {
	id, role, typ, err := r.role(ctx, r.pool, slug, userID)
	if err != nil {
		return Namespace{}, err
	}
	if typ == "GLOBAL" || !allowed(role, roles) {
		return Namespace{}, ErrForbidden
	}
	command, err := r.pool.Exec(ctx, `UPDATE namespace SET display_name=CASE WHEN $2='' THEN display_name ELSE $2 END,description=$3,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, id, name, description)
	if err != nil || command.RowsAffected() != 1 {
		return Namespace{}, err
	}
	return r.get(ctx, slug)
}

func (r *Repository) changeStatus(ctx context.Context, userID, slug, action, requestID string, roles []string) (Namespace, error) {
	id, role, typ, err := r.role(ctx, r.pool, slug, userID)
	if err != nil {
		return Namespace{}, err
	}
	if typ == "GLOBAL" || !allowed(role, roles) {
		return Namespace{}, ErrForbidden
	}
	transitions := map[string][2]string{"freeze": {"ACTIVE", "FROZEN"}, "unfreeze": {"FROZEN", "ACTIVE"}, "archive": {"ACTIVE", "ARCHIVED"}, "restore": {"ARCHIVED", "ACTIVE"}}
	transition, ok := transitions[action]
	if !ok {
		return Namespace{}, ErrInvalidInput
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Namespace{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	command, err := tx.Exec(ctx, "UPDATE namespace SET status=$3,updated_at=CURRENT_TIMESTAMP WHERE id=$1 AND status=$2", id, transition[0], transition[1])
	if err != nil {
		return Namespace{}, err
	}
	if command.RowsAffected() != 1 {
		return Namespace{}, ErrConflict
	}
	if err = audit(ctx, tx, userID, "NAMESPACE_"+strings.ToUpper(action), id, requestID); err != nil {
		return Namespace{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Namespace{}, err
	}
	return r.get(ctx, slug)
}

func (r *Repository) delete(ctx context.Context, userID, slug, requestID string, roles []string) error {
	id, role, typ, err := r.role(ctx, r.pool, slug, userID)
	if err != nil {
		return err
	}
	if typ == "GLOBAL" || !(role == "OWNER" || slices.Contains(roles, "SUPER_ADMIN")) {
		return ErrForbidden
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	command, err := tx.Exec(ctx, `DELETE FROM namespace n WHERE n.id=$1 AND n.status='ARCHIVED' AND NOT EXISTS(SELECT 1 FROM skill s WHERE s.namespace_id=n.id)`, id)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return ErrConflict
	}
	if err = audit(ctx, tx, userID, "NAMESPACE_DELETED", id, requestID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *Repository) listMembers(ctx context.Context, userID, slug string, page, size int, roles []string) ([]Member, int64, error) {
	id, role, _, err := r.role(ctx, r.pool, slug, userID)
	if err != nil {
		return nil, 0, err
	}
	if !allowed(role, roles) {
		return nil, 0, ErrForbidden
	}
	var total int64
	if err = r.pool.QueryRow(ctx, "SELECT count(*) FROM namespace_member WHERE namespace_id=$1", id).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.pool.Query(ctx, `SELECT m.id,m.user_id,u.display_name,COALESCE(u.email,''),m.role,m.created_at::text FROM namespace_member m JOIN user_account u ON u.id=m.user_id WHERE m.namespace_id=$1 ORDER BY CASE m.role WHEN 'OWNER' THEN 1 WHEN 'ADMIN' THEN 2 ELSE 3 END,u.display_name LIMIT $2 OFFSET $3`, id, size, page*size)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := make([]Member, 0)
	for rows.Next() {
		var value Member
		if err = rows.Scan(&value.ID, &value.UserID, &value.DisplayName, &value.Email, &value.Role, &value.CreatedAt); err != nil {
			return nil, 0, err
		}
		items = append(items, value)
	}
	return items, total, rows.Err()
}

func (r *Repository) searchCandidates(ctx context.Context, userID, slug, search string, size int, roles []string) ([]Candidate, error) {
	id, role, _, err := r.role(ctx, r.pool, slug, userID)
	if err != nil {
		return nil, err
	}
	if !allowed(role, roles) {
		return nil, ErrForbidden
	}
	pattern := "%" + strings.ToLower(search) + "%"
	rows, err := r.pool.Query(ctx, `SELECT u.id,u.display_name,COALESCE(u.email,''),u.status FROM user_account u WHERE u.status='ACTIVE' AND (lower(u.display_name) LIKE $2 OR lower(u.username) LIKE $2 OR lower(COALESCE(u.email,'')) LIKE $2) AND NOT EXISTS(SELECT 1 FROM namespace_member m WHERE m.namespace_id=$1 AND m.user_id=u.id) ORDER BY u.display_name LIMIT $3`, id, pattern, size)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Candidate, 0)
	for rows.Next() {
		var value Candidate
		if err = rows.Scan(&value.UserID, &value.DisplayName, &value.Email, &value.Status); err != nil {
			return nil, err
		}
		items = append(items, value)
	}
	return items, rows.Err()
}

func (r *Repository) addMember(ctx context.Context, actorID, slug string, input MemberInput, requestID string, roles []string) (Member, error) {
	id, role, typ, err := r.role(ctx, r.pool, slug, actorID)
	if err != nil {
		return Member{}, err
	}
	if typ == "GLOBAL" || !allowed(role, roles) {
		return Member{}, ErrForbidden
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Member{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var value Member
	err = tx.QueryRow(ctx, `INSERT INTO namespace_member(namespace_id,user_id,role) SELECT $1,u.id,$3 FROM user_account u WHERE u.id=$2 AND u.status='ACTIVE' RETURNING id,user_id,role,created_at::text`, id, input.UserID, input.Role).Scan(&value.ID, &value.UserID, &value.Role, &value.CreatedAt)
	if err != nil {
		return Member{}, ErrConflict
	}
	if err = tx.QueryRow(ctx, "SELECT display_name,COALESCE(email,'') FROM user_account WHERE id=$1", input.UserID).Scan(&value.DisplayName, &value.Email); err != nil {
		return Member{}, err
	}
	if err = audit(ctx, tx, actorID, "NAMESPACE_MEMBER_ADDED", id, requestID); err != nil {
		return Member{}, err
	}
	return value, tx.Commit(ctx)
}

func (r *Repository) updateMemberRole(ctx context.Context, actorID, slug, userID, role, requestID string, roles []string) (Member, error) {
	id, actorRole, typ, err := r.role(ctx, r.pool, slug, actorID)
	if err != nil {
		return Member{}, err
	}
	if typ == "GLOBAL" || !allowed(actorRole, roles) {
		return Member{}, ErrForbidden
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Member{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var value Member
	err = tx.QueryRow(ctx, `UPDATE namespace_member m SET role=$3,updated_at=CURRENT_TIMESTAMP FROM user_account u WHERE m.namespace_id=$1 AND m.user_id=$2 AND m.role<>'OWNER' AND u.id=m.user_id RETURNING m.id,m.user_id,u.display_name,COALESCE(u.email,''),m.role,m.created_at::text`, id, userID, role).Scan(&value.ID, &value.UserID, &value.DisplayName, &value.Email, &value.Role, &value.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Member{}, ErrForbidden
	}
	if err != nil {
		return Member{}, err
	}
	if err = audit(ctx, tx, actorID, "NAMESPACE_MEMBER_ROLE_UPDATED", id, requestID); err != nil {
		return Member{}, err
	}
	return value, tx.Commit(ctx)
}

func (r *Repository) removeMember(ctx context.Context, actorID, slug, userID, requestID string, roles []string) error {
	id, actorRole, typ, err := r.role(ctx, r.pool, slug, actorID)
	if err != nil {
		return err
	}
	if typ == "GLOBAL" || !allowed(actorRole, roles) {
		return ErrForbidden
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	command, err := tx.Exec(ctx, `DELETE FROM namespace_member WHERE namespace_id=$1 AND user_id=$2 AND role<>'OWNER'`, id, userID)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return ErrForbidden
	}
	if err = audit(ctx, tx, actorID, "NAMESPACE_MEMBER_REMOVED", id, requestID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *Repository) transferOwnership(ctx context.Context, ownerID, slug, newOwnerID, requestID string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var id int64
	var typ string
	err = tx.QueryRow(ctx, `SELECT n.id,n.type FROM namespace n JOIN namespace_member m ON m.namespace_id=n.id WHERE n.slug=$1 AND m.user_id=$2 AND m.role='OWNER' FOR UPDATE OF n`, slug, ownerID).Scan(&id, &typ)
	if errors.Is(err, pgx.ErrNoRows) || typ == "GLOBAL" {
		return ErrForbidden
	}
	if err != nil {
		return err
	}
	var targetRole string
	if err = tx.QueryRow(ctx, `SELECT role FROM namespace_member WHERE namespace_id=$1 AND user_id=$2 FOR UPDATE`, id, newOwnerID).Scan(&targetRole); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	// TIPS: 先将原 OWNER 降级再提升新 OWNER，使部分唯一索引在整个事务中始终成立。
	if _, err = tx.Exec(ctx, `UPDATE namespace_member SET role='ADMIN',updated_at=CURRENT_TIMESTAMP WHERE namespace_id=$1 AND user_id=$2`, id, ownerID); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE namespace_member SET role='OWNER',updated_at=CURRENT_TIMESTAMP WHERE namespace_id=$1 AND user_id=$2`, id, newOwnerID); err != nil {
		return err
	}
	if err = audit(ctx, tx, ownerID, "NAMESPACE_OWNERSHIP_TRANSFERRED", id, requestID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func audit(ctx context.Context, tx pgx.Tx, actor, action string, targetID int64, requestID string) error {
	_, err := tx.Exec(ctx, `INSERT INTO audit_log(actor_user_id,action,target_type,target_id,request_id) VALUES($1,$2,'NAMESPACE',$3,$4)`, actor, action, fmt.Sprint(targetID), requestID)
	return err
}
