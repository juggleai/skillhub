package skill

import (
	"archive/zip"
	"bytes"
	"errors"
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
