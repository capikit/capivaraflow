package nodes

import (
	"reflect"
	"testing"
)

func TestKeyValueListTurnsAnObjectIntoPairs(t *testing.T) {
	got := KeyValueList(map[string]any{"day": "Dec 15", "customer": "{{ $json.name }}"})
	want := []any{
		map[string]any{"name": "customer", "value": "{{ $json.name }}"},
		map[string]any{"name": "day", "value": "Dec 15"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v", got)
	}
	list := []any{map[string]any{"name": "a", "value": 1}}
	if !reflect.DeepEqual(KeyValueList(list), list) || KeyValueList(nil) != nil || KeyValueList("x") != "x" {
		t.Fatal("a list or another value must be returned as it is")
	}
}

// A table's columns are often written as {column, value}, and other pairs as
// {field, value} or {key, value}: the list reads the same.
func TestKeyValueListReadsTheOtherWaysOfNamingAPair(t *testing.T) {
	for _, word := range []string{"key", "column", "field"} {
		in := []any{map[string]any{word: "title", "value": "{{ $json.title }}"}, map[string]any{"name": "link", "value": "x"}}
		want := []any{map[string]any{"name": "title", "value": "{{ $json.title }}"}, map[string]any{"name": "link", "value": "x"}}
		if got := KeyValueList(in); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %#v", word, got)
		}
		if _, still := in[0].(map[string]any)[word]; !still {
			t.Errorf("%s: the list given was changed", word)
		}
	}
	// A pair that has a name keeps the other words as they are.
	in := []any{map[string]any{"name": "a", "column": "b", "value": 1}}
	if got := KeyValueList(in); !reflect.DeepEqual(got, in) {
		t.Fatalf("%#v", got)
	}
}
