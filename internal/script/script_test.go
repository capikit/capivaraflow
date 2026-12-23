package script

import (
	"context"
	"testing"
	"time"
)

func TestTemplate(t *testing.T) {
	e := New(time.Second)
	env := &Env{JSON: map[string]any{"name": "Ana", "total": 750, "items": []any{map[string]any{"p": 10}, map[string]any{"p": 200}}},
		Nodes: map[string][]map[string]any{"Pedidos": {{"id": 1}}}}
	cases := map[string]any{
		"Olá {{ $json.name }}!":                           "Olá Ana!",
		"{{ $json.total }}":                               750,
		"{{ $json.total > 500 ? 'VIP' : 'normal' }}":      "VIP",
		"{{ $json.items.filter(i => i.p > 100).length }}": int64(1),
		"{{ $node['Pedidos'].json.id }}":                  int64(1),
		"{{ $('Pedidos').json.id + 1 }}":                  int64(2),
		"{{ $json.missing }}":                             nil,
		"{{ $h.slug('Olá Mundo!') }}":                     "ol-mundo",
	}
	for tpl, want := range cases {
		got, err := e.Template(context.Background(), tpl, env)
		if err != nil {
			t.Fatalf("%s: %v", tpl, err)
		}
		if got != want {
			t.Errorf("%s = %#v (%T), want %#v", tpl, got, got, want)
		}
	}
}

func TestTimeout(t *testing.T) {
	e := New(50 * time.Millisecond)
	_, err := e.Eval(context.Background(), "(() => { while(true){} })()", &Env{})
	if err == nil {
		t.Fatal("expected timeout error")
	}
}

func TestRunCode(t *testing.T) {
	e := New(time.Second)
	out, err := e.RunCode(context.Background(), "return items.map(i => ({json: {v: i.json.v * 2}}))",
		&Env{Items: []map[string]any{{"v": 2}, {"v": 3}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	arr := out.([]any)
	if len(arr) != 2 || arr[1].(map[string]any)["json"].(map[string]any)["v"] != int64(6) {
		t.Fatalf("unexpected %#v", out)
	}
}

// What one expression leaves behind (a global, a changed prototype) is not
// there for the next one, which may belong to another workspace.
func TestExpressionsShareNothing(t *testing.T) {
	e := New(time.Second)
	ctx := context.Background()
	env := &Env{JSON: map[string]any{"secret": "s3"}}
	for _, leak := range []string{`(globalThis.kept = $json.secret, 1)`, `(Array.prototype.kept = $json.secret, 1)`, `(Object.prototype.kept = $json.secret, 1)`} {
		if _, err := e.Eval(ctx, leak, env); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 20; i++ {
		v, err := e.Eval(ctx, `String(typeof kept) + String([].kept) + String(({}).kept)`, &Env{})
		if err != nil || v != "undefinedundefinedundefined" {
			t.Fatalf("an earlier expression's data was read: %v %v", v, err)
		}
	}
}
