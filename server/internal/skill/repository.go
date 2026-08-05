package skill

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

func (r *Repository) search(ctx context.Context, userID, query, namespaceSlug, label, sortBy string, page, size int) (Page, error) {
	pattern := "%" + strings.ToLower(strings.TrimSpace(query)) + "%"
	where := `s.status='ACTIVE' AND s.hidden=FALSE AND s.latest_version_id IS NOT NULL AND (s.visibility='PUBLIC' OR ($1<>'' AND (s.owner_id=$1 OR (s.visibility='NAMESPACE_ONLY' AND EXISTS(SELECT 1 FROM namespace_member mx WHERE mx.namespace_id=s.namespace_id AND mx.user_id=$1)) OR (s.visibility='PRIVATE' AND EXISTS(SELECT 1 FROM namespace_member ma WHERE ma.namespace_id=s.namespace_id AND ma.user_id=$1 AND ma.role IN ('OWNER','ADMIN')))))) AND ($2='' OR lower(s.display_name) LIKE $5 OR lower(s.summary) LIKE $5 OR lower(s.slug) LIKE $5) AND ($3='' OR n.slug=$3) AND ($4='' OR EXISTS(SELECT 1 FROM skill_label sl JOIN label_definition ld ON ld.id=sl.label_id WHERE sl.skill_id=s.id AND ld.slug=$4))`
	var total int64
	if err := r.pool.QueryRow(ctx, "SELECT count(*) FROM skill s JOIN namespace n ON n.id=s.namespace_id WHERE "+where, userID, query, namespaceSlug, label, pattern).Scan(&total); err != nil {
		return Page{}, err
	}
	order := "s.updated_at DESC"
	if sortBy == "downloads" {
		order = "s.download_count DESC,s.updated_at DESC"
	} else if sortBy == "rating" {
		order = "s.rating_avg DESC,s.updated_at DESC"
	} else if sortBy == "name" {
		order = "s.display_name"
	}
	rows, err := r.pool.Query(ctx, `SELECT s.id,s.slug,s.display_name,s.summary,s.visibility,s.status,s.download_count,s.star_count,s.rating_avg::float8,s.rating_count,n.slug,s.updated_at::text,v.id,v.version,v.status FROM skill s JOIN namespace n ON n.id=s.namespace_id JOIN skill_version v ON v.id=s.latest_version_id WHERE `+where+` ORDER BY `+order+` LIMIT $6 OFFSET $7`, userID, query, namespaceSlug, label, pattern, size, page*size)
	if err != nil {
		return Page{}, err
	}
	defer rows.Close()
	items := make([]Summary, 0)
	for rows.Next() {
		var item Summary
		var latest LifecycleVersion
		if err = rows.Scan(&item.ID, &item.Slug, &item.DisplayName, &item.Description, &item.Visibility, &item.Status, &item.DownloadCount, &item.StarCount, &item.RatingAvg, &item.RatingCount, &item.Namespace, &item.UpdatedAt, &latest.ID, &latest.Version, &latest.Status); err != nil {
			return Page{}, err
		}
		item.HeadlineVersion = &latest
		if latest.Status == "PUBLISHED" {
			item.PublishedVersion = &latest
		}
		item.CanSubmitPromotion = item.Namespace != "global" && latest.Status == "PUBLISHED"
		item.ResolutionMode = "latest"
		items = append(items, item)
	}
	return Page{Items: items, Total: total, Page: page, Size: size}, rows.Err()
}

func (r *Repository) detail(ctx context.Context, userID, namespaceSlug, slug string, roles []string) (Detail, error) {
	var value Detail
	var memberRole string
	var versionID *int64
	var versionName, versionStatus *string
	err := r.pool.QueryRow(ctx, `SELECT s.id,s.slug,s.display_name,s.summary,s.visibility,s.status,s.download_count,s.star_count,s.rating_avg::float8,s.rating_count,n.slug,s.updated_at::text,s.owner_id,u.display_name,s.hidden,COALESCE(m.role,''),v.id,v.version,v.status FROM skill s JOIN namespace n ON n.id=s.namespace_id JOIN user_account u ON u.id=s.owner_id LEFT JOIN namespace_member m ON m.namespace_id=n.id AND m.user_id=$3 LEFT JOIN skill_version v ON v.id=s.latest_version_id WHERE n.slug=$1 AND s.slug=$2`, namespaceSlug, slug, userID).Scan(&value.ID, &value.Slug, &value.DisplayName, &value.Description, &value.Visibility, &value.Status, &value.DownloadCount, &value.StarCount, &value.RatingAvg, &value.RatingCount, &value.Namespace, &value.UpdatedAt, &value.OwnerID, &value.OwnerDisplayName, &value.Hidden, &memberRole, &versionID, &versionName, &versionStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return Detail{}, ErrNotFound
	}
	if err != nil {
		return Detail{}, err
	}
	manage := hasManagement(value.OwnerID, userID, memberRole, roles)
	visible := !value.Hidden && value.Status == "ACTIVE" && versionID != nil && (value.Visibility == "PUBLIC" || value.Visibility == "NAMESPACE_ONLY" && memberRole != "" || value.Visibility == "PRIVATE" && manage)
	if !visible && !manage {
		return Detail{}, ErrForbidden
	}
	if versionID != nil {
		latest := LifecycleVersion{ID: *versionID, Version: *versionName, Status: *versionStatus}
		value.HeadlineVersion = &latest
		if latest.Status == "PUBLISHED" {
			value.PublishedVersion = &latest
		} else if manage {
			value.OwnerPreviewVersion = &latest
		}
	}
	value.CanManageLifecycle = manage
	value.CanSubmitPromotion = value.Namespace != "global" && value.PublishedVersion != nil
	value.CanInteract = userID != "" && value.PublishedVersion != nil
	value.CanReport = value.CanInteract && value.OwnerID != userID
	value.ResolutionMode = "latest"
	return value, nil
}

func (r *Repository) versions(ctx context.Context, userID, namespaceSlug, slug string, roles []string) ([]Version, error) {
	detail, err := r.detail(ctx, userID, namespaceSlug, slug, roles)
	if err != nil {
		return nil, err
	}
	manage := detail.CanManageLifecycle
	rows, err := r.pool.Query(ctx, `SELECT id,version,status,changelog,file_count,total_size,published_at::text,download_ready,parsed_metadata_json::text,manifest_json::text,bundle_sha256 FROM skill_version WHERE skill_id=$1 AND ($2 OR status='PUBLISHED' OR ($3='PRIVATE' AND status='UPLOADED')) ORDER BY version_sort DESC,created_at DESC`, detail.ID, manage, detail.Visibility)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Version, 0)
	for rows.Next() {
		value, err := scanVersion(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, value)
	}
	return items, rows.Err()
}

func scanVersion(row pgx.Row) (Version, error) {
	var value Version
	var publishedAt *string
	var bundleHash *string
	err := row.Scan(&value.ID, &value.Version, &value.Status, &value.Changelog, &value.FileCount, &value.TotalSize, &publishedAt, &value.DownloadAvailable, &value.ParsedMetadataJSON, &value.ManifestJSON, &bundleHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return Version{}, ErrNotFound
	}
	if publishedAt != nil {
		value.PublishedAt = *publishedAt
	}
	if bundleHash != nil {
		value.BundleSHA256 = *bundleHash
	}
	return value, err
}

func (r *Repository) version(ctx context.Context, userID, namespaceSlug, slug, selector string, roles []string) (Version, error) {
	return r.resolveVersion(ctx, userID, namespaceSlug, slug, selector, "", roles)
}

func (r *Repository) resolveVersion(ctx context.Context, userID, namespaceSlug, slug, selector, tag string, roles []string) (Version, error) {
	detail, err := r.detail(ctx, userID, namespaceSlug, slug, roles)
	if err != nil {
		return Version{}, err
	}
	manage := detail.CanManageLifecycle
	query := `SELECT v.id,v.version,v.status,v.changelog,v.file_count,v.total_size,v.published_at::text,v.download_ready,v.parsed_metadata_json::text,v.manifest_json::text,v.bundle_sha256 FROM skill_version v WHERE v.skill_id=$1`
	args := []any{detail.ID}
	if tag != "" {
		query += ` AND v.id=(SELECT target_version_id FROM skill_tag WHERE skill_id=$1 AND tag_name=$2)`
		args = append(args, tag)
	} else if selector != "" && selector != "latest" {
		query += ` AND (v.version=$2 OR v.bundle_sha256=$2)`
		args = append(args, selector)
	} else {
		query += ` AND v.id=(SELECT latest_version_id FROM skill WHERE id=$1)`
	}
	value, err := scanVersion(r.pool.QueryRow(ctx, query, args...))
	if err != nil {
		return Version{}, err
	}
	if value.Status == "YANKED" {
		return Version{}, ErrForbidden
	}
	if value.Status != "PUBLISHED" && !manage && !(detail.Visibility == "PRIVATE" && value.Status == "UPLOADED") {
		return Version{}, ErrForbidden
	}
	return value, nil
}

func (r *Repository) files(ctx context.Context, versionID int64) ([]File, error) {
	rows, err := r.pool.Query(ctx, `SELECT id,file_path,size_bytes,content_type,sha256,storage_key FROM skill_file WHERE skill_version_id=$1 ORDER BY file_path`, versionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]File, 0)
	for rows.Next() {
		var value File
		if err = rows.Scan(&value.ID, &value.FilePath, &value.FileSize, &value.ContentType, &value.SHA256, &value.StorageKey); err != nil {
			return nil, err
		}
		items = append(items, value)
	}
	return items, rows.Err()
}
func (r *Repository) file(ctx context.Context, versionID int64, filePath string) (File, error) {
	var value File
	err := r.pool.QueryRow(ctx, `SELECT id,file_path,size_bytes,content_type,sha256,storage_key FROM skill_file WHERE skill_version_id=$1 AND file_path=$2`, versionID, filePath).Scan(&value.ID, &value.FilePath, &value.FileSize, &value.ContentType, &value.SHA256, &value.StorageKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return File{}, ErrNotFound
	}
	return value, err
}

func (r *Repository) managedSkill(ctx context.Context, queryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, userID, namespaceSlug, slug string, roles []string) (int64, string, error) {
	var id int64
	var ownerID, memberRole string
	err := queryer.QueryRow(ctx, `SELECT s.id,s.owner_id,COALESCE(m.role,'') FROM skill s JOIN namespace n ON n.id=s.namespace_id LEFT JOIN namespace_member m ON m.namespace_id=n.id AND m.user_id=$3 WHERE n.slug=$1 AND s.slug=$2`, namespaceSlug, slug, userID).Scan(&id, &ownerID, &memberRole)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, "", ErrNotFound
	}
	if err != nil {
		return 0, "", err
	}
	if !hasManagement(ownerID, userID, memberRole, roles) {
		return 0, "", ErrForbidden
	}
	return id, ownerID, nil
}
func (r *Repository) changeSkillStatus(ctx context.Context, userID, namespaceSlug, slug, status string, roles []string) error {
	id, _, err := r.managedSkill(ctx, r.pool, userID, namespaceSlug, slug, roles)
	if err != nil {
		return err
	}
	command, err := r.pool.Exec(ctx, `UPDATE skill SET status=$2,updated_at=CURRENT_TIMESTAMP WHERE id=$1 AND status<>$2`, id, status)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return ErrConflict
	}
	return nil
}
func (r *Repository) deleteSkill(ctx context.Context, userID, namespaceSlug, slug string, roles []string) error {
	id, _, err := r.managedSkill(ctx, r.pool, userID, namespaceSlug, slug, roles)
	if err != nil {
		return err
	}
	command, err := r.pool.Exec(ctx, `DELETE FROM skill s WHERE id=$1 AND status='ARCHIVED' AND NOT EXISTS(SELECT 1 FROM skill_version v WHERE v.skill_id=s.id AND v.status='PUBLISHED')`, id)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return ErrConflict
	}
	return nil
}
func (r *Repository) deleteVersion(ctx context.Context, userID, namespaceSlug, slug, version string, roles []string) ([]string, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	skillID, _, err := r.managedSkill(ctx, tx, userID, namespaceSlug, slug, roles)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT storage_key FROM skill_file WHERE skill_version_id=(SELECT id FROM skill_version WHERE skill_id=$1 AND version=$2 AND status IN ('DRAFT','UPLOADED','REJECTED')) UNION ALL SELECT bundle_key FROM skill_version WHERE skill_id=$1 AND version=$2 AND status IN ('DRAFT','UPLOADED','REJECTED') AND bundle_key IS NOT NULL`, skillID, version)
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0)
	for rows.Next() {
		var key string
		if err = rows.Scan(&key); err != nil {
			rows.Close()
			return nil, err
		}
		keys = append(keys, key)
	}
	rows.Close()
	command, err := tx.Exec(ctx, `DELETE FROM skill_version v WHERE v.skill_id=$1 AND v.version=$2 AND v.status IN ('DRAFT','UPLOADED','REJECTED') AND v.id<>(SELECT COALESCE(latest_version_id,0) FROM skill WHERE id=$1)`, skillID, version)
	if err != nil {
		return nil, err
	}
	if command.RowsAffected() != 1 {
		return nil, ErrConflict
	}
	return keys, tx.Commit(ctx)
}
func (r *Repository) withdrawReview(ctx context.Context, userID, namespaceSlug, slug, version string) error {
	command, err := r.pool.Exec(ctx, `WITH target AS (UPDATE skill_version v SET status='UPLOADED',updated_at=CURRENT_TIMESTAMP FROM skill s JOIN namespace n ON n.id=s.namespace_id WHERE v.skill_id=s.id AND n.slug=$1 AND s.slug=$2 AND s.owner_id=$3 AND v.version=$4 AND v.status='PENDING_REVIEW' RETURNING v.id) UPDATE review_task SET status='WITHDRAWN' WHERE skill_version_id=(SELECT id FROM target) AND status='PENDING'`, namespaceSlug, slug, userID, version)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return ErrConflict
	}
	return nil
}
func (r *Repository) submitReview(ctx context.Context, userID, namespaceSlug, slug, version, visibility string) error {
	visibility = strings.ToUpper(visibility)
	if visibility != "PUBLIC" && visibility != "NAMESPACE_ONLY" {
		return ErrInvalidPackage
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var versionID, namespaceID int64
	err = tx.QueryRow(ctx, `UPDATE skill_version v SET status='PENDING_REVIEW',requested_visibility=$5,updated_at=CURRENT_TIMESTAMP FROM skill s JOIN namespace n ON n.id=s.namespace_id WHERE v.skill_id=s.id AND n.slug=$1 AND s.slug=$2 AND s.owner_id=$3 AND v.version=$4 AND v.status='UPLOADED' RETURNING v.id,n.id`, namespaceSlug, slug, userID, version, visibility).Scan(&versionID, &namespaceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO review_task(skill_version_id,namespace_id,submitted_by) VALUES($1,$2,$3)`, versionID, namespaceID, userID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *Repository) confirmPublish(ctx context.Context, userID, namespaceSlug, slug, version string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var skillID, versionID int64
	err = tx.QueryRow(ctx, `UPDATE skill_version v SET status='PUBLISHED',published_by=$3,published_at=CURRENT_TIMESTAMP,updated_at=CURRENT_TIMESTAMP FROM skill s JOIN namespace n ON n.id=s.namespace_id WHERE v.skill_id=s.id AND n.slug=$1 AND s.slug=$2 AND s.owner_id=$3 AND s.visibility='PRIVATE' AND v.version=$4 AND v.status='UPLOADED' RETURNING s.id,v.id`, namespaceSlug, slug, userID, version).Scan(&skillID, &versionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE skill SET latest_version_id=$2,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, skillID, versionID); err != nil {
		return err
	}
	if err = rebuildSearchDocument(ctx, tx, skillID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *Repository) rerelease(ctx context.Context, userID, namespaceSlug, slug, sourceVersion, targetVersion string, roles []string) (PublishResult, error) {
	sortValue, err := VersionSort(targetVersion)
	if err != nil {
		return PublishResult{}, err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return PublishResult{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	skillID, _, err := r.managedSkill(ctx, tx, userID, namespaceSlug, slug, roles)
	if err != nil {
		return PublishResult{}, err
	}
	var sourceID, namespaceID int64
	var visibility string
	if err = tx.QueryRow(ctx, `SELECT v.id,s.namespace_id,s.visibility FROM skill_version v JOIN skill s ON s.id=v.skill_id WHERE v.skill_id=$1 AND v.version=$2`, skillID, sourceVersion).Scan(&sourceID, &namespaceID, &visibility); err != nil {
		return PublishResult{}, ErrNotFound
	}
	status := "PENDING_REVIEW"
	if visibility == "PRIVATE" {
		status = "UPLOADED"
	} else if slices.Contains(roles, "SUPER_ADMIN") {
		status = "PUBLISHED"
	}
	var versionID int64
	var count int
	var size int64
	err = tx.QueryRow(ctx, `INSERT INTO skill_version(skill_id,version,version_sort,changelog,manifest_json,parsed_metadata_json,status,requested_visibility,created_by,file_count,total_size,bundle_key,bundle_sha256,bundle_ready,download_ready) SELECT skill_id,$2,$3,changelog,manifest_json,parsed_metadata_json,$4,requested_visibility,$5,file_count,total_size,bundle_key,bundle_sha256,bundle_ready,download_ready FROM skill_version WHERE id=$1 RETURNING id,file_count,total_size`, sourceID, targetVersion, sortValue, status, userID).Scan(&versionID, &count, &size)
	if err != nil {
		return PublishResult{}, ErrConflict
	}
	if _, err = tx.Exec(ctx, `INSERT INTO skill_file(skill_version_id,file_path,content_type,size_bytes,sha256,storage_key,is_entry_file) SELECT $1,file_path,content_type,size_bytes,sha256,storage_key,is_entry_file FROM skill_file WHERE skill_version_id=$2`, versionID, sourceID); err != nil {
		return PublishResult{}, err
	}
	if status == "PENDING_REVIEW" {
		_, err = tx.Exec(ctx, `INSERT INTO review_task(skill_version_id,namespace_id,submitted_by) VALUES($1,$2,$3)`, versionID, namespaceID, userID)
	} else {
		_, err = tx.Exec(ctx, `UPDATE skill SET latest_version_id=$2 WHERE id=$1`, skillID, versionID)
	}
	if err != nil {
		return PublishResult{}, err
	}
	if status == "PUBLISHED" {
		_, err = tx.Exec(ctx, `UPDATE skill_version SET published_by=$2,published_at=CURRENT_TIMESTAMP WHERE id=$1`, versionID, userID)
	}
	if err != nil {
		return PublishResult{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return PublishResult{}, err
	}
	return PublishResult{SkillID: skillID, Namespace: namespaceSlug, Slug: slug, Version: targetVersion, Status: status, FileCount: count, TotalSize: size}, nil
}

var tagPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,31}$`)

func (r *Repository) tags(ctx context.Context, skillID int64) ([]Tag, error) {
	rows, err := r.pool.Query(ctx, `SELECT id,tag_name,target_version_id,created_at::text FROM skill_tag WHERE skill_id=$1 ORDER BY tag_name`, skillID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Tag, 0)
	for rows.Next() {
		var value Tag
		if err = rows.Scan(&value.ID, &value.TagName, &value.VersionID, &value.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, value)
	}
	return items, rows.Err()
}
func (r *Repository) setTag(ctx context.Context, userID, namespaceSlug, slug, tag, version string, roles []string) (Tag, error) {
	tag = strings.ToLower(strings.TrimSpace(tag))
	if !tagPattern.MatchString(tag) || tag == "latest" {
		return Tag{}, ErrInvalidPackage
	}
	skillID, _, err := r.managedSkill(ctx, r.pool, userID, namespaceSlug, slug, roles)
	if err != nil {
		return Tag{}, err
	}
	var value Tag
	err = r.pool.QueryRow(ctx, `INSERT INTO skill_tag(skill_id,tag_name,target_version_id,created_by,updated_by) SELECT $1,$2,id,$4,$4 FROM skill_version WHERE skill_id=$1 AND version=$3 AND status='PUBLISHED' ON CONFLICT(skill_id,tag_name) DO UPDATE SET target_version_id=EXCLUDED.target_version_id,updated_by=EXCLUDED.updated_by,updated_at=CURRENT_TIMESTAMP RETURNING id,tag_name,target_version_id,created_at::text`, skillID, tag, version, userID).Scan(&value.ID, &value.TagName, &value.VersionID, &value.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Tag{}, ErrNotFound
	}
	return value, err
}
func (r *Repository) deleteTag(ctx context.Context, userID, namespaceSlug, slug, tag string, roles []string) error {
	skillID, _, err := r.managedSkill(ctx, r.pool, userID, namespaceSlug, slug, roles)
	if err != nil {
		return err
	}
	command, err := r.pool.Exec(ctx, "DELETE FROM skill_tag WHERE skill_id=$1 AND tag_name=$2", skillID, tag)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) setStar(ctx context.Context, userID string, skillID int64, enabled bool) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if enabled {
		_, err = tx.Exec(ctx, `INSERT INTO skill_star(skill_id,user_id) SELECT id,$2 FROM skill WHERE id=$1 AND status='ACTIVE' AND hidden=FALSE ON CONFLICT DO NOTHING`, skillID, userID)
	} else {
		_, err = tx.Exec(ctx, "DELETE FROM skill_star WHERE skill_id=$1 AND user_id=$2", skillID, userID)
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE skill SET star_count=(SELECT count(*) FROM skill_star WHERE skill_id=$1) WHERE id=$1`, skillID)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func (r *Repository) setRating(ctx context.Context, userID string, skillID int64, score int) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, `INSERT INTO skill_rating(skill_id,user_id,score) VALUES($1,$2,$3) ON CONFLICT(skill_id,user_id) DO UPDATE SET score=EXCLUDED.score,updated_at=CURRENT_TIMESTAMP`, skillID, userID, score); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE skill SET rating_avg=(SELECT avg(score) FROM skill_rating WHERE skill_id=$1),rating_count=(SELECT count(*) FROM skill_rating WHERE skill_id=$1) WHERE id=$1`, skillID)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func (r *Repository) setSubscription(ctx context.Context, userID string, skillID int64, enabled bool) error {
	var err error
	if enabled {
		_, err = r.pool.Exec(ctx, `INSERT INTO skill_subscription(skill_id,user_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, skillID, userID)
	} else {
		_, err = r.pool.Exec(ctx, "DELETE FROM skill_subscription WHERE skill_id=$1 AND user_id=$2", skillID, userID)
	}
	return err
}

func (r *Repository) socialValue(ctx context.Context, kind, userID string, skillID int64, target any) error {
	switch kind {
	case "skill_star", "skill_subscription":
		return r.pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM "+kind+" WHERE skill_id=$1 AND user_id=$2)", skillID, userID).Scan(target)
	case "skill_rating":
		err := r.pool.QueryRow(ctx, "SELECT score FROM skill_rating WHERE skill_id=$1 AND user_id=$2", skillID, userID).Scan(target)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	default:
		return ErrInvalidPackage
	}
}
func (r *Repository) rebuildSearch(ctx context.Context) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, "DELETE FROM skill_search_document"); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO skill_search_document(skill_id,namespace_slug,skill_slug,title,summary,keywords,search_vector) SELECT s.id,n.slug,s.slug,s.display_name,s.summary,s.slug,to_tsvector('simple',coalesce(s.display_name,'')||' '||coalesce(s.summary,'')||' '||s.slug) FROM skill s JOIN namespace n ON n.id=s.namespace_id WHERE s.status='ACTIVE' AND s.hidden=FALSE AND s.latest_version_id IS NOT NULL`)
	if err != nil {
		return fmt.Errorf("重建搜索索引: %w", err)
	}
	return tx.Commit(ctx)
}

func (r *Repository) listMine(ctx context.Context, userID, kind string, page, size int) (Page, error) {
	page = max(page, 0)
	size = min(max(size, 1), 100)
	join := ""
	where := "s.owner_id=$1"
	if kind == "stars" {
		join = " JOIN skill_star social ON social.skill_id=s.id"
		where = "social.user_id=$1"
	} else if kind == "subscriptions" {
		join = " JOIN skill_subscription social ON social.skill_id=s.id"
		where = "social.user_id=$1"
	}
	var total int64
	if err := r.pool.QueryRow(ctx, "SELECT count(*) FROM skill s"+join+" WHERE "+where, userID).Scan(&total); err != nil {
		return Page{}, err
	}
	rows, err := r.pool.Query(ctx, `SELECT s.id,s.slug,s.display_name,s.summary,s.visibility,s.status,s.download_count,s.star_count,s.rating_avg::float8,s.rating_count,n.slug,s.updated_at::text,v.id,v.version,v.status FROM skill s JOIN namespace n ON n.id=s.namespace_id LEFT JOIN skill_version v ON v.id=s.latest_version_id`+join+` WHERE `+where+` ORDER BY s.updated_at DESC LIMIT $2 OFFSET $3`, userID, size, page*size)
	if err != nil {
		return Page{}, err
	}
	defer rows.Close()
	items := make([]Summary, 0)
	for rows.Next() {
		var item Summary
		var id *int64
		var version, status *string
		if err = rows.Scan(&item.ID, &item.Slug, &item.DisplayName, &item.Description, &item.Visibility, &item.Status, &item.DownloadCount, &item.StarCount, &item.RatingAvg, &item.RatingCount, &item.Namespace, &item.UpdatedAt, &id, &version, &status); err != nil {
			return Page{}, err
		}
		if id != nil {
			life := LifecycleVersion{ID: *id, Version: *version, Status: *status}
			item.HeadlineVersion = &life
			if life.Status == "PUBLISHED" {
				item.PublishedVersion = &life
			} else {
				item.OwnerPreviewVersion = &life
			}
		}
		item.CanSubmitPromotion = item.Namespace != "global" && item.PublishedVersion != nil
		items = append(items, item)
	}
	return Page{Items: items, Total: total, Page: page, Size: size}, rows.Err()
}

func (r *Repository) listLabels(ctx context.Context, locale string) ([]Label, error) {
	rows, err := r.pool.Query(ctx, `SELECT d.slug,d.type,COALESCE(t.display_name,d.slug),d.visible_in_filter,d.sort_order FROM label_definition d LEFT JOIN label_translation t ON t.label_id=d.id AND t.locale=$1 WHERE d.visible_in_filter=TRUE ORDER BY d.sort_order,d.slug`, locale)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Label, 0)
	for rows.Next() {
		var value Label
		if err = rows.Scan(&value.Slug, &value.Type, &value.DisplayName, &value.VisibleInFilter, &value.SortOrder); err != nil {
			return nil, err
		}
		items = append(items, value)
	}
	return items, rows.Err()
}
func (r *Repository) listSkillLabels(ctx context.Context, namespaceSlug, slug, locale string) ([]Label, error) {
	rows, err := r.pool.Query(ctx, `SELECT d.slug,d.type,COALESCE(t.display_name,d.slug),d.visible_in_filter,d.sort_order FROM skill_label sl JOIN skill s ON s.id=sl.skill_id JOIN namespace n ON n.id=s.namespace_id JOIN label_definition d ON d.id=sl.label_id LEFT JOIN label_translation t ON t.label_id=d.id AND t.locale=$3 WHERE n.slug=$1 AND s.slug=$2 ORDER BY d.sort_order,d.slug`, namespaceSlug, slug, locale)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Label, 0)
	for rows.Next() {
		var value Label
		if err = rows.Scan(&value.Slug, &value.Type, &value.DisplayName, &value.VisibleInFilter, &value.SortOrder); err != nil {
			return nil, err
		}
		items = append(items, value)
	}
	return items, rows.Err()
}
func (r *Repository) attachLabel(ctx context.Context, userID, namespaceSlug, slug, labelSlug, locale string, roles []string) (Label, error) {
	skillID, _, err := r.managedSkill(ctx, r.pool, userID, namespaceSlug, slug, roles)
	if err != nil {
		return Label{}, err
	}
	command, err := r.pool.Exec(ctx, `INSERT INTO skill_label(skill_id,label_id,assigned_by) SELECT $1,id,$3 FROM label_definition WHERE slug=$2 ON CONFLICT DO NOTHING`, skillID, labelSlug, userID)
	if err != nil {
		return Label{}, err
	}
	if command.RowsAffected() == 0 {
		var exists bool
		if err = r.pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM label_definition WHERE slug=$1)", labelSlug).Scan(&exists); err != nil || !exists {
			return Label{}, ErrNotFound
		}
	}
	values, err := r.listSkillLabels(ctx, namespaceSlug, slug, locale)
	if err != nil {
		return Label{}, err
	}
	for _, value := range values {
		if value.Slug == labelSlug {
			return value, nil
		}
	}
	return Label{}, ErrNotFound
}
func (r *Repository) detachLabel(ctx context.Context, userID, namespaceSlug, slug, labelSlug string, roles []string) error {
	skillID, _, err := r.managedSkill(ctx, r.pool, userID, namespaceSlug, slug, roles)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `DELETE FROM skill_label WHERE skill_id=$1 AND label_id=(SELECT id FROM label_definition WHERE slug=$2)`, skillID, labelSlug)
	return err
}

func (r *Repository) listLabelDefinitions(ctx context.Context) ([]LabelDefinition, error) {
	rows, err := r.pool.Query(ctx, `SELECT d.slug,d.type,d.visible_in_filter,d.sort_order,COALESCE(jsonb_agg(jsonb_build_object('locale',t.locale,'displayName',t.display_name) ORDER BY t.locale) FILTER(WHERE t.id IS NOT NULL),'[]') FROM label_definition d LEFT JOIN label_translation t ON t.label_id=d.id GROUP BY d.id ORDER BY d.sort_order,d.slug`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]LabelDefinition, 0)
	for rows.Next() {
		var value LabelDefinition
		var translations []byte
		if err = rows.Scan(&value.Slug, &value.Type, &value.VisibleInFilter, &value.SortOrder, &translations); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(translations, &value.Translations); err != nil {
			return nil, err
		}
		items = append(items, value)
	}
	return items, rows.Err()
}
func (r *Repository) saveLabelDefinition(ctx context.Context, value LabelDefinition) (LabelDefinition, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return LabelDefinition{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var id int64
	if err = tx.QueryRow(ctx, `INSERT INTO label_definition(slug,type,visible_in_filter,sort_order) VALUES($1,$2,$3,$4) ON CONFLICT(slug) DO UPDATE SET type=EXCLUDED.type,visible_in_filter=EXCLUDED.visible_in_filter,sort_order=EXCLUDED.sort_order,updated_at=CURRENT_TIMESTAMP RETURNING id`, value.Slug, value.Type, value.VisibleInFilter, value.SortOrder).Scan(&id); err != nil {
		return LabelDefinition{}, err
	}
	if _, err = tx.Exec(ctx, "DELETE FROM label_translation WHERE label_id=$1", id); err != nil {
		return LabelDefinition{}, err
	}
	for _, translation := range value.Translations {
		if strings.TrimSpace(translation.Locale) == "" || strings.TrimSpace(translation.DisplayName) == "" {
			return LabelDefinition{}, ErrInvalidPackage
		}
		if _, err = tx.Exec(ctx, `INSERT INTO label_translation(label_id,locale,display_name) VALUES($1,$2,$3)`, id, translation.Locale, translation.DisplayName); err != nil {
			return LabelDefinition{}, err
		}
	}
	return value, tx.Commit(ctx)
}
func (r *Repository) deleteLabelDefinition(ctx context.Context, slug string) error {
	command, err := r.pool.Exec(ctx, "DELETE FROM label_definition WHERE slug=$1", slug)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return ErrNotFound
	}
	return nil
}
func (r *Repository) reorderLabelDefinitions(ctx context.Context, items map[string]int) ([]LabelDefinition, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for slug, order := range items {
		command, execErr := tx.Exec(ctx, "UPDATE label_definition SET sort_order=$2,updated_at=CURRENT_TIMESTAMP WHERE slug=$1", slug, order)
		if execErr != nil {
			return nil, execErr
		}
		if command.RowsAffected() != 1 {
			return nil, ErrNotFound
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return r.listLabelDefinitions(ctx)
}
