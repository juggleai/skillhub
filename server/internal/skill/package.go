// Package skill 提供技能包校验、发布、查询和生命周期能力。
package skill

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	maxPackageSize = 32 << 20
	maxFileSize    = 4 << 20
	maxFileCount   = 512
)

var (
	// ErrInvalidPackage 表示技能包结构、路径、配额或元数据无效。
	ErrInvalidPackage = errors.New("技能包无效")
	// ErrNotFound 表示技能、版本、标签或文件不存在。
	ErrNotFound = errors.New("技能资源不存在")
	// ErrForbidden 表示调用方无权读取或修改技能。
	ErrForbidden = errors.New("技能权限不足")
	// ErrConflict 表示技能或版本状态冲突。
	ErrConflict = errors.New("技能状态冲突")
)

var semverPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:\.(0|[1-9][0-9]*))?(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?$`)

// Entry 描述技能包中的一个安全文件。
type Entry struct {
	Path        string `json:"path"`
	Content     []byte `json:"-"`
	Size        int64  `json:"size"`
	ContentType string `json:"contentType"`
	SHA256      string `json:"sha256"`
}

// Metadata 描述 SKILL.md frontmatter 的标准字段。
type Metadata struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Version     string         `json:"version"`
	Body        string         `json:"body"`
	Frontmatter map[string]any `json:"frontmatter"`
}

// Package 描述通过同步协议校验的技能包。
type Package struct {
	Entries      []Entry
	Metadata     Metadata
	ManifestJSON []byte
	Bundle       []byte
	BundleSHA256 string
	TotalSize    int64
}

// ExtractZip 校验并解包 zip；支持剥离唯一的单层根目录。
func ExtractZip(content []byte) (Package, error) {
	if len(content) == 0 || len(content) > maxPackageSize {
		return Package{}, ErrInvalidPackage
	}
	reader, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return Package{}, fmt.Errorf("%w: %v", ErrInvalidPackage, err)
	}
	entries := make([]Entry, 0, len(reader.File))
	seen := map[string]struct{}{}
	var total int64
	for _, file := range reader.File {
		if file.FileInfo().IsDir() {
			continue
		}
		if len(entries) >= maxFileCount || file.Mode()&0o120000 != 0 {
			return Package{}, ErrInvalidPackage
		}
		name, err := safePath(file.Name)
		if err != nil {
			return Package{}, err
		}
		if _, ok := seen[name]; ok {
			return Package{}, fmt.Errorf("%w: duplicate %s", ErrInvalidPackage, name)
		}
		seen[name] = struct{}{}
		stream, err := file.Open()
		if err != nil {
			return Package{}, err
		}
		data, readErr := io.ReadAll(io.LimitReader(stream, maxFileSize+1))
		closeErr := stream.Close()
		if readErr != nil || closeErr != nil || len(data) > maxFileSize {
			return Package{}, ErrInvalidPackage
		}
		total += int64(len(data))
		if total > maxPackageSize {
			return Package{}, ErrInvalidPackage
		}
		sum := sha256.Sum256(data)
		entries = append(entries, Entry{Path: name, Content: data, Size: int64(len(data)), ContentType: contentType(name), SHA256: hex.EncodeToString(sum[:])})
	}
	entries = stripSingleRoot(entries)
	var skillMD []byte
	for _, entry := range entries {
		if entry.Path == "SKILL.md" {
			skillMD = entry.Content
			break
		}
	}
	if skillMD == nil {
		return Package{}, fmt.Errorf("%w: missing root SKILL.md", ErrInvalidPackage)
	}
	metadata, err := ParseSkillMD(skillMD)
	if err != nil {
		return Package{}, err
	}
	manifest, err := buildManifest(entries)
	if err != nil {
		return Package{}, err
	}
	bundleSum := sha256.Sum256(content)
	return Package{Entries: entries, Metadata: metadata, ManifestJSON: manifest, Bundle: content, BundleSHA256: hex.EncodeToString(bundleSum[:]), TotalSize: total}, nil
}

// ParseSkillMD 解析 YAML frontmatter 并校验 name、description 和 semver。
func ParseSkillMD(content []byte) (Metadata, error) {
	normalized := strings.ReplaceAll(string(content), "\r\n", "\n")
	if !strings.HasPrefix(normalized, "---\n") {
		return Metadata{}, fmt.Errorf("%w: missing frontmatter", ErrInvalidPackage)
	}
	end := strings.Index(normalized[4:], "\n---")
	if end < 0 {
		return Metadata{}, fmt.Errorf("%w: unterminated frontmatter", ErrInvalidPackage)
	}
	yamlText := normalized[4 : 4+end]
	body := strings.TrimPrefix(normalized[4+end+4:], "\n")
	frontmatter := map[string]any{}
	if err := yaml.Unmarshal([]byte(yamlText), &frontmatter); err != nil {
		return Metadata{}, fmt.Errorf("%w: invalid YAML", ErrInvalidPackage)
	}
	name := stringField(frontmatter, "name")
	description := stringField(frontmatter, "description")
	version := stringField(frontmatter, "version")
	if version == "" {
		if nested, ok := frontmatter["metadata"].(map[string]any); ok {
			version = stringField(nested, "version")
		}
	}
	// TIPS: 逐字段校验并产出可精确提示的原因。
	// 之前 name/description/version 合并为一条 "required metadata or semver"，
	// 客户端无法区分到底是缺字段还是 version 不合法，排查成本高。
	if name == "" {
		return Metadata{}, fmt.Errorf("%w: missing required field \"name\" in SKILL.md frontmatter", ErrInvalidPackage)
	}
	if description == "" {
		return Metadata{}, fmt.Errorf("%w: missing required field \"description\" in SKILL.md frontmatter", ErrInvalidPackage)
	}
	if version == "" {
		return Metadata{}, fmt.Errorf("%w: missing required field \"version\" in SKILL.md frontmatter (expected semver, e.g. 1.0.0)", ErrInvalidPackage)
	}
	if !semverPattern.MatchString(version) {
		return Metadata{}, fmt.Errorf("%w: invalid \"version\" %q in SKILL.md: expected semver such as 1.0.0", ErrInvalidPackage, version)
	}
	return Metadata{Name: name, Description: description, Version: version, Body: body, Frontmatter: frontmatter}, nil
}

// InvalidPackageDetail 从 ErrInvalidPackage 包装的错误中提取面向用户的精确原因。
// 返回值已剥离 "技能包无效: " 前缀；若 err 不属于该类别则返回空串。
// 用于 HTTP 错误响应的 details 字段，让客户端能展示具体是哪个字段/哪条规则未通过。
func InvalidPackageDetail(err error) string {
	if err == nil || !errors.Is(err, ErrInvalidPackage) {
		return ""
	}
	prefix := ErrInvalidPackage.Error() + ": "
	return strings.TrimPrefix(err.Error(), prefix)
}

// Slugify 将技能名称转换为稳定的 URL slug。
func Slugify(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var builder strings.Builder
	dash := false
	for _, r := range value {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			builder.WriteRune(r)
			dash = false
		} else if builder.Len() > 0 && !dash {
			builder.WriteByte('-')
			dash = true
		}
	}
	return strings.Trim(builder.String(), "-")
}

// VersionSort 将 semver 转换为可用于数据库排序的数值。
func VersionSort(value string) (int64, error) {
	parts := semverPattern.FindStringSubmatch(value)
	if parts == nil {
		return 0, ErrInvalidPackage
	}
	major, _ := strconv.ParseInt(parts[1], 10, 64)
	minor, _ := strconv.ParseInt(parts[2], 10, 64)
	patch := int64(0)
	if parts[3] != "" {
		patch, _ = strconv.ParseInt(parts[3], 10, 64)
	}
	if major > 999999 || minor > 999999 || patch > 999999 {
		return 0, ErrInvalidPackage
	}
	return major*1_000_000_000_000 + minor*1_000_000 + patch, nil
}

func safePath(value string) (string, error) {
	if value == "" || strings.Contains(value, "\\") || strings.Contains(value, "//") || strings.HasPrefix(value, "/") {
		return "", ErrInvalidPackage
	}
	clean := path.Clean(value)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", ErrInvalidPackage
	}
	return clean, nil
}
func stripSingleRoot(entries []Entry) []Entry {
	roots := map[string]struct{}{}
	hasRootSkill := false
	for _, entry := range entries {
		if entry.Path == "SKILL.md" {
			hasRootSkill = true
		}
		parts := strings.SplitN(entry.Path, "/", 2)
		if len(parts) == 2 {
			roots[parts[0]] = struct{}{}
		} else {
			roots[""] = struct{}{}
		}
	}
	if hasRootSkill || len(roots) != 1 {
		return entries
	}
	var root string
	for value := range roots {
		root = value
	}
	if root == "" {
		return entries
	}
	prefix := root + "/"
	result := make([]Entry, len(entries))
	for i, entry := range entries {
		entry.Path = strings.TrimPrefix(entry.Path, prefix)
		result[i] = entry
	}
	return result
}
func contentType(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".md":
		return "text/markdown"
	case ".yaml", ".yml":
		return "application/x-yaml"
	case ".py":
		return "text/x-python"
	case ".sh", ".bash", ".zsh":
		return "text/x-shellscript"
	}
	if value := mime.TypeByExtension(path.Ext(name)); value != "" {
		return strings.Split(value, ";")[0]
	}
	return "application/octet-stream"
}
func stringField(values map[string]any, key string) string {
	value, ok := values[key]
	if !ok {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(value))
}
func buildManifest(entries []Entry) ([]byte, error) {
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	type item struct {
		Path        string `json:"path"`
		Size        int64  `json:"size"`
		SHA256      string `json:"sha256"`
		ContentType string `json:"contentType"`
	}
	result := make([]item, 0, len(entries))
	for _, entry := range entries {
		result = append(result, item{entry.Path, entry.Size, entry.SHA256, entry.ContentType})
	}
	return json.Marshal(result)
}
