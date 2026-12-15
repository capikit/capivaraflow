package ctl

import (
	"reflect"
	"testing"

	"capivaraflow/internal/domain"
)

func TestKeyValues(t *testing.T) {
	got, err := keyValues([]string{"price=5.5", "ok=true", "name=USD", `code="007"`, "tags=[1,2]", "empty="}, false)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"price": 5.5, "ok": true, "name": "USD", "code": "007", "tags": []any{float64(1), float64(2)}, "empty": ""}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v", got)
	}
	if raw, _ := keyValues([]string{"token=123"}, true); raw["token"] != "123" {
		t.Fatalf("raw values must stay text: %#v", raw)
	}
	if _, err := keyValues([]string{"novalue"}, false); err == nil {
		t.Fatal("KEY without = accepted")
	}
}

func TestFolderPath(t *testing.T) {
	fs := []domain.Folder{{ID: "a", Name: "Reports"}, {ID: "b", Name: "Daily", ParentID: "a"}, {ID: "c", Name: "Loop", ParentID: "c"}}
	if p := folderPath(fs, "b"); p != "Reports/Daily" {
		t.Fatalf("path = %q", p)
	}
	if p := folderPath(fs, "c"); p == "" { // a cycle must not hang
		t.Fatal("empty path")
	}
}

func TestInteractionSummary(t *testing.T) {
	q := map[string]any{"kind": "question", "questions": []any{map[string]any{"id": "day", "question": "Which day?"}}}
	if s := interactionSummary(q); s != "day: Which day?" {
		t.Fatalf("summary = %q", s)
	}
	if s := interactionSummary(map[string]any{"kind": "patch", "summary": "Add a step"}); s != "Add a step" {
		t.Fatalf("summary = %q", s)
	}
}
