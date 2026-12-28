package manifest

import (
	"slices"
	"testing"
)

func TestTypedKeys(t *testing.T) {
	m, probs := Parse([]byte(`workflow: Orders
steps:
  - name: Start
    type: trigger.manual
  - name: Header
    type: http.request
    with:
      url: https://api.example.com/orders?page=2
      headers: { Accept: application/json, X-Api-Key: example-key, Authorization: "Bearer {{ $env.TOKEN }}" }
  - name: List
    type: http.request
    with:
      url: "https://ana:example-pass@api.example.com/{{ $json.id }}?key=example-key&token={{ $env.TOKEN }}&next=1"
      headers: [{ name: Authorization, value: Bearer example-key }, { name: Cookie, value: "" }]
      query: { access_token: example-key, pageToken: "{{ $json.next }}", max_tokens: "500", q: key }
  - name: Kept
    type: http.request
    connection: Shop
    with:
      url: https://api.example.com/orders
      headers: { X-Auth-Token: "••••••••" }
      body: "https://example.com is where the key is"
`))
	if len(probs) > 0 {
		t.Fatal(probs)
	}
	want := []string{
		`step "Header", headers: X-Api-Key`,
		`step "List", headers: Authorization`,
		`step "List", query: access_token`,
		`step "List", url: the password in the address`,
		`step "List", url: key in the address`,
	}
	if got := m.TypedKeys(); !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}
