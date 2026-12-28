package api

import (
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// A form of a page, or a service that calls with one, sends its fields
// encoded in the body: they arrive by name, as those of the address do.
func TestWebhookReadsForms(t *testing.T) {
	r := httptest.NewRequest("POST", "/webhook/orders?source=site&tag=x&tag=y", strings.NewReader("name=Ana+Lima&note=a%26b&day=mon&day=tue&empty="))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	got, err := requestData(r)
	if err != nil {
		t.Fatal(err)
	}
	if want := (map[string]any{"name": "Ana Lima", "note": "a&b", "day": []any{"mon", "tue"}, "empty": ""}); !reflect.DeepEqual(got["body"], want) {
		t.Errorf("body = %#v, want %#v", got["body"], want)
	}
	if want := (map[string]any{"source": "site", "tag": []any{"x", "y"}}); !reflect.DeepEqual(got["query"], want) {
		t.Errorf("query = %#v, want %#v", got["query"], want)
	}
}
