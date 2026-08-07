package skill

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestExtractZipAndMetadata(t *testing.T) {
	bundle := testZip(t, map[string]string{"root/SKILL.md": "---\nname: Hello Skill\ndescription: Test skill\nversion: 1.2.3\n---\n# Hello", "root/main.py": "print('ok')"})
	pkg, err := ExtractZip(bundle)
	if err != nil {
		t.Fatal(err)
	}
	if pkg.Metadata.Name != "Hello Skill" || Slugify(pkg.Metadata.Name) != "hello-skill" || len(pkg.Entries) != 2 {
		t.Fatalf("unexpected package: %#v", pkg.Metadata)
	}
}
func TestExtractZipRejectsTraversal(t *testing.T) {
	_, err := ExtractZip(testZip(t, map[string]string{"../SKILL.md": "bad"}))
	if !errors.Is(err, ErrInvalidPackage) {
		t.Fatalf("error=%v", err)
	}
}
func TestVersionSort(t *testing.T) {
	a, _ := VersionSort("1.2.3")
	b, _ := VersionSort("1.3.0")
	if a >= b {
		t.Fatalf("version sort %d >= %d", a, b)
	}
}

// TestParseSkillMDVersionPrecision 校验 version 相关错误能给出精确原因，
// 而不是笼统的 "required metadata or semver"。这是发布体验的关键：
// 客户端可据此直接提示用户「version 字段缺失 / 不是合法 semver」。
func TestParseSkillMDVersionPrecision(t *testing.T) {
	cases := []struct {
		name    string
		fm      string
		wantSub string // detail 应包含的子串
	}{
		{
			name:    "missing version",
			fm:      "---\nname: x\ndescription: y\n---\nbody",
			wantSub: "missing required field \"version\"",
		},
		{
			name:    "non-semver version",
			fm:      "---\nname: x\ndescription: y\nversion: latest\n---\nbody",
			wantSub: "invalid \"version\"",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseSkillMD([]byte(tc.fm))
			if err == nil {
				t.Fatalf("expected error, got nil")
			}
			if !errors.Is(err, ErrInvalidPackage) {
				t.Fatalf("error not ErrInvalidPackage: %v", err)
			}
			detail := InvalidPackageDetail(err)
			if !strings.Contains(detail, tc.wantSub) {
				t.Fatalf("detail=%q should contain %q", detail, tc.wantSub)
			}
		})
	}
}

func TestInvalidPackageDetailStripsPrefix(t *testing.T) {
	if got := InvalidPackageDetail(nil); got != "" {
		t.Fatalf("nil err should yield empty detail, got %q", got)
	}
	if got := InvalidPackageDetail(errors.New("unrelated")); got != "" {
		t.Fatalf("unrelated err should yield empty detail, got %q", got)
	}
	// 前缀应被剥离，只保留面向用户的原因。
	err := fmt.Errorf("%w: missing required field \"version\" in SKILL.md frontmatter (expected semver, e.g. 1.0.0)", ErrInvalidPackage)
	if got := InvalidPackageDetail(err); !strings.HasPrefix(got, "missing required field \"version\"") {
		t.Fatalf("detail=%q should start with the reason", got)
	}
}
func testZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for name, content := range files {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = entry.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}
