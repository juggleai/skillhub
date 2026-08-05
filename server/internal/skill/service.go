package skill

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/juggle/skillhub/server/internal/storage"
)

// PublishResult 描述技能发布结果。
type PublishResult struct {
	SkillID   int64  `json:"skillId"`
	VersionID int64  `json:"versionId"`
	Namespace string `json:"namespace"`
	Slug      string `json:"slug"`
	Version   string `json:"version"`
	Status    string `json:"status"`
	FileCount int    `json:"fileCount"`
	TotalSize int64  `json:"totalSize"`
}

// Summary 描述技能搜索摘要。
type Summary struct {
	ID                  int64             `json:"id"`
	Slug                string            `json:"slug"`
	DisplayName         string            `json:"displayName"`
	Description         string            `json:"summary"`
	Visibility          string            `json:"visibility"`
	Status              string            `json:"status"`
	DownloadCount       int64             `json:"downloadCount"`
	StarCount           int64             `json:"starCount"`
	RatingAvg           float64           `json:"ratingAvg"`
	RatingCount         int64             `json:"ratingCount"`
	Namespace           string            `json:"namespace"`
	UpdatedAt           string            `json:"updatedAt"`
	CanSubmitPromotion  bool              `json:"canSubmitPromotion"`
	HeadlineVersion     *LifecycleVersion `json:"headlineVersion,omitempty"`
	PublishedVersion    *LifecycleVersion `json:"publishedVersion,omitempty"`
	OwnerPreviewVersion *LifecycleVersion `json:"ownerPreviewVersion,omitempty"`
	ResolutionMode      string            `json:"resolutionMode"`
}

// LifecycleVersion 描述技能摘要中的版本指针。
type LifecycleVersion struct {
	ID      int64  `json:"id"`
	Version string `json:"version"`
	Status  string `json:"status"`
}

// Detail 描述技能详情及调用方操作能力。
type Detail struct {
	Summary
	OwnerID            string `json:"ownerId"`
	OwnerDisplayName   string `json:"ownerDisplayName"`
	Hidden             bool   `json:"hidden"`
	CanManageLifecycle bool   `json:"canManageLifecycle"`
	CanInteract        bool   `json:"canInteract"`
	CanReport          bool   `json:"canReport"`
}

// Version 描述技能版本。
type Version struct {
	ID                 int64  `json:"id"`
	Version            string `json:"version"`
	Status             string `json:"status"`
	Changelog          string `json:"changelog"`
	FileCount          int    `json:"fileCount"`
	TotalSize          int64  `json:"totalSize"`
	PublishedAt        string `json:"publishedAt"`
	DownloadAvailable  bool   `json:"downloadAvailable"`
	ParsedMetadataJSON string `json:"parsedMetadataJson,omitempty"`
	ManifestJSON       string `json:"manifestJson,omitempty"`
	BundleSHA256       string `json:"bundleSha256,omitempty"`
}

// File 描述一个技能文件。
type File struct {
	ID          int64  `json:"id"`
	FilePath    string `json:"filePath"`
	FileSize    int64  `json:"fileSize"`
	ContentType string `json:"contentType"`
	SHA256      string `json:"sha256"`
	StorageKey  string `json:"-"`
}

// Tag 描述技能版本标签。
type Tag struct {
	ID        int64  `json:"id"`
	TagName   string `json:"tagName"`
	VersionID int64  `json:"versionId"`
	CreatedAt string `json:"createdAt"`
}

// Label 描述可附加到技能的分类标签。
type Label struct {
	Slug            string `json:"slug"`
	Type            string `json:"type"`
	DisplayName     string `json:"displayName"`
	VisibleInFilter bool   `json:"visibleInFilter,omitempty"`
	SortOrder       int    `json:"sortOrder,omitempty"`
}

// LabelTranslation 描述标签的本地化名称。
type LabelTranslation struct {
	Locale      string `json:"locale"`
	DisplayName string `json:"displayName"`
}

// LabelDefinition 描述管理员维护的完整标签定义。
type LabelDefinition struct {
	Slug            string             `json:"slug"`
	Type            string             `json:"type"`
	VisibleInFilter bool               `json:"visibleInFilter"`
	SortOrder       int                `json:"sortOrder"`
	Translations    []LabelTranslation `json:"translations"`
}

// CompareFile 描述两个版本间的文件变化。
type CompareFile struct {
	Path       string `json:"path"`
	ChangeType string `json:"changeType"`
	OldSize    *int64 `json:"oldSize"`
	NewSize    *int64 `json:"newSize"`
	Binary     bool   `json:"binary"`
	Truncated  bool   `json:"truncated"`
	Hunks      []any  `json:"hunks"`
}

// Compare 描述版本文件级差异汇总。
type Compare struct {
	From    string         `json:"from"`
	To      string         `json:"to"`
	Summary map[string]int `json:"summary"`
	Files   []CompareFile  `json:"files"`
}

// Page 描述技能分页结果。
type Page struct {
	Items []Summary `json:"items"`
	Total int64     `json:"total"`
	Page  int       `json:"page"`
	Size  int       `json:"size"`
}

// Repository 提供技能仓库 PostgreSQL 数据访问。
type Repository struct{ pool *pgxpool.Pool }

// NewRepository 创建技能 repository。
func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

// Service 编排技能发布、读取和生命周期。
type Service struct {
	repository *Repository
	store      storage.Store
}

// NewService 创建技能服务。
func NewService(repository *Repository, store storage.Store) *Service {
	return &Service{repository: repository, store: store}
}

// Publish 原子创建技能版本；存储失败或数据库失败时补偿已写对象。
func (s *Service) Publish(ctx context.Context, userID, namespaceSlug, visibility string, platformRoles []string, pkg Package) (PublishResult, error) {
	visibility = strings.ToUpper(strings.TrimSpace(visibility))
	if visibility != "PUBLIC" && visibility != "NAMESPACE_ONLY" && visibility != "PRIVATE" {
		return PublishResult{}, ErrInvalidPackage
	}
	slug := Slugify(pkg.Metadata.Name)
	if slug == "" {
		return PublishResult{}, ErrInvalidPackage
	}
	versionSort, err := VersionSort(pkg.Metadata.Version)
	if err != nil {
		return PublishResult{}, err
	}
	tx, err := s.repository.pool.Begin(ctx)
	if err != nil {
		return PublishResult{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var namespaceID int64
	var namespaceStatus, namespaceType, memberRole string
	err = tx.QueryRow(ctx, `SELECT n.id,n.status,n.type,COALESCE(m.role,'') FROM namespace n LEFT JOIN namespace_member m ON m.namespace_id=n.id AND m.user_id=$2 WHERE n.slug=$1`, namespaceSlug, userID).Scan(&namespaceID, &namespaceStatus, &namespaceType, &memberRole)
	if errors.Is(err, pgx.ErrNoRows) {
		return PublishResult{}, ErrNotFound
	}
	if err != nil {
		return PublishResult{}, err
	}
	if namespaceStatus != "ACTIVE" {
		return PublishResult{}, ErrConflict
	}
	if namespaceType != "GLOBAL" && memberRole == "" && !slices.Contains(platformRoles, "SUPER_ADMIN") {
		return PublishResult{}, ErrForbidden
	}
	status := "PENDING_REVIEW"
	if visibility == "PRIVATE" {
		status = "UPLOADED"
	} else if slices.Contains(platformRoles, "SUPER_ADMIN") {
		status = "PUBLISHED"
	}
	var skillID int64
	err = tx.QueryRow(ctx, `INSERT INTO skill(namespace_id,slug,display_name,summary,owner_id,visibility,created_by,updated_by) VALUES($1,$2,$3,$4,$5,$6,$5,$5) ON CONFLICT(namespace_id,slug,owner_id) DO UPDATE SET display_name=EXCLUDED.display_name,summary=EXCLUDED.summary,visibility=EXCLUDED.visibility,status='ACTIVE',updated_by=EXCLUDED.updated_by,updated_at=CURRENT_TIMESTAMP RETURNING id`, namespaceID, slug, pkg.Metadata.Name, pkg.Metadata.Description, userID, visibility).Scan(&skillID)
	if err != nil {
		return PublishResult{}, fmt.Errorf("保存技能: %w", err)
	}
	metadataJSON, _ := json.Marshal(pkg.Metadata)
	bundleKey := fmt.Sprintf("skills/%s/%s/%s/bundle.zip", namespaceSlug, slug, pkg.Metadata.Version)
	var versionID int64
	err = tx.QueryRow(ctx, `INSERT INTO skill_version(skill_id,version,version_sort,manifest_json,parsed_metadata_json,status,requested_visibility,created_by,file_count,total_size,bundle_key,bundle_sha256) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING id`, skillID, pkg.Metadata.Version, versionSort, pkg.ManifestJSON, metadataJSON, status, visibility, userID, len(pkg.Entries), pkg.TotalSize, bundleKey, pkg.BundleSHA256).Scan(&versionID)
	if err != nil {
		return PublishResult{}, ErrConflict
	}
	written := make([]string, 0, len(pkg.Entries)+1)
	cleanup := func() {
		for _, key := range written {
			_ = s.store.Delete(context.Background(), key)
		}
	}
	for _, entry := range pkg.Entries {
		key := fmt.Sprintf("skills/%s/%s/%s/files/%s", namespaceSlug, slug, pkg.Metadata.Version, entry.Path)
		if _, err = s.store.Put(ctx, key, bytes.NewReader(entry.Content)); err != nil {
			cleanup()
			return PublishResult{}, err
		}
		written = append(written, key)
		if _, err = tx.Exec(ctx, `INSERT INTO skill_file(skill_version_id,file_path,content_type,size_bytes,sha256,storage_key,is_entry_file) VALUES($1,$2,$3,$4,$5,$6,$7)`, versionID, entry.Path, entry.ContentType, entry.Size, entry.SHA256, key, entry.Path == "SKILL.md"); err != nil {
			cleanup()
			return PublishResult{}, err
		}
	}
	if _, err = s.store.Put(ctx, bundleKey, bytes.NewReader(pkg.Bundle)); err != nil {
		cleanup()
		return PublishResult{}, err
	}
	written = append(written, bundleKey)
	if _, err = tx.Exec(ctx, `UPDATE skill_version SET bundle_ready=TRUE,download_ready=TRUE WHERE id=$1`, versionID); err != nil {
		cleanup()
		return PublishResult{}, err
	}
	// TIPS: scanner 已删除；协议校验后直接落最终目标状态，不产生 SCANNING/SCAN_FAILED。
	if status == "PENDING_REVIEW" {
		if _, err = tx.Exec(ctx, `INSERT INTO review_task(skill_version_id,namespace_id,submitted_by) VALUES($1,$2,$3)`, versionID, namespaceID, userID); err != nil {
			cleanup()
			return PublishResult{}, err
		}
	} else {
		if _, err = tx.Exec(ctx, `UPDATE skill SET latest_version_id=$2 WHERE id=$1`, skillID, versionID); err != nil {
			cleanup()
			return PublishResult{}, err
		}
	}
	if status == "PUBLISHED" {
		if _, err = tx.Exec(ctx, `UPDATE skill_version SET published_by=$2,published_at=CURRENT_TIMESTAMP WHERE id=$1`, versionID, userID); err != nil {
			cleanup()
			return PublishResult{}, err
		}
		if err = rebuildSearchDocument(ctx, tx, skillID); err != nil {
			cleanup()
			return PublishResult{}, err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		cleanup()
		return PublishResult{}, err
	}
	return PublishResult{SkillID: skillID, VersionID: versionID, Namespace: namespaceSlug, Slug: slug, Version: pkg.Metadata.Version, Status: status, FileCount: len(pkg.Entries), TotalSize: pkg.TotalSize}, nil
}

// Search 按关键字、空间和标签查询调用方可见技能。
func (s *Service) Search(ctx context.Context, userID, query, namespaceSlug, label, sortBy string, page, size int) (Page, error) {
	page = max(page, 0)
	size = min(max(size, 1), 100)
	return s.repository.search(ctx, userID, query, namespaceSlug, label, sortBy, page, size)
}

// GetDetail 返回调用方可见的技能详情。
func (s *Service) GetDetail(ctx context.Context, userID, namespaceSlug, slug string, roles []string) (Detail, error) {
	return s.repository.detail(ctx, userID, namespaceSlug, slug, roles)
}

// ListVersions 返回调用方可见版本。
func (s *Service) ListVersions(ctx context.Context, userID, namespaceSlug, slug string, roles []string) ([]Version, error) {
	return s.repository.versions(ctx, userID, namespaceSlug, slug, roles)
}

// GetVersion 返回具体版本元数据。
func (s *Service) GetVersion(ctx context.Context, userID, namespaceSlug, slug, selector string, roles []string) (Version, error) {
	return s.repository.version(ctx, userID, namespaceSlug, slug, selector, roles)
}

// Resolve 按 version、tag、hash 或 latest 解析具体可分发版本。
func (s *Service) Resolve(ctx context.Context, userID, namespaceSlug, slug, version, tag, hash string, roles []string) (Version, error) {
	selector := version
	if hash != "" {
		selector = hash
	}
	return s.repository.resolveVersion(ctx, userID, namespaceSlug, slug, selector, tag, roles)
}

// ListFiles 返回具体版本文件清单。
func (s *Service) ListFiles(ctx context.Context, userID, namespaceSlug, slug, selector string, roles []string) ([]File, error) {
	version, err := s.repository.resolveVersion(ctx, userID, namespaceSlug, slug, selector, "", roles)
	if err != nil {
		return nil, err
	}
	return s.repository.files(ctx, version.ID)
}

// CompareVersions 返回两个可见版本的文件级差异。
func (s *Service) CompareVersions(ctx context.Context, userID, namespaceSlug, slug, from, to string, roles []string) (Compare, error) {
	left, err := s.repository.resolveVersion(ctx, userID, namespaceSlug, slug, from, "", roles)
	if err != nil {
		return Compare{}, err
	}
	right, err := s.repository.resolveVersion(ctx, userID, namespaceSlug, slug, to, "", roles)
	if err != nil {
		return Compare{}, err
	}
	leftFiles, err := s.repository.files(ctx, left.ID)
	if err != nil {
		return Compare{}, err
	}
	rightFiles, err := s.repository.files(ctx, right.ID)
	if err != nil {
		return Compare{}, err
	}
	old := map[string]File{}
	for _, file := range leftFiles {
		old[file.FilePath] = file
	}
	next := map[string]File{}
	for _, file := range rightFiles {
		next[file.FilePath] = file
	}
	result := Compare{From: from, To: to, Summary: map[string]int{"totalFiles": 0, "addedFiles": 0, "modifiedFiles": 0, "removedFiles": 0, "addedLines": 0, "removedLines": 0}, Files: []CompareFile{}}
	for filePath, newFile := range next {
		oldFile, exists := old[filePath]
		if exists && oldFile.SHA256 == newFile.SHA256 {
			continue
		}
		change := "ADDED"
		var oldSize *int64
		if exists {
			change = "MODIFIED"
			value := oldFile.FileSize
			oldSize = &value
		}
		newSize := newFile.FileSize
		result.Files = append(result.Files, CompareFile{Path: filePath, ChangeType: change, OldSize: oldSize, NewSize: &newSize, Binary: !strings.HasPrefix(newFile.ContentType, "text/"), Hunks: []any{}})
		result.Summary[strings.ToLower(change)+"Files"]++
	}
	for filePath, oldFile := range old {
		if _, exists := next[filePath]; exists {
			continue
		}
		oldSize := oldFile.FileSize
		result.Files = append(result.Files, CompareFile{Path: filePath, ChangeType: "REMOVED", OldSize: &oldSize, Binary: !strings.HasPrefix(oldFile.ContentType, "text/"), Hunks: []any{}})
		result.Summary["removedFiles"]++
	}
	result.Summary["totalFiles"] = len(result.Files)
	return result, nil
}

// OpenFile 打开具体版本文件原始内容。
func (s *Service) OpenFile(ctx context.Context, userID, namespaceSlug, slug, selector, filePath string, roles []string) (io.ReadCloser, File, error) {
	version, err := s.repository.resolveVersion(ctx, userID, namespaceSlug, slug, selector, "", roles)
	if err != nil {
		return nil, File{}, err
	}
	file, err := s.repository.file(ctx, version.ID, filePath)
	if err != nil {
		return nil, File{}, err
	}
	stream, _, err := s.store.Open(ctx, file.StorageKey)
	return stream, file, err
}

// OpenBundle 打开具体或默认版本 bundle，并增加下载计数。
func (s *Service) OpenBundle(ctx context.Context, userID, namespaceSlug, slug, selector, tag, hash string, roles []string) (io.ReadCloser, Version, error) {
	version, err := s.repository.resolveVersion(ctx, userID, namespaceSlug, slug, selector, tag, roles)
	if err != nil {
		return nil, Version{}, err
	}
	if hash != "" && version.BundleSHA256 != hash {
		return nil, Version{}, ErrNotFound
	}
	var key string
	if err = s.repository.pool.QueryRow(ctx, "SELECT bundle_key FROM skill_version WHERE id=$1 AND download_ready=TRUE", version.ID).Scan(&key); err != nil {
		return nil, Version{}, ErrNotFound
	}
	stream, _, err := s.store.Open(ctx, key)
	if err == nil {
		_, _ = s.repository.pool.Exec(ctx, `UPDATE skill SET download_count=download_count+1 WHERE id=(SELECT skill_id FROM skill_version WHERE id=$1)`, version.ID)
	}
	return stream, version, err
}

// ChangeSkillStatus 归档或恢复调用方管理的技能。
func (s *Service) ChangeSkillStatus(ctx context.Context, userID, namespaceSlug, slug, status string, roles []string) error {
	return s.repository.changeSkillStatus(ctx, userID, namespaceSlug, slug, status, roles)
}

// DeleteSkill 删除已归档且无已发布版本的技能。
func (s *Service) DeleteSkill(ctx context.Context, userID, namespaceSlug, slug string, roles []string) error {
	return s.repository.deleteSkill(ctx, userID, namespaceSlug, slug, roles)
}

// DeleteVersion 删除可替换且非 latest 的版本，并补偿删除对象。
func (s *Service) DeleteVersion(ctx context.Context, userID, namespaceSlug, slug, version string, roles []string) error {
	keys, err := s.repository.deleteVersion(ctx, userID, namespaceSlug, slug, version, roles)
	if err != nil {
		return err
	}
	for _, key := range keys {
		_ = s.store.Delete(ctx, key)
	}
	return nil
}

// WithdrawReview 撤回待审核版本并恢复为 UPLOADED。
func (s *Service) WithdrawReview(ctx context.Context, userID, namespaceSlug, slug, version string) error {
	return s.repository.withdrawReview(ctx, userID, namespaceSlug, slug, version)
}

// SubmitReview 将 UPLOADED 版本提交到审核队列。
func (s *Service) SubmitReview(ctx context.Context, userID, namespaceSlug, slug, version, visibility string) error {
	return s.repository.submitReview(ctx, userID, namespaceSlug, slug, version, visibility)
}

// ConfirmPublish 将 PRIVATE 的 UPLOADED 版本确认成 PUBLISHED 并更新 latest。
func (s *Service) ConfirmPublish(ctx context.Context, userID, namespaceSlug, slug, version string) error {
	return s.repository.confirmPublish(ctx, userID, namespaceSlug, slug, version)
}

// Rerelease 以新 semver 复制已有版本并按 scanner-free 状态机重新发布。
func (s *Service) Rerelease(ctx context.Context, userID, namespaceSlug, slug, sourceVersion, targetVersion string, roles []string) (PublishResult, error) {
	return s.repository.rerelease(ctx, userID, namespaceSlug, slug, sourceVersion, targetVersion, roles)
}

// ListTags 返回技能所有自定义标签。
func (s *Service) ListTags(ctx context.Context, userID, namespaceSlug, slug string, roles []string) ([]Tag, error) {
	detail, err := s.repository.detail(ctx, userID, namespaceSlug, slug, roles)
	if err != nil {
		return nil, err
	}
	return s.repository.tags(ctx, detail.ID)
}

// SetTag 创建或更新版本标签。
func (s *Service) SetTag(ctx context.Context, userID, namespaceSlug, slug, tag, version string, roles []string) (Tag, error) {
	return s.repository.setTag(ctx, userID, namespaceSlug, slug, tag, version, roles)
}

// DeleteTag 删除版本标签。
func (s *Service) DeleteTag(ctx context.Context, userID, namespaceSlug, slug, tag string, roles []string) error {
	return s.repository.deleteTag(ctx, userID, namespaceSlug, slug, tag, roles)
}

// SetStar 幂等设置收藏状态并同步计数。
func (s *Service) SetStar(ctx context.Context, userID string, skillID int64, starred bool) error {
	return s.repository.setStar(ctx, userID, skillID, starred)
}

// SetRating 创建或更新 1-5 星评分并同步聚合。
func (s *Service) SetRating(ctx context.Context, userID string, skillID int64, score int) error {
	if score < 1 || score > 5 {
		return ErrInvalidPackage
	}
	return s.repository.setRating(ctx, userID, skillID, score)
}

// SetSubscription 幂等设置订阅状态。
func (s *Service) SetSubscription(ctx context.Context, userID string, skillID int64, subscribed bool) error {
	return s.repository.setSubscription(ctx, userID, skillID, subscribed)
}

// SocialValue 查询当前用户的收藏、评分或订阅值。
func (s *Service) SocialValue(ctx context.Context, kind, userID string, skillID int64, target any) error {
	return s.repository.socialValue(ctx, kind, userID, skillID, target)
}

// RebuildSearch 重建所有已发布技能搜索文档。
func (s *Service) RebuildSearch(ctx context.Context) error { return s.repository.rebuildSearch(ctx) }

// ListMine 返回当前用户拥有的全部技能。
func (s *Service) ListMine(ctx context.Context, userID string, page, size int) (Page, error) {
	return s.repository.listMine(ctx, userID, "", page, size)
}

// ListSocial 返回当前用户收藏或订阅的技能。
func (s *Service) ListSocial(ctx context.Context, userID, kind string, page, size int) (Page, error) {
	return s.repository.listMine(ctx, userID, kind, page, size)
}

// ListLabels 返回可见标签的本地化展示值。
func (s *Service) ListLabels(ctx context.Context, locale string) ([]Label, error) {
	return s.repository.listLabels(ctx, locale)
}

// ListSkillLabels 返回技能已有标签。
func (s *Service) ListSkillLabels(ctx context.Context, namespaceSlug, slug, locale string) ([]Label, error) {
	return s.repository.listSkillLabels(ctx, namespaceSlug, slug, locale)
}

// AttachLabel 为调用方可管理的技能附加已定义标签。
func (s *Service) AttachLabel(ctx context.Context, userID, namespaceSlug, slug, labelSlug, locale string, roles []string) (Label, error) {
	return s.repository.attachLabel(ctx, userID, namespaceSlug, slug, labelSlug, locale, roles)
}

// DetachLabel 移除技能标签。
func (s *Service) DetachLabel(ctx context.Context, userID, namespaceSlug, slug, labelSlug string, roles []string) error {
	return s.repository.detachLabel(ctx, userID, namespaceSlug, slug, labelSlug, roles)
}

// ListLabelDefinitions 返回全部标签定义及翻译。
func (s *Service) ListLabelDefinitions(ctx context.Context) ([]LabelDefinition, error) {
	return s.repository.listLabelDefinitions(ctx)
}

// SaveLabelDefinition 创建或更新标签定义与翻译。
func (s *Service) SaveLabelDefinition(ctx context.Context, definition LabelDefinition) (LabelDefinition, error) {
	definition.Slug = strings.ToLower(strings.TrimSpace(definition.Slug))
	definition.Type = strings.ToUpper(strings.TrimSpace(definition.Type))
	if !tagPattern.MatchString(definition.Slug) || (definition.Type != "RECOMMENDED" && definition.Type != "PRIVILEGED") || len(definition.Translations) == 0 {
		return LabelDefinition{}, ErrInvalidPackage
	}
	return s.repository.saveLabelDefinition(ctx, definition)
}

// DeleteLabelDefinition 删除标签定义及所有技能关联。
func (s *Service) DeleteLabelDefinition(ctx context.Context, slug string) error {
	return s.repository.deleteLabelDefinition(ctx, slug)
}

// ReorderLabelDefinitions 批量更新标签排序。
func (s *Service) ReorderLabelDefinitions(ctx context.Context, items map[string]int) ([]LabelDefinition, error) {
	return s.repository.reorderLabelDefinitions(ctx, items)
}

func rebuildSearchDocument(ctx context.Context, tx pgx.Tx, skillID int64) error {
	_, err := tx.Exec(ctx, `INSERT INTO skill_search_document(skill_id,namespace_slug,skill_slug,title,summary,keywords,search_vector) SELECT s.id,n.slug,s.slug,s.display_name,s.summary,s.slug,to_tsvector('simple',coalesce(s.display_name,'')||' '||coalesce(s.summary,'')||' '||s.slug) FROM skill s JOIN namespace n ON n.id=s.namespace_id WHERE s.id=$1 ON CONFLICT(skill_id) DO UPDATE SET namespace_slug=EXCLUDED.namespace_slug,skill_slug=EXCLUDED.skill_slug,title=EXCLUDED.title,summary=EXCLUDED.summary,keywords=EXCLUDED.keywords,search_vector=EXCLUDED.search_vector,updated_at=CURRENT_TIMESTAMP`, skillID)
	return err
}
func hasManagement(ownerID, userID, memberRole string, roles []string) bool {
	return ownerID == userID || memberRole == "OWNER" || memberRole == "ADMIN" || slices.Contains(roles, "SUPER_ADMIN") || slices.Contains(roles, "SKILL_ADMIN")
}
func timeText(value *time.Time) string {
	if value == nil {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}
