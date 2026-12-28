package script

import (
	"context"
	"strings"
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

// What is not a token of a date pattern stays as written, and a date can be
// told on the clock of a time zone: at night "today" is not the same day
// everywhere.
func TestFormatDate(t *testing.T) {
	env := &Env{JSON: map[string]any{"at": "2026-12-26T01:30:00Z"}}
	for expr, want := range map[string]string{
		`{{ $h.formatDate($json.at, "YYYY-MM-01") }}`:                                      "2026-12-01",
		`{{ $h.formatDate($json.at, "DD/MM/YYYY HH:mm:ss") }}`:                             "26/12/2026 01:30:00",
		`{{ $h.formatDate($json.at, "DD/MM 1 Jan HH:mm", "America/Sao_Paulo") }}`:          "25/12 1 Jan 22:30",
		`{{ $h.formatDate($h.addDays($json.at, -7), "YYYY-MM-DD", "America/Sao_Paulo") }}`: "2026-12-18",
		`{{ $h.startOf($json.at, "day", "America/Sao_Paulo") }}`:                           "2026-12-25T00:00:00-03:00",
		`{{ $h.startOf($json.at, "week") }}`:                                               "2026-12-21T00:00:00Z",
		`{{ $h.startOf("2026-12-27", "week") }}`:                                           "2026-12-21T00:00:00Z",
		`{{ $h.startOf($json.at, "month", "UTC") }}`:                                       "2026-12-01T00:00:00Z",
		`{{ $h.startOf($json.at, "year") }}`:                                               "2026-01-01T00:00:00Z",
		// A day with no time, as people type it or as a table hands it over,
		// is that day in every time zone.
		`{{ $h.formatDate("2026-12-01", "DD/MM/YYYY", "America/Sao_Paulo") }}`:        "01/12/2026",
		`{{ $h.formatDate("2026-12-01T00:00:00Z", "YYYY-MM", "America/Sao_Paulo") }}`: "2026-12",
		`{{ $h.formatDate(new Date("2026-12-01"), "DD/MM", "America/Sao_Paulo") }}`:   "01/12",
		`{{ $h.startOf("2026-12-01T00:00:00Z", "month", "America/Sao_Paulo") }}`:      "2026-12-01T00:00:00-03:00",
		`{{ $h.startOf("2026-12-01T00:00:00Z", "day", "Asia/Tokyo") }}`:               "2026-12-01T00:00:00+09:00",
		// Asked for its hour, or written with another offset or as a number, it
		// is a moment.
		`{{ $h.formatDate("2026-12-01T00:00:00Z", "DD/MM HH:mm", "America/Sao_Paulo") }}`: "30/11 21:00",
		`{{ $h.formatDate("2026-12-01T21:00:00-03:00", "DD/MM", "America/Sao_Paulo") }}`:  "01/12",
		`{{ $h.formatDate(Date.UTC(2026, 11, 1), "DD/MM", "America/Sao_Paulo") }}`:        "30/11",
	} {
		if got, err := New(time.Second).Template(context.Background(), expr, env); err != nil || got != want {
			t.Errorf("%s = %v %v, want %s", expr, got, err, want)
		}
	}
	if _, err := New(time.Second).Template(context.Background(), `{{ $h.formatDate($now, "DD", "Nowhere") }}`, env); err == nil || !strings.Contains(err.Error(), "America/Sao_Paulo") {
		t.Errorf("err = %v", err)
	}
	if _, err := New(time.Second).Template(context.Background(), `{{ $h.startOf($now, "quarter") }}`, env); err == nil || !strings.Contains(err.Error(), "day, week, month or year") {
		t.Errorf("err = %v", err)
	}
}

// A date nobody gave is not today, and one that cannot be read is said in
// plain words.
func TestDatesThatAreNotThere(t *testing.T) {
	e := New(time.Second)
	env := &Env{JSON: map[string]any{"empty": " ", "none": nil, "day": "31/12/2026", "typed": "2026-12-31T08:30", "yes": true}}
	for _, expr := range []string{`$h.formatDate($json.gone, "DD/MM/YYYY")`, `$h.formatDate($json.empty, "DD")`, `$h.formatDate($json.none, "DD")`,
		`$h.addDays($json.gone, 7)`, `$h.addHours($json.empty, 7)`, `$h.startOf($json.none, "month")`,
		`$h.formatDate($h.addDays($json.gone, 7), "DD/MM/YYYY")`} {
		if got, err := e.Eval(context.Background(), expr, env); err != nil || got != "" {
			t.Errorf("%s = %v %v, want nothing", expr, got, err)
		}
	}
	for _, expr := range []string{`$h.formatDate($json.day, "DD")`, `$h.addDays($json.yes, 1)`, `$h.startOf(new Date("x"), "day")`} {
		_, err := e.Eval(context.Background(), expr, env)
		if err == nil || !strings.Contains(err.Error(), "}}: cannot parse date ") || !strings.HasSuffix(err.Error(), "write it as 2026-12-31 or 2026-12-31T18:30:00Z") {
			t.Errorf("%s: %v", expr, err)
		}
	}
	if got, err := e.Eval(context.Background(), `$h.formatDate($json.typed, "DD/MM HH:mm")`, env); err != nil || got != "31/12 08:30" {
		t.Errorf("a date and time as a form gives it: %v %v", got, err)
	}
	// Code that has an Error of its own still gets ours.
	if _, err := e.RunCode(context.Background(), `Error = 1; return $h.addDays("x", 1)`, env, nil); err == nil || !strings.Contains(err.Error(), "cannot parse date") {
		t.Errorf("err = %v", err)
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
