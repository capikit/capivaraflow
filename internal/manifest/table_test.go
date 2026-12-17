package manifest

import (
	"reflect"
	"strings"
	"testing"
)

func TestTableFileRoundTrip(t *testing.T) {
	in := Table{Table: "quotes", Project: "Finance", Folder: "Reports/Daily",
		Columns: []TableColumn{{Name: "coin", Type: "text"}, {Name: "price", Type: "number"}}}
	b, err := ExportTable(in)
	if err != nil {
		t.Fatal(err)
	}
	if k, _ := Kind(b); k != "table" {
		t.Fatalf("kind %q of:\n%s", k, b)
	}
	got, err := ParseTable(b)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, in) {
		t.Fatalf("got %+v from:\n%s", got, b)
	}
	// A table in no project writes neither key.
	b, _ = ExportTable(Table{Table: "loose"})
	if strings.Contains(string(b), "project") || strings.Contains(string(b), "folder") {
		t.Fatalf("no project:\n%s", b)
	}
	if _, err := ParseTable([]byte("table: x\nfolder: A\n")); err == nil {
		t.Fatal("folder without project accepted")
	}
	if _, err := ParseTable([]byte("table: x\nprojet: A\n")); err == nil {
		t.Fatal("unknown key accepted")
	}
}
