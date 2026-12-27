package agent

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/nodes/core"
	"capivaraflow/internal/nodes/native"
	"capivaraflow/internal/script"
)

func stepTypes() *nodes.Registry {
	reg := nodes.NewRegistry()
	reg.Register(core.All()...)
	reg.Register(native.All()...)
	return reg
}

// asNamed finds the only workflow there is, "Bill the client".
func asNamed(ref string) (string, error) {
	names := domain.Names{What: "workflow"}
	names.Add("w9", "Bill the client")
	return names.ID(ref)
}

// read passes operations written as JSON through all that a patch goes
// through before it is applied.
func read(t *testing.T, g domain.Graph, ops string) ([]domain.PatchOp, string) {
	t.Helper()
	var raw any
	if err := json.Unmarshal([]byte(ops), &raw); err != nil {
		t.Fatal(err)
	}
	reg := stepTypes()
	out, bad := readOps(reg, g, raw)
	if len(bad) == 0 {
		normalizeParams(reg, g, out, script.New(0).CheckTemplate)
		bad, _ = patchProblems(reg, g, out, asNamed)
	}
	return out, strings.Join(bad, "\n")
}

// What models wrote in real conversations, and what each has to become.
func TestReadsWhatModelsWrite(t *testing.T) {
	g := domain.Graph{Nodes: []domain.Node{
		{ID: "sched", Name: "Every day", Type: "trigger.schedule", Params: map[string]any{"mode": "interval", "minutes": 60.0}},
		{ID: "read", Name: "Read orders", Type: "table.query", Params: map[string]any{"table": "orders"}},
	}}
	for _, c := range []struct{ name, op, want string }{
		{"a schedule by cron, without saying so", `{"op":"add_node","type":"trigger.schedule","params":{"cron":"0 8 * * 1"}}`,
			`{"cron":"0 8 * * 1","mode":"cron"}`},
		{"names of another tool", `{"op":"add_node","type":"table.insert","params":{"tableName":"buys","columns":{"mappingMode":"defineBelow","value":{"item":"={{ $json.body.item }}"}}}}`,
			`{"table":"buys","values":[{"name":"item","value":"{{ $json.body.item }}"}]}`},
		{"every field on its own", `{"op":"add_node","type":"table.insert","params":{"table":"buys","columns":{"mappingMode":"autoMapInputData","value":null}}}`,
			`{"table":"buys","values":[]}`},
		{"pairs by column", `{"op":"add_node","type":"table.insert","params":{"table":"news","values":[{"column":"title","value":"{{ $json.title }}"}]}}`,
			`{"table":"news","values":[{"name":"title","value":"{{ $json.title }}"}]}`},
		{"a workflow by its name", `{"op":"add_node","type":"flow.call","params":{"workflowId":"bill the client"}}`, `{"workflowId":"w9"}`},
		{"a tool that is a workflow", `{"op":"add_node","type":"ai.agent","params":{"tools":[{"name":"bill","description":"Bills","kind":"workflow","workflow":"Bill the client"}]}}`,
			`{"tools":[{"description":"Bills","kind":"workflow","name":"bill","workflow":"w9"}]}`},
		{"code called js", `{"op":"add_node","type":"core.code","params":{"js":"return items"}}`, `{"code":"return items"}`},
		{"a list of key columns", `{"op":"add_node","type":"table.upsert","params":{"keyColumns":["seller","month"],"table":"closing"}}`,
			`{"key":"seller, month","table":"closing"}`},
		{"a chosen item", `{"op":"add_node","type":"table.query","params":{"table":{"__rl":true,"mode":"list","value":"orders"}}}`, `{"table":"orders"}`},
		{"quotes escaped once more", `{"op":"add_node","type":"email.send","params":{"to":"a@example.com","subject":"Total","text":"{{ $node[\\\"Read orders\\\"].json.value }}"}}`,
			`{"subject":"Total","text":"{{ $node[\"Read orders\"].json.value }}","to":"a@example.com"}`},
		{"conditions as signs", `{"op":"update_node","id":"read","params":{"where":[{"column":"total","op":">=","value":10},{"column":"state","op":"Equals","value":"new"}]}}`,
			`{"filters":[{"column":"total","op":"gte","value":10},{"column":"state","op":"eq","value":"new"}]}`},
		{"a choice in capitals", `{"op":"add_node","type":"http.request","params":{"url":"https://example.com","method":"post","jsonBody":{"a":1}}}`,
			`{"bodyType":"json","json":{"a":1},"method":"POST","url":"https://example.com"}`},
		{"a setting beside params", `{"op":"update_node","id":"read","limit":5}`, `{"limit":5}`},
		{"parameters", `{"action":"updateNode","node":"Read orders","parameters":{"limit":5}}`, `{"limit":5}`},
		{"the step as an object", `{"op":"add_node","node":{"id":"x","type":"core.limit","params":{"max":3}}}`, `{"max":3}`},
		{"params as text", `{"op":"add_node","type":"core.limit","params":"{\"max\": 3}"}`, `{"max":3}`},
		{"another type", `{"op":"update_node","id":"read","type":"table.delete","params":{"table":"orders","all":true}}`, `{"all":true,"table":"orders"}`},
		{"a setting with the name of another operation's field", `{"op":"add_node","type":"email.send","text":"Hello","params":{"to":"a@example.com","subject":"Hi"}}`,
			`{"subject":"Hi","text":"Hello","to":"a@example.com"}`},
		{"the step's own things among its settings", `{"op":"update_node","id":"read","params":{"name":"New orders","notes":"Only today's","limit":5}}`, `{"limit":5}`},
		{"the whole step among its settings", `{"op":"add_node","id":"x","params":{"type":"core.limit","notes":"The first ones","parameters":{"max":3}},"text":"First three"}`, `{"max":3}`},
		{"pairs wrapped twice", `{"op":"add_node","type":"core.set","params":{"fields":{"fields":[{"name":"total","value":"{{ $json.a }}"}]}}}`,
			`{"fields":[{"name":"total","value":"{{ $json.a }}"}]}`},
		{"a field whose value is a list", `{"op":"add_node","type":"core.set","params":{"fields":{"tags":["a","b"]}}}`, `{"fields":[{"name":"tags","value":["a","b"]}]}`},
		{"conditions wrapped twice", `{"op":"update_node","id":"read","params":{"filters":{"filters":[{"column":"state","op":"eq","value":"new"}]}}}`,
			`{"filters":[{"column":"state","op":"eq","value":"new"}]}`},
		{"a list as text", `{"op":"update_node","id":"read","params":{"filters":"[{\"column\":\"state\",\"op\":\"eq\",\"value\":\"new\"}]"}}`,
			`{"filters":[{"column":"state","op":"eq","value":"new"}]}`},
		{"rows as texts", `{"op":"update_node","id":"read","params":{"filters":["{\"column\":\"state\",\"op\":\"eq\",\"value\":\"new\"}"]}}`,
			`{"filters":[{"column":"state","op":"eq","value":"new"}]}`},
		{"line breaks escaped twice", `{"op":"add_node","type":"email.send","params":{"to":"a@example.com","subject":"Hi","text":"Hello\\nThe orders: {{ $json.lines.join('\\n') }}\\nBye"}}`,
			`{"subject":"Hi","text":"Hello\nThe orders: {{ $json.lines.join('\\n') }}\nBye","to":"a@example.com"}`},
		{"a text with real ones", `{"op":"add_node","type":"email.send","params":{"to":"a@example.com","subject":"Hi","text":"In code,\nwrite \\n"}}`,
			`{"subject":"Hi","text":"In code,\nwrite \\n","to":"a@example.com"}`},
		{"braces never closed", `{"op":"add_node","type":"email.send","params":{"to":"a@example.com","subject":"Hi","text":"One\\n{{ $json.a"}}`,
			`{"subject":"Hi","text":"One\n{{ $json.a","to":"a@example.com"}`},
		{"choices of a form", `{"op":"add_node","type":"trigger.form","params":{"path":"ask","fields":[{"label":"Service","type":"select","options":["Painting","Garden"]},{"label":"Day","type":"select","options":"Monday\\nTuesday"}]}}`,
			`{"path":"ask","fields":[{"label":"Service","type":"select","options":"Painting\nGarden"},{"label":"Day","type":"select","options":"Monday\nTuesday"}]}`},
		{"a setting called name", `{"op":"add_node","type":"infra.action","name":"Restart","params":{"kind":"container","name":"api","action":"restart"}}`,
			`{"action":"restart","kind":"container","name":"api"}`},
	} {
		ops, bad := read(t, g, `[`+c.op+`]`)
		if bad != "" || len(ops) != 1 {
			t.Errorf("%s: refused: %s", c.name, bad)
			continue
		}
		got, _ := json.Marshal(ops[0].Params)
		var x, y any
		_ = json.Unmarshal(got, &x)
		_ = json.Unmarshal([]byte(c.want), &y)
		if !reflect.DeepEqual(x, y) {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}

func TestReadsTheOperationsThemselves(t *testing.T) {
	g := domain.Graph{Nodes: []domain.Node{{ID: "read", Name: "Read orders", Type: "table.query"}}}
	ops, bad := read(t, g, `["{\"op\":\"add_node\",\"id\":\"m\",\"type\":\"email.send\",\"params\":{},\"retryOnFail\":true,\"continueOnFail\":\"true\"}",
		{"op":"add_edge","from":"read","fromPort":"main","to":"m"},
		{"op":"update_node","name":"Read orders","params":{"limit":3},"summary":"fewer"},
		{"op":"deleteNode","step":"m"},
		{"op":"add_note","content":"## Mail","around":"m"},
		{"op":"update_node","id":"m","pinnedData":{"ok":true}}]`)
	if bad != "" {
		t.Fatal(bad)
	}
	if o := ops[0]; o.Op != "add_node" || o.RetryOnFail == nil || *o.RetryOnFail != 2 || o.ContinueOnFail == nil || !*o.ContinueOnFail {
		t.Errorf("an operation as text: %+v", o)
	}
	if o := ops[1]; o.Op != "connect" || o.Source != "read" || o.SourcePort != "main" || o.Target != "m" {
		t.Errorf("a link: %+v", o)
	}
	if o := ops[2]; o.ID != "Read orders" || o.Name != "" {
		t.Errorf("a step named instead of its id: %+v", o)
	}
	if o := ops[3]; o.Op != "remove_node" || o.ID != "m" {
		t.Errorf("a step added in the same patch: %+v", o)
	}
	if o := ops[4]; o.Text == nil || *o.Text != "## Mail" || len(o.Around) != 1 {
		t.Errorf("a note: %+v", o)
	}
	if o := ops[5]; len(o.PinnedData) != 1 {
		t.Errorf("sample data: %+v", o)
	}
	if one, bad := read(t, g, `{"op":"arrange"}`); bad != "" || len(one) != 1 || one[0].Op != "arrange" {
		t.Errorf("one operation without a list: %v %s", one, bad)
	}
}

// A name, a note or a connection written among the settings is the step's: in
// a real conversation a model tried three times and left every step nameless.
func TestReadsTheStepsOwnThings(t *testing.T) {
	g := domain.Graph{Nodes: []domain.Node{{ID: "hook", Name: "On webhook", Type: "trigger.webhook"}, {ID: "act", Name: "Act", Type: "infra.action"}}}
	ops, bad := read(t, g, `[{"op":"update_node","id":"hook","params":{"name":"Get the code"}},
		{"op":"add_node","params":{"name":"Look it up","notes":"By code","credential":"c1","disabled":true,"type":"http.request","params":{"url":"https://example.com"}}},
		{"op":"update_node","id":"act","params":{"name":"api"}},
		{"op":"update_node","id":"hook","name":"Kept","params":{"name":"Not this one"}},
		{"Op":"update_node","ID":"hook","Name":"In capitals"},
		{"op":"add_note","text":"First\\nSecond","color":"yellow"}]`)
	if bad != "" {
		t.Fatal(bad)
	}
	if o := ops[0]; o.Name != "Get the code" || len(o.Params) != 0 {
		t.Errorf("a name among the settings: %+v", o)
	}
	if o := ops[1]; o.Type != "http.request" || o.Name != "Look it up" || o.Notes == nil || *o.Notes != "By code" ||
		o.Credential == nil || *o.Credential != "c1" || o.Disabled == nil || !*o.Disabled || o.Params["url"] != "https://example.com" || len(o.Params) != 1 {
		t.Errorf("a whole step among its settings: %+v", o)
	}
	if o := ops[2]; o.Name != "" || o.Params["name"] != "api" {
		t.Errorf("a step with a setting of that name: %+v", o)
	}
	if o := ops[3]; o.Name != "Kept" || len(o.Params) != 0 {
		t.Errorf("both: %+v", o)
	}
	if o := ops[4]; o.Op != "update_node" || o.ID != "hook" || o.Name != "In capitals" {
		t.Errorf("fields in capitals: %+v", o)
	}
	if o := ops[5]; o.Text == nil || *o.Text != "First\nSecond" {
		t.Errorf("a note: %+v", o)
	}
}

// What cannot be read is refused with what is wrong, never dropped.
func TestTellsWhatCannotBeRead(t *testing.T) {
	g := domain.Graph{Nodes: []domain.Node{{ID: "read", Name: "Read orders", Type: "table.query"}}}
	for _, c := range []struct{ ops, want string }{
		{`["invalid_op"]`, `op 0 is "invalid_op", not an operation; write an object, such as {"op":"add_node"`},
		{`"all of them"`, `operations is a list of operations, such as [{"op":"add_node"`},
		{`[{"type":"core.if"}]`, `op 0: say what to do in "op"`},
		{`[{"op":"update_node","id":"read","colour":"red"}]`, `op 0: update_node has no field "colour"; the settings of a step go inside "params"`},
		{`[{"op":"connect","source":"read","target":"x","weight":2}]`, `op 0: connect has no field "weight"`},
		{`[{"op":"add_node","type":"core.limit","position":"left"}]`, `op 0: cannot unmarshal string into`},
		{`[{"op":"add_node","type":"trigger.schedule","params":{"mode":"everyMonth","cron":"0 0 1 * *"}}]`,
			`op 0: trigger.schedule: mode cannot be "everyMonth"; it is one of: interval, cron`},
		{`[{"op":"add_node","type":"trigger.schedule","params":{"mode":"interval","cron":"0 0 1 * *"}}]`,
			`op 0: trigger.schedule: "cron" does nothing while mode is "interval": it is for mode cron`},
		{`[{"op":"add_node","type":"table.query","params":{"table":"orders","column":"total"}}]`,
			`op 0: table.query: "column" does nothing while operation is "rows": it is for operation sum or avg or min or max`},
		{`[{"op":"add_node","type":"core.code","params":{"code":"return )"}}]`, `op 0: core.code: code: JavaScript syntax error`},
		{`[{"op":"add_node","type":"table.insert","params":{"table":"t","values":["a","b"]}}]`, `op 0: table.insert: values: item 1 is text, not a pair`},
		{`[{"op":"add_node","type":"core.if","params":{"conditions":{"a":1}}}]`, `op 0: core.if has no parameter "conditions" (it has: caseSensitive, compareTo, condition, mode, operator, value)`},
	} {
		if _, bad := read(t, g, c.ops); !strings.Contains(bad, c.want) {
			t.Errorf("%s:\nsaid %q\nwant %q", c.ops, bad, c.want)
		}
	}
}
