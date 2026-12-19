package manifest

import "testing"

// An app file can name its project: parsing accepts the key, FileProject
// reads it, and WithProject writes it under the first line.
func TestFilesNameTheirProject(t *testing.T) {
	src := "app: Quotes\nproject: Finance\npages: []\n"
	if _, err := ParseApp([]byte(src)); err != nil {
		t.Fatal(err)
	}
	if got := FileProject([]byte(src)); got != "Finance" {
		t.Fatalf("FileProject = %q", got)
	}
	if got := FileProject([]byte("[not yaml")); got != "" {
		t.Fatalf("FileProject of bad yaml = %q", got)
	}
	if got := string(WithProject([]byte("app: a\npages: []\n"), "Ops: night")); got != "app: a\nproject: 'Ops: night'\npages: []\n" {
		t.Fatalf("WithProject quotes: %q", got)
	}
	if got := string(WithProject([]byte("app: a\n"), "")); got != "app: a\n" {
		t.Fatalf("no project: %q", got)
	}
}
