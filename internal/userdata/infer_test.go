package userdata

import "testing"

// A table made from rows has a date column for days and moments, unless one of
// the rows has something else there.
func TestDatesMakeDateColumns(t *testing.T) {
	rows := []map[string]any{
		{"due": "2026-12-28", "sent_at": "2026-12-28T10:00:00Z", "maybe": "2026-12-28", "empty": nil, "code": "2026-12"},
		{"due": "", "sent_at": nil, "maybe": "to be agreed", "empty": "2027-01-04", "code": "2027-01"},
	}
	want := map[string]ColumnType{"due": Date, "sent_at": Date, "maybe": Text, "empty": Date, "code": Text}
	got := InferColumns(Table{}, rows)
	if len(got) != len(want) {
		t.Errorf("columns: %+v", got)
	}
	for _, c := range got {
		if c.Type != want[c.Name] {
			t.Errorf("%s: %s, want %s", c.Name, c.Type, want[c.Name])
		}
	}
	for _, r := range rows {
		if _, err := encode(Column{Name: "due", Type: Date}, r["due"]); err != nil {
			t.Error(err)
		}
	}
}
