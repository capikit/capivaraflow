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
