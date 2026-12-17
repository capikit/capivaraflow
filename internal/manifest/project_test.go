package manifest

import "testing"

// Every infrastructure file and an app file can name its project; parsing
// accepts the key, FileProject reads it, and NormalizeInfra keeps it under
// the first line, where Export writes it.
func TestFilesNameTheirProject(t *testing.T) {
	for _, src := range []string{
		"application: web\nproject: Web shop\nimage: nginx\n",
		"route: shop\nproject: Web shop\nhost: shop.example.com\nto: { app: shop }\n",
		"job: nightly\nproject: Web shop\nimage: busybox\n",
		"image: tools\nproject: Web shop\ndockerfile: |\n  FROM busybox\n",
	} {
		if got := FileProject([]byte(src)); got != "Web shop" {
			t.Fatalf("FileProject(%q) = %q", src, got)
		}
		out, err := NormalizeInfra([]byte(src))
		if err != nil {
			t.Fatalf("%q: %v", src, err)
		}
		again, err := NormalizeInfra(out)
		if err != nil || string(again) != string(out) {
			t.Fatalf("not stable:\n%s\n%s", out, again)
		}
		if FileProject(out) != "Web shop" {
			t.Fatalf("project lost:\n%s", out)
		}
	}
	if _, err := ParseApp([]byte("app: Quotes\nproject: Finance\npages: []\n")); err != nil {
		t.Fatal(err)
	}
	if got := string(WithProject([]byte("job: a\nimage: b\n"), "Ops: night")); got != "job: a\nproject: 'Ops: night'\nimage: b\n" {
		t.Fatalf("WithProject quotes: %q", got)
	}
	if got := string(WithProject([]byte("job: a\n"), "")); got != "job: a\n" {
		t.Fatalf("no project: %q", got)
	}
}
