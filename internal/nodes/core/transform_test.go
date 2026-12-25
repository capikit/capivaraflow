package core

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// fakeCtx runs a node without the engine: parameters are used as given
// (no {{ }} evaluation) and defaults come from the descriptor.
type fakeCtx struct {
	nodes.Context
	desc   nodes.Descriptor
	params map[string]any
	in     map[string][]domain.Item
	cred   map[string]any
}

func (f *fakeCtx) Ctx() context.Context             { return context.Background() }
func (f *fakeCtx) Inputs() map[string][]domain.Item { return f.in }
func (f *fakeCtx) Input() []domain.Item             { return f.in["main"] }
func (f *fakeCtx) Log(string, ...any)               {}
func (f *fakeCtx) Credential() (string, map[string]any, error) {
	if f.cred == nil {
		return "", nil, nil
	}
	return "secretKey", f.cred, nil
}
func (f *fakeCtx) Raw(name string) any {
	if v, ok := f.params[name]; ok {
		return v
	}
	for _, p := range f.desc.Params {
		if p.Name == name {
			return p.Default
		}
	}
	return nil
}
func (f *fakeCtx) Param(name string, _ int) (any, error) { return f.Raw(name), nil }
func (f *fakeCtx) String(name string, i int) (string, error) {
	v, _ := f.Param(name, i)
	return stringValue(v), nil
}
func (f *fakeCtx) Number(name string, i int) (float64, error) {
	v, _ := f.Param(name, i)
	n, _ := toFloat(v)
	return n, nil
}
func (f *fakeCtx) Bool(name string, i int) (bool, error) {
	v, _ := f.Param(name, i)
	return nodes.Truthy(v), nil
}

func node(t *testing.T, typ string) nodes.Node {
	t.Helper()
	for _, n := range All() {
		if n.Descriptor().Type == typ {
			return n
		}
	}
	t.Fatalf("no node %s", typ)
	return nil
}

func run(t *testing.T, typ string, params map[string]any, in ...domain.Item) nodes.Result {
	t.Helper()
	return runInputs(t, typ, params, map[string][]domain.Item{"main": in}, nil)
}

func runInputs(t *testing.T, typ string, params map[string]any, in map[string][]domain.Item, cred map[string]any) nodes.Result {
	t.Helper()
	n := node(t, typ)
	res, err := n.Execute(&fakeCtx{desc: n.Descriptor(), params: params, in: in, cred: cred})
	if err != nil {
		t.Fatalf("%s: %v", typ, err)
	}
	return res
}

func runErr(typ string, params map[string]any, in ...domain.Item) error {
	for _, n := range All() {
		if n.Descriptor().Type == typ {
			_, err := n.Execute(&fakeCtx{desc: n.Descriptor(), params: params, in: map[string][]domain.Item{"main": in}})
			return err
		}
	}
	return nil
}

// js compares through JSON, so int and float64 numbers match.
func js(v any) string {
	b, _ := json.Marshal(normalize(v))
	return string(b)
}

func eq(t *testing.T, name string, got, want any) {
	t.Helper()
	if js(got) != js(want) {
		t.Errorf("%s:\n got  %s\n want %s", name, js(got), js(want))
	}
}

func TestDescriptorsAreComplete(t *testing.T) {
	seen := map[string]bool{}
	for _, n := range transform() {
		d := n.Descriptor()
		if seen[d.Type] {
			t.Errorf("duplicate type %s", d.Type)
		}
		seen[d.Type] = true
		if d.DisplayName == "" || d.Description == "" || d.Icon == "" || d.AgentHints == "" || d.Category != "data" {
			t.Errorf("%s: missing display name, description, icon, hints or data category", d.Type)
		}
		names := map[string]bool{}
		for _, p := range d.Params {
			if names[p.Name] {
				t.Errorf("%s: duplicate param %s", d.Type, p.Name)
			}
			names[p.Name] = true
		}
		for _, p := range d.Params {
			for dep := range p.ShowIf {
				if !names[dep] {
					t.Errorf("%s.%s: showIf on unknown param %s", d.Type, p.Name, dep)
				}
			}
		}
	}
}

func TestSplitList(t *testing.T) {
	order := domain.Item{"id": 1, "lines": []any{map[string]any{"sku": "a"}, map[string]any{"sku": "b"}}}
	cases := []struct {
		name   string
		params map[string]any
		in     []domain.Item
		want   any
	}{
		{"element", map[string]any{"field": "lines"}, []domain.Item{order}, []any{map[string]any{"sku": "a"}, map[string]any{"sku": "b"}}},
		{"keep with index", map[string]any{"field": "lines", "shape": "keep", "indexField": "n"}, []domain.Item{order}, []any{
			map[string]any{"id": 1, "lines": map[string]any{"sku": "a"}, "n": 0}, map[string]any{"id": 1, "lines": map[string]any{"sku": "b"}, "n": 1}}},
		{"only named", map[string]any{"field": "tags", "shape": "only", "elementField": "tag"}, []domain.Item{{"tags": []any{"x", "y"}}},
			[]any{map[string]any{"tag": "x"}, map[string]any{"tag": "y"}}},
		{"scalars", map[string]any{"field": "tags"}, []domain.Item{{"tags": []any{"x"}}}, []any{map[string]any{"value": "x"}}},
		{"empty dropped", map[string]any{"field": "tags"}, []domain.Item{{"tags": []any{}}}, []any{}},
		{"empty kept", map[string]any{"field": "tags", "keepEmpty": true}, []domain.Item{{"id": 2, "tags": []any{}}}, []any{map[string]any{"id": 2}}},
	}
	for _, tc := range cases {
		eq(t, tc.name, run(t, "core.splitOut", tc.params, tc.in...)["main"], tc.want)
	}
	if _, ok := order["lines"]; !ok {
		t.Error("input item was changed")
	}
}

func TestSummarize(t *testing.T) {
	sales := []domain.Item{
		{"c": "ana", "total": 10.0, "tag": "x"}, {"c": "bob", "total": 5}, {"c": "ana", "total": "2.5", "tag": "y"}, {"c": "ana", "total": nil, "tag": "x"},
	}
	cases := []struct {
		name   string
		params map[string]any
		want   any
	}{
		{"default count, one group", map[string]any{}, []any{map[string]any{"count": 4}}},
		{"by customer", map[string]any{"groupBy": "c", "aggregations": []any{
			map[string]any{"operation": "sum", "field": "total"},
			map[string]any{"operation": "count", "field": "total", "output": "paid"},
			map[string]any{"operation": "average", "field": "total"},
			map[string]any{"operation": "countUnique", "field": "tag"},
			map[string]any{"operation": "concat", "field": "tag", "separator": "|"},
			map[string]any{"operation": "max", "field": "total"},
		}}, []any{
			map[string]any{"c": "ana", "sum_total": 12.5, "paid": 2, "average_total": 6.25, "countUnique_tag": 2, "concat_tag": "x|y|x", "max_total": 10},
			map[string]any{"c": "bob", "sum_total": 5, "paid": 1, "average_total": 5, "countUnique_tag": 0, "concat_tag": "", "max_total": 5},
		}},
		{"lists", map[string]any{"groupBy": "c", "aggregations": []any{
			map[string]any{"operation": "listUnique", "field": "tag", "output": "tags"},
			map[string]any{"operation": "first", "field": "total"}, map[string]any{"operation": "last", "field": "total"},
		}}, []any{
			map[string]any{"c": "ana", "tags": []any{"x", "y"}, "first_total": 10, "last_total": "2.5"},
			map[string]any{"c": "bob", "tags": []any{}, "first_total": 5, "last_total": 5},
		}},
	}
	for _, tc := range cases {
		eq(t, tc.name, run(t, "core.summarize", tc.params, sales...)["main"], tc.want)
	}
	if err := runErr("core.summarize", map[string]any{"aggregations": []any{map[string]any{"operation": "sum", "field": "c"}}}, sales...); err == nil {
		t.Error("sum of text should fail")
	}
}

func TestDedupe(t *testing.T) {
	in := []domain.Item{{"id": 1, "email": "A@x.io"}, {"id": 2, "email": "b@x.io"}, {"id": 3, "email": "a@x.io"}, {"id": 1, "email": "A@x.io"}}
	cases := []struct {
		name         string
		params       map[string]any
		kept, dupIDs []float64
	}{
		{"all fields", map[string]any{}, []float64{1, 2, 3}, []float64{1}},
		{"by email ignoring case", map[string]any{"compare": "fields", "fields": "email", "ignoreCase": true}, []float64{1, 2}, []float64{3, 1}},
		{"keep last", map[string]any{"compare": "fields", "fields": "email", "ignoreCase": true, "keep": "last"}, []float64{2, 1}, []float64{1, 3}},
		{"except id", map[string]any{"compare": "except", "fields": "id"}, []float64{1, 2, 3}, []float64{1}},
	}
	ids := func(items []domain.Item) []float64 {
		out := []float64{}
		for _, it := range items {
			f, _ := toFloat(it["id"])
			out = append(out, f)
		}
		return out
	}
	for _, tc := range cases {
		res := run(t, "core.dedupe", tc.params, in...)
		eq(t, tc.name+" kept", ids(res["main"]), tc.kept)
		eq(t, tc.name+" duplicates", ids(res["duplicates"]), tc.dupIDs)
	}
}

func TestRename(t *testing.T) {
	in := domain.Item{"first_name": "Ana", "addr": map[string]any{"zip": "1", "col_x": 1}, "col_a": 1}
	cases := []struct {
		name   string
		params map[string]any
		want   any
	}{
		{"list with paths", map[string]any{"renames": []any{
			map[string]any{"from": "first_name", "to": "name"}, map[string]any{"from": "addr.zip", "to": "zipCode"}, map[string]any{"from": "missing", "to": "x"}}},
			[]any{map[string]any{"name": "Ana", "addr": map[string]any{"col_x": 1}, "zipCode": "1", "col_a": 1}}},
		{"pattern top level", map[string]any{"useRegex": true, "pattern": "^col_(.*)$", "replacement": "c_$1"},
			[]any{map[string]any{"first_name": "Ana", "addr": map[string]any{"zip": "1", "col_x": 1}, "c_a": 1}}},
		{"pattern deep", map[string]any{"useRegex": true, "pattern": "^col_", "replacement": "", "deep": true},
			[]any{map[string]any{"first_name": "Ana", "addr": map[string]any{"zip": "1", "x": 1}, "a": 1}}},
	}
	for _, tc := range cases {
		eq(t, tc.name, run(t, "core.rename", tc.params, in)["main"], tc.want)
	}
	eq(t, "input unchanged", in["addr"], map[string]any{"zip": "1", "col_x": 1})
}

func TestCompare(t *testing.T) {
	a := []domain.Item{{"id": 1, "p": 10, "at": "x"}, {"id": 2, "p": 20, "m": map[string]any{"c": "rio"}}, {"id": 3, "p": 30}}
	b := []domain.Item{{"code": 2, "p": 20, "m": map[string]any{"c": "sp"}}, {"code": 1, "p": 10, "at": "y"}, {"code": 4}}
	b2 := []domain.Item{{"id": 2, "p": 20, "m": map[string]any{"c": "sp"}}, {"id": 1, "p": 10, "at": "y"}, {"id": 4}}
	cases := []struct {
		name   string
		params map[string]any
		b      []domain.Item
		want   map[string]any
	}{
		{"all fields", map[string]any{"keyA": "id"}, b2, map[string]any{
			"onlyA": []any{a[2]}, "onlyB": []any{b2[2]}, "same": []any{},
			"different": []any{
				map[string]any{"id": 1, "a": a[0], "b": b2[1], "changed": []any{"at"}},
				map[string]any{"id": 2, "a": a[1], "b": b2[0], "changed": []any{"m.c"}}}}},
		{"except field, other key, output a", map[string]any{"keyA": "id", "keyB": "code", "compare": "except", "fields": "at, id, code", "different": "a"}, b, map[string]any{
			"onlyA": []any{a[2]}, "onlyB": []any{b[2]}, "same": []any{a[0]},
			"different": []any{map[string]any{"id": 2, "p": 20, "m": map[string]any{"c": "rio"}, "changed": []any{"m.c"}}}}},
		{"chosen fields", map[string]any{"keyA": "id", "compare": "fields", "fields": "p"}, b2, map[string]any{
			"onlyA": []any{a[2]}, "onlyB": []any{b2[2]}, "same": []any{a[0], a[1]}, "different": []any{}}},
	}
	for _, tc := range cases {
		res := runInputs(t, "core.compare", tc.params, map[string][]domain.Item{"a": a, "b": tc.b}, nil)
		for port, want := range tc.want {
			eq(t, tc.name+" "+port, res[port], want)
		}
	}
	loose := runInputs(t, "core.compare", map[string]any{"keyA": "id", "looseTypes": true},
		map[string][]domain.Item{"a": {{"id": 1, "v": 2}}, "b": {{"id": "1", "v": "2"}}}, nil)
	eq(t, "loose same", len(loose["same"]), 1)
}

func TestDatetime(t *testing.T) {
	cases := []struct {
		name   string
		params map[string]any
		field  string
		want   any
	}{
		{"parse auto iso to date", map[string]any{"operation": "format", "value": "2026-03-01T14:30:00Z", "format": "date"}, "date", "2026-03-01"},
		{"custom in and out", map[string]any{"operation": "parse", "value": "01/03/2026 09:05", "inputFormat": "custom", "inputPattern": "DD/MM/YYYY HH:mm",
			"format": "custom", "pattern": "YYYY-MM-DD[T]HH:mm dddd"}, "date", "2026-03-01T09:05 Sunday"},
		{"unix ms auto", map[string]any{"operation": "format", "value": 1772375400000.0}, "date", "2026-03-01T14:30:00Z"},
		{"unix seconds text", map[string]any{"operation": "format", "value": "1772375400", "format": "unix"}, "date", 1772375400},
		{"timezone output", map[string]any{"operation": "format", "value": "2026-03-01T14:30:00Z", "timezone": "America/Sao_Paulo", "format": "datetime"}, "date", "2026-03-01 11:30:00"},
		{"naive in timezone", map[string]any{"operation": "format", "value": "2026-03-01 08:00", "timezone": "America/Sao_Paulo", "format": "iso"}, "date", "2026-03-01T08:00:00-03:00"},
		{"add months", map[string]any{"operation": "add", "value": "2026-01-31", "amount": 1, "unit": "months", "format": "date"}, "date", "2026-03-03"},
		{"subtract days", map[string]any{"operation": "subtract", "value": "2026-03-01", "amount": 2, "unit": "days", "format": "date"}, "date", "2026-02-27"},
		{"diff days", map[string]any{"operation": "diff", "value": "2026-03-01", "value2": "2026-03-11T12:00:00Z", "unit": "days"}, "difference", 10},
		{"diff hours exact", map[string]any{"operation": "diff", "value": "2026-03-01", "value2": "2026-03-01T01:30:00Z", "unit": "hours", "wholeUnits": false}, "difference", 1.5},
		{"diff months", map[string]any{"operation": "diff", "value": "2026-01-31", "value2": "2026-03-30", "unit": "months"}, "difference", 1},
		{"start of week", map[string]any{"operation": "startOf", "value": "2026-03-05T10:00:00Z", "period": "week", "format": "date"}, "date", "2026-03-02"},
		{"start of week sunday", map[string]any{"operation": "startOf", "value": "2026-03-05T10:00:00Z", "period": "week", "weekStart": "sunday", "format": "date"}, "date", "2026-03-01"},
		{"end of month", map[string]any{"operation": "endOf", "value": "2026-02-10", "period": "month", "format": "datetime"}, "date", "2026-02-28 23:59:59"},
		{"start of quarter", map[string]any{"operation": "startOf", "value": "2026-08-10", "period": "quarter", "format": "date"}, "date", "2026-07-01"},
		{"convert", map[string]any{"operation": "convert", "value": "2026-07-01T12:00:00Z", "toTimezone": "Europe/Lisbon", "format": "iso"}, "date", "2026-07-01T13:00:00+01:00"},
		{"extract weekday", map[string]any{"operation": "extract", "value": "2026-03-01", "part": "weekday"}, "weekday", 7},
		{"extract month name to field", map[string]any{"operation": "extract", "value": "2026-03-01", "part": "monthName", "output": "m"}, "m", "March"},
		// A day with no time, as a table hands it over, is that day on every
		// clock; asked for its hour it is a moment.
		{"day in a time zone", map[string]any{"operation": "format", "value": "2026-12-01T00:00:00Z", "timezone": "America/Sao_Paulo", "format": "date"}, "date", "2026-12-01"},
		{"day in a pattern", map[string]any{"operation": "format", "value": "2026-12-01T00:00:00Z", "timezone": "America/Sao_Paulo", "format": "custom", "pattern": "DD/MM/YYYY"}, "date", "01/12/2026"},
		{"its month", map[string]any{"operation": "extract", "value": "2026-12-01T00:00:00Z", "timezone": "America/Sao_Paulo", "part": "month"}, "month", 12},
		{"days after it", map[string]any{"operation": "add", "value": "2026-12-01T00:00:00Z", "amount": 30, "unit": "days", "timezone": "America/Sao_Paulo", "format": "date"}, "date", "2026-12-31"},
		{"where its month begins", map[string]any{"operation": "startOf", "value": "2026-12-01T00:00:00Z", "period": "month", "timezone": "America/Sao_Paulo"}, "date", "2026-12-01T00:00:00-03:00"},
		{"its hour", map[string]any{"operation": "extract", "value": "2026-12-01T00:00:00Z", "timezone": "America/Sao_Paulo", "part": "hour"}, "hour", 21},
		{"with a time", map[string]any{"operation": "format", "value": "2026-12-01T00:00:00Z", "timezone": "America/Sao_Paulo", "format": "datetime"}, "date", "2026-11-30 21:00:00"},
		{"an hour in a pattern", map[string]any{"operation": "format", "value": "2026-12-01T00:00:00Z", "timezone": "America/Sao_Paulo", "format": "custom", "pattern": "DD/MM HH:mm"}, "date", "30/11 21:00"},
		{"moved to another clock", map[string]any{"operation": "convert", "value": "2026-12-01T00:00:00Z", "toTimezone": "America/Sao_Paulo"}, "date", "2026-11-30T21:00:00-03:00"},
		{"rfc1123 input", map[string]any{"operation": "format", "value": "Sun, 01 Mar 2026 14:30:00 +0000", "format": "date"}, "date", "2026-03-01"},
	}
	for _, tc := range cases {
		res := run(t, "core.datetime", tc.params, domain.Item{"keep": true})
		it := res["main"][0]
		eq(t, tc.name, it[tc.field], tc.want)
		if it["keep"] != true {
			t.Errorf("%s: lost input fields", tc.name)
		}
	}
	now := run(t, "core.datetime", map[string]any{"operation": "now", "format": "unix"})["main"][0]["now"]
	if n, _ := toFloat(now); time.Since(time.Unix(int64(n), 0)) > time.Minute {
		t.Errorf("now = %v", now)
	}
	for _, p := range []map[string]any{
		{"operation": "format", "value": "not a date"},
		{"operation": "format", "value": "2026-01-01", "timezone": "Mars/Base"},
		{"operation": "add", "value": "2026-01-01", "amount": 1.5, "unit": "months"},
	} {
		if err := runErr("core.datetime", p, domain.Item{}); err == nil {
			t.Errorf("%v: expected an error", p)
		}
	}
}

// A schedule hands over the moment on its own clock, and a test of the
// workflow gets the same fields a real run gets.
func TestScheduleItem(t *testing.T) {
	at := time.Date(2026, 12, 2, 0, 0, 30, 0, time.UTC) // 9 in the evening of the 1st in São Paulo
	eq(t, "on its clock", ScheduleItem(at, "America/Sao_Paulo")["scheduledFor"], "2026-12-01T21:00:00-03:00")
	eq(t, "its second", ScheduleItem(at, "America/Sao_Paulo")["timestamp"], "2026-12-01T21:00:30-03:00")
	eq(t, "no time zone", ScheduleItem(at, "")["scheduledFor"], "2026-12-02T00:00:00Z")
	eq(t, "a time zone nobody knows", ScheduleItem(at, "Mars/Base")["scheduledFor"], "2026-12-02T00:00:00Z")
	got := run(t, "trigger.schedule", map[string]any{"timezone": "Asia/Tokyo"}, domain.Item{})["main"][0]
	if s, _ := got["scheduledFor"].(string); !strings.HasSuffix(s, ":00+09:00") || got["timestamp"] == nil {
		t.Errorf("a test got %v", got)
	}
	given := run(t, "trigger.schedule", nil, domain.Item{"scheduledFor": "2026-12-01T21:00:00-03:00"})["main"][0]
	eq(t, "what the schedule wrote", given["scheduledFor"], "2026-12-01T21:00:00-03:00")
}

// A spreadsheet of any country is read without a word about how it is
// written, in text and in a file.
func TestCSVFindsItsSeparator(t *testing.T) {
	brazil := "\ufeffvendedor;valor;nota\nAna;1.234,50;7\nBruno;980;sem nota\n;;NaN\n"
	want := []domain.Item{
		{"vendedor": "Ana", "valor": 1234.5, "nota": 7.0},
		{"vendedor": "Bruno", "valor": 980.0, "nota": "sem nota"},
		{"vendedor": "", "valor": "", "nota": "NaN"},
	}
	got := run(t, "core.csv", map[string]any{"parseNumbers": true}, domain.Item{"data": brazil})["main"]
	if !reflect.DeepEqual(got, want) {
		t.Errorf("text: %v", got)
	}
	file := domain.Item{"file": map[string]any{"fileName": "v.csv", "mimeType": "text/csv", "data": base64.StdEncoding.EncodeToString([]byte(brazil))}}
	if got = run(t, "core.fileRead", map[string]any{"as": "csv", "parseNumbers": true}, file)["main"]; !reflect.DeepEqual(got, want) {
		t.Errorf("file: %v", got)
	}
	// Set by hand it is that one, and what is not asked for stays text.
	got = run(t, "core.csv", map[string]any{"delimiter": ","}, domain.Item{"data": "a;b\n1,5;2\n"})["main"]
	eq(t, "by hand", got[0], domain.Item{"a;b": "1", "column2": "5;2"})
	eq(t, "written with commas", run(t, "core.csv", map[string]any{"operation": "build"}, domain.Item{"a": 1, "b": "x"})["main"][0]["csv"], "a,b\n1,x\n")
}

func TestCrypto(t *testing.T) {
	cases := []struct {
		name   string
		params map[string]any
		field  string
		want   string
	}{
		{"sha256 hex", map[string]any{"operation": "hash", "value": "abc"}, "hash", "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"},
		{"md5", map[string]any{"operation": "hash", "value": "abc", "algorithm": "md5"}, "hash", "900150983cd24fb0d6963f7d28e17f72"},
		{"sha1 base64", map[string]any{"operation": "hash", "value": "abc", "algorithm": "sha1", "encoding": "base64"}, "hash", "qZk+NkcGgWq6PiVxeFDCbJzQ2J0="},
		{"hmac", map[string]any{"operation": "hmac", "value": "The quick brown fox jumps over the lazy dog", "secret": "key"}, "hmac",
			"f7bc83f430538424b13298e6aa6fb143ef4d59a14946175997479dbc2d1a3cd8"},
		{"base64", map[string]any{"operation": "base64Encode", "value": "hi?>"}, "result", "aGk/Pg=="},
		{"base64 url", map[string]any{"operation": "base64Encode", "value": "hi?>", "variant": "url"}, "result", "aGk_Pg"},
		{"base64 decode any", map[string]any{"operation": "base64Decode", "value": "aGk_Pg"}, "result", "hi?>"},
		{"url component", map[string]any{"operation": "urlEncode", "value": "a b&c"}, "result", "a%20b%26c"},
		{"url form", map[string]any{"operation": "urlEncode", "value": "a b", "urlMode": "form"}, "result", "a+b"},
		{"url decode", map[string]any{"operation": "urlDecode", "value": "a+b%26"}, "result", "a b&"},
		{"hex", map[string]any{"operation": "hexEncode", "value": "hi", "output": "h"}, "h", "6869"},
	}
	for _, tc := range cases {
		eq(t, tc.name, run(t, "core.crypto", tc.params, domain.Item{})["main"][0][tc.field], tc.want)
	}
	// The connection's secret wins over the parameter.
	res := runInputs(t, "core.crypto", map[string]any{"operation": "hmac", "value": "The quick brown fox jumps over the lazy dog", "secret": "other"},
		map[string][]domain.Item{"main": {{}}}, map[string]any{"secret": "key"})
	eq(t, "hmac from connection", res["main"][0]["hmac"], "f7bc83f430538424b13298e6aa6fb143ef4d59a14946175997479dbc2d1a3cd8")
	r := run(t, "core.crypto", map[string]any{"operation": "random", "length": 40, "charset": "hex"}, domain.Item{})["main"][0]["random"].(string)
	if len(r) != 40 || strings.Trim(r, "0123456789abcdef") != "" {
		t.Errorf("random = %q", r)
	}
	if u := run(t, "core.crypto", map[string]any{"operation": "uuid"})["main"][0]["uuid"].(string); len(u) != 36 {
		t.Errorf("uuid = %q", u)
	}
	if err := runErr("core.crypto", map[string]any{"operation": "hmac", "value": "x"}, domain.Item{}); err == nil {
		t.Error("hmac without a secret should fail")
	}
}

func TestJWT(t *testing.T) {
	signed := run(t, "core.jwt", map[string]any{"payload": map[string]any{"sub": "42"}, "secret": "s3cret"}, domain.Item{})["main"][0]
	tok := signed["token"].(string)
	cases := []struct {
		name   string
		params map[string]any
		port   string
	}{
		{"valid", map[string]any{"operation": "verify", "token": "Bearer " + tok, "secret": "s3cret"}, "main"},
		{"wrong secret", map[string]any{"operation": "verify", "token": tok, "secret": "nope"}, "invalid"},
		{"wrong algorithm", map[string]any{"operation": "verify", "token": tok, "secret": "s3cret", "algorithm": "HS512"}, "invalid"},
		{"decode", map[string]any{"operation": "decode", "token": tok}, "main"},
	}
	for _, tc := range cases {
		res := run(t, "core.jwt", tc.params, domain.Item{})
		if len(res[tc.port]) != 1 {
			t.Fatalf("%s: expected one item on %s, got %v", tc.name, tc.port, res)
		}
		if tc.port == "main" {
			eq(t, tc.name+" sub", res["main"][0]["claims"].(map[string]any)["sub"], "42")
		}
	}
	expired, _ := jwtEncode("HS256", "k", map[string]any{"exp": time.Now().Add(-time.Hour).Unix()})
	if _, err := jwtVerify(expired, "HS256", "k", time.Now(), 30*time.Second); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Errorf("expired token: %v", err)
	}
	// Known token from RFC 7519-style example, signed with "secret".
	known := "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIiwibmFtZSI6IkpvaG4gRG9lIiwiaWF0IjoxNTE2MjM5MDIyfQ.SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c"
	if c, err := jwtVerify(known, "HS256", "your-256-bit-secret", time.Now(), 0); err != nil || c["name"] != "John Doe" {
		t.Errorf("known token: %v %v", c, err)
	}
}

func TestHTML(t *testing.T) {
	page := `<html><head><title>T</title><style>p{}</style></head><body><h1 class="t"> Hello
	 world </h1><p>One <b>two</b></p><ul><li><a href="/a">A</a></li><li><a href="/b">B</a></li></ul><script>x()</script></body></html>`
	cases := []struct {
		name   string
		params map[string]any
		want   map[string]any
	}{
		{"extract", map[string]any{"extractions": []any{
			map[string]any{"name": "title", "selector": "h1.t"},
			map[string]any{"name": "links", "selector": "a[href]", "value": "attribute", "attribute": "href", "all": true},
			map[string]any{"name": "p", "selector": "p", "value": "html"},
			map[string]any{"name": "none", "selector": ".missing"},
		}, "keepInput": false}, map[string]any{"title": "Hello world", "links": []any{"/a", "/b"}, "p": "One <b>two</b>", "none": nil}},
		{"text", map[string]any{"operation": "text", "keepInput": false}, map[string]any{"text": "T\n\nHello world\n\nOne two\n\n- A\n- B"}},
		{"text inside", map[string]any{"operation": "text", "selector": "ul", "output": "list", "keepInput": false}, map[string]any{"list": "- A\n- B"}},
	}
	for _, tc := range cases {
		eq(t, tc.name, run(t, "core.html", tc.params, domain.Item{"data": page})["main"][0], tc.want)
	}
	if err := runErr("core.html", map[string]any{"extractions": []any{map[string]any{"name": "x", "selector": "a[["}}}, domain.Item{}); err == nil {
		t.Error("bad selector should fail")
	}
}

func TestXML(t *testing.T) {
	src := `<?xml version="1.0"?><order id="7"><item>a</item><item>b</item><note lang="en">hi</note><empty/></order>`
	obj := map[string]any{"order": map[string]any{"@id": "7", "item": []any{"a", "b"}, "note": map[string]any{"@lang": "en", "#text": "hi"}, "empty": ""}}
	res := run(t, "core.xml", map[string]any{}, domain.Item{"data": src})["main"][0]
	eq(t, "to object", res["data"], obj)
	always := run(t, "core.xml", map[string]any{"alwaysList": true, "output": "o"}, domain.Item{"data": `<r><a>1</a></r>`})["main"][0]
	eq(t, "always list", always["o"], map[string]any{"r": map[string]any{"a": []any{"1"}}})
	back := run(t, "core.xml", map[string]any{"operation": "toXml", "field": "o", "indent": false, "declaration": false}, domain.Item{"o": obj})["main"][0]
	want := `<order id="7"><empty></empty><item>a</item><item>b</item><note lang="en">hi</note></order>`
	got := strings.ReplaceAll(back["xml"].(string), "<empty/>", "<empty></empty>")
	eq(t, "to xml", got, want)
	again := run(t, "core.xml", map[string]any{"field": "xml"}, domain.Item{"xml": back["xml"]})["main"][0]
	eq(t, "round trip", again["xml"], obj)
	if err := runErr("core.xml", map[string]any{}, domain.Item{"data": "just text"}); err == nil {
		t.Error("text without elements should fail")
	}
}

func TestMarkdown(t *testing.T) {
	html := run(t, "core.markdown", map[string]any{}, domain.Item{"text": "# Title\n\nSome **bold** and <i>raw</i>.\n\n| a | b |\n|---|---|\n| 1 | 2 |"})["main"][0]["html"].(string)
	for _, want := range []string{"<h1>Title</h1>", "<strong>bold</strong>", "<table>", "<td>1</td>"} {
		if !strings.Contains(html, want) {
			t.Errorf("markdown to html: %q lacks %q", html, want)
		}
	}
	if strings.Contains(html, "<i>raw</i>") {
		t.Error("raw HTML kept without allowHtml")
	}
	md := run(t, "core.markdown", map[string]any{"operation": "toMarkdown", "field": "h"}, domain.Item{
		"h": `<h2>Hi</h2><p>A <a href="https://x.io">link</a> and <strong>b</strong> <code>c</code>.</p><ul><li>one</li><li>two</li></ul><ol><li>x</li></ol><blockquote><p>q</p></blockquote><pre><code>go run
</code></pre>`})["main"][0]["markdown"]
	eq(t, "html to markdown", md, "## Hi\n\nA [link](https://x.io) and **b** `c`.\n\n- one\n- two\n\n1. x\n\n> q\n\n```\ngo run\n```")
}

func TestCSV(t *testing.T) {
	rows := run(t, "core.csv", map[string]any{"delimiter": ";", "parseNumbers": true}, domain.Item{"data": "\ufeffname;qty\nAna;2\n\"B; c\";x\n"})["main"]
	eq(t, "parse", rows, []any{map[string]any{"name": "Ana", "qty": 2}, map[string]any{"name": "B; c", "qty": "x"}})
	noHeader := run(t, "core.csv", map[string]any{"header": false, "delimiter": "tab"}, domain.Item{"data": "a\tb"})["main"]
	eq(t, "no header", noHeader, []any{map[string]any{"column1": "a", "column2": "b"}})
	built := run(t, "core.csv", map[string]any{"operation": "build"}, domain.Item{"b": 1, "a": "x,y"}, domain.Item{"a": "z", "c": map[string]any{"k": 1}})["main"]
	eq(t, "build", built, []any{map[string]any{"csv": "a,b,c\n\"x,y\",1,\nz,,\"{\"\"k\"\":1}\"\n", "count": 2}})
	cols := run(t, "core.csv", map[string]any{"operation": "build", "columns": "c.k, a", "header": false}, domain.Item{"a": "z", "c": map[string]any{"k": 1.5}})["main"]
	eq(t, "columns", cols[0]["csv"], "1.5,z\n")
	if err := runErr("core.csv", map[string]any{"delimiter": "ab"}, domain.Item{}); err == nil {
		t.Error("two-character separator should fail")
	}
}

func TestJSONNode(t *testing.T) {
	cases := []struct {
		name   string
		params map[string]any
		in     domain.Item
		want   any
	}{
		{"parse replaces", map[string]any{}, domain.Item{"data": `{"a":1}`}, []any{map[string]any{"data": map[string]any{"a": 1}}}},
		{"parse merge", map[string]any{"merge": true}, domain.Item{"id": 1, "data": `{"a":1}`}, []any{map[string]any{"id": 1, "a": 1}}},
		{"parse split", map[string]any{"splitLists": true, "output": "row"}, domain.Item{"data": `[1,2]`}, []any{
			map[string]any{"data": "[1,2]", "row": 1}, map[string]any{"data": "[1,2]", "row": 2}}},
		{"stringify item", map[string]any{"operation": "stringify", "field": ""}, domain.Item{"a": 1}, []any{map[string]any{"a": 1, "json": `{"a":1}`}}},
		{"stringify pretty", map[string]any{"operation": "stringify", "field": "x", "pretty": true, "output": "s"}, domain.Item{"x": []any{1}}, []any{
			map[string]any{"x": []any{1}, "s": "[\n  1\n]"}}},
	}
	for _, tc := range cases {
		eq(t, tc.name, run(t, "core.json", tc.params, tc.in)["main"], tc.want)
	}
	if err := runErr("core.json", map[string]any{}, domain.Item{"data": "{bad"}); err == nil {
		t.Error("bad JSON should fail")
	}
}

func TestFiles(t *testing.T) {
	items := []domain.Item{{"name": "Ana", "qty": 2}, {"name": "Bob", "qty": 1}}
	cases := []struct {
		name     string
		params   map[string]any
		in       []domain.Item
		fileName string
		mime     string
		content  string
	}{
		{"csv of all", map[string]any{"format": "csv", "scope": "all", "fileName": "o.csv"}, items, "o.csv", "text/csv; charset=utf-8", "name,qty\nAna,2\nBob,1\n"},
		{"json per item", map[string]any{"format": "json", "pretty": false}, items[:1], "file.json", "application/json", `{"name":"Ana","qty":2}`},
		{"text field", map[string]any{"format": "text", "field": "name", "mimeType": "text/x-name"}, items[:1], "file.txt", "text/x-name", "Ana"},
		{"json all", map[string]any{"format": "json", "scope": "all", "field": "qty", "pretty": false}, items, "file.json", "application/json", `[2,1]`},
	}
	for _, tc := range cases {
		res := run(t, "core.fileMake", tc.params, tc.in...)["main"]
		f := res[0]["file"].(map[string]any)
		data, name, mt, err := ReadFile(f)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		eq(t, tc.name, []any{name, mt, string(data), f["size"]}, []any{tc.fileName, tc.mime, tc.content, len(tc.content)})
	}
	file := NewFile("x.csv", "", []byte("a,b\n1,2\n"))
	eq(t, "mime from name", file["mimeType"], "text/csv; charset=utf-8")
	rows := run(t, "core.fileRead", map[string]any{"as": "csv", "parseNumbers": true}, domain.Item{"file": file})["main"]
	eq(t, "read csv", rows, []any{map[string]any{"a": 1, "b": 2}})
	txt := run(t, "core.fileRead", map[string]any{}, domain.Item{"file": file})["main"][0]
	eq(t, "read text", txt["text"], "a,b\n1,2\n")
	j := run(t, "core.fileRead", map[string]any{"as": "json", "output": "o"}, domain.Item{"file": NewFile("a.json", "", []byte(`{"k":[1]}`))})["main"][0]
	eq(t, "read json", j["o"], map[string]any{"k": []any{1}})
	if err := runErr("core.fileRead", map[string]any{}, domain.Item{"file": "plain text"}); err == nil {
		t.Error("a string is not a file")
	}
}

func TestHelpers(t *testing.T) {
	eq(t, "layout", goLayout("DD/MM/YYYY HH:mm:ss.SSS [at] Z"), "02/01/2006 15:04:05.000 at -07:00")
	when := time.Date(2026, 12, 25, 21, 7, 5, 42e6, time.UTC)
	for pattern, want := range map[string]string{
		"YYYY-MM-01":                    "2026-12-01", // the first day of the month: digits are not tokens
		"[Day 2 of] MMMM":               "Day 2 of December",
		"dddd, D MMM YY, h:mm a (Z)":    "Friday, 25 Dec 26, 9:07 pm (+00:00)",
		"HH:mm:ss.SSS [and] SSS, DDDD.": "21:07:05.042 and 042, 359.",
	} {
		eq(t, pattern, formatPattern(when, pattern), want)
	}
	m := map[string]any{"a": map[string]any{"b": 1}}
	if !DeletePath(m, "a.b") || DeletePath(m, "a.b") || DeletePath(m, "x.y") {
		t.Error("DeletePath")
	}
	if !reflect.DeepEqual(fieldList(" a, b.c ,,"), []string{"a", "b.c"}) {
		t.Error("fieldList")
	}
}
