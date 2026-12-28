// Package script evaluates JavaScript expressions ({{ ... }}) and Code-node
// programs with goja, a pure-Go JavaScript interpreter.
//
// Performance: plain field access such as {{ $json.customer.name }} is
// resolved natively without touching the interpreter; other expressions are
// compiled once and cached; every evaluation gets a runtime of its own.
//
// Sandbox: no require, filesystem, network or process access; each
// evaluation is interrupted after a timeout.
package script

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dop251/goja"
)

// Env is the data visible to an expression.
type Env struct {
	JSON      map[string]any              // $json: current item
	Items     []map[string]any            // $input.all()
	ItemIndex int                         // $itemIndex
	Nodes     map[string][]map[string]any // outputs of executed nodes (main port)
	Vars      map[string]any              // $vars
	EnvVars   map[string]any              // $env (allow-listed)
	Execution map[string]any              // $execution
	Workflow  map[string]any              // $workflow
	// Globals are extra names (a module's params, credential, response).
	Globals map[string]any
	// Origin is $("Step").item: the item of another step that the current one
	// came from.
	Origin func(step string) (map[string]any, error)
	// Same is told, for an item that code returned and that is one of Items
	// (sorted, picked, changed in place), which one.
	Same func(out map[string]any, item int)
}

// Engine evaluates expressions and scripts.
type Engine struct {
	timeout time.Duration
	cache   sync.Map // source -> *goja.Program
}

// New creates an engine with the given per-evaluation timeout.
func New(timeout time.Duration) *Engine {
	return &Engine{timeout: timeout}
}

func newRuntime() *goja.Runtime {
	rt := goja.New()
	rt.SetFieldNameMapper(goja.TagFieldNameMapper("json", true))
	// Remove anything that could reach outside the sandbox (goja exposes
	// none by default; this is defensive).
	for _, name := range []string{"require", "process", "eval"} {
		_ = rt.GlobalObject().Delete(name)
	}
	guardMemory(rt)
	installHelpers(rt)
	installLocales(rt)
	return rt
}

var fieldPath = regexp.MustCompile(`^\$json((?:\.[A-Za-z_$][\w$]*|\[\d+\]|\["[^"\]]+"\])+)$`)
var segment = regexp.MustCompile(`\.([A-Za-z_$][\w$]*)|\[(\d+)\]|\["([^"\]]+)"\]`)

// HasExpression reports whether s contains a {{ }} template.
func HasExpression(s string) bool { return strings.Contains(s, "{{") && strings.Contains(s, "}}") }

// Template evaluates a string that may contain {{ expressions }}. When the
// whole string is one expression the raw value (any type) is returned;
// otherwise results are stringified and interpolated.
func (e *Engine) Template(ctx context.Context, tpl string, env *Env) (any, error) {
	if !HasExpression(tpl) {
		return tpl, nil
	}
	trimmed := strings.TrimSpace(tpl)
	if strings.HasPrefix(trimmed, "{{") && strings.HasSuffix(trimmed, "}}") && strings.Count(trimmed, "{{") == 1 {
		return e.Eval(ctx, strings.TrimSpace(trimmed[2:len(trimmed)-2]), env)
	}
	var b strings.Builder
	rest := tpl
	for {
		i := strings.Index(rest, "{{")
		if i < 0 {
			b.WriteString(rest)
			break
		}
		j := strings.Index(rest[i:], "}}")
		if j < 0 {
			b.WriteString(rest)
			break
		}
		b.WriteString(rest[:i])
		v, err := e.Eval(ctx, strings.TrimSpace(rest[i+2:i+j]), env)
		if err != nil {
			return nil, err
		}
		b.WriteString(Stringify(v))
		rest = rest[i+j+2:]
	}
	return b.String(), nil
}

// Stringify renders a value the way it appears inside interpolated text.
func Stringify(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case map[string]any, []any:
		b, _ := json.Marshal(x)
		return string(b)
	case float64:
		// As JavaScript writes it: 1500000, not 1.5e+06.
		if a := math.Abs(x); a >= 1e-6 && a < 1e21 {
			return strconv.FormatFloat(x, 'f', -1, 64)
		}
		return fmt.Sprint(x)
	default:
		return fmt.Sprint(x)
	}
}

// Eval evaluates one JavaScript expression.
func (e *Engine) Eval(ctx context.Context, expr string, env *Env) (any, error) {
	if expr == "" {
		return nil, nil
	}
	if v, ok := fastPath(expr, env); ok {
		return v, nil
	}
	prog, err := e.compile(expr)
	if err != nil {
		return nil, err
	}
	// A runtime of its own for every evaluation (it costs microseconds):
	// one that was used before could carry what an earlier expression left
	// on a global or a prototype into another workflow or workspace.
	rt := newRuntime()
	bindEnv(rt, env)
	v, err := e.run(ctx, rt, prog)
	if err != nil {
		return nil, fmt.Errorf("expression {{ %s }}: %w", truncate(expr, 80), err)
	}
	return export(v), nil
}

// Check compiles an expression without running it (used to validate what the
// agent writes before execution).
func (e *Engine) Check(expr string) error {
	_, err := e.compile(expr)
	return err
}

// CheckTemplate validates every {{ }} block in a template.
func (e *Engine) CheckTemplate(tpl string) error {
	rest := tpl
	for {
		i := strings.Index(rest, "{{")
		if i < 0 {
			return nil
		}
		j := strings.Index(rest[i:], "}}")
		if j < 0 {
			return errors.New("unclosed {{")
		}
		if err := e.Check(strings.TrimSpace(rest[i+2 : i+j])); err != nil {
			return err
		}
		rest = rest[i+j+2:]
	}
}

func (e *Engine) compile(expr string) (*goja.Program, error) {
	if p, ok := e.cache.Load(expr); ok {
		return p.(*goja.Program), nil
	}
	src := "(function(){ return (\n" + expr + "\n); })()"
	p, err := goja.Compile("expression", src, true)
	if err != nil {
		return nil, fmt.Errorf("invalid expression {{ %s }}: %w", truncate(expr, 80), cleanErr(err))
	}
	e.cache.Store(expr, p)
	return p, nil
}

func (e *Engine) run(ctx context.Context, rt *goja.Runtime, prog *goja.Program) (v goja.Value, err error) {
	rt.ClearInterrupt()
	release := watch(ctx, rt, e.timeout)
	defer release()
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("script panic: %v", r)
		}
	}()
	v, err = rt.RunProgram(prog)
	if err != nil {
		return nil, cleanErr(err)
	}
	return v, nil
}

// RunCode executes a Code-node program. In "all" mode the program receives
// `items` (array of {json}) and must return an array; in "each" mode it runs
// per item with `$json`/`item` and returns an object.
func (e *Engine) RunCode(ctx context.Context, code string, env *Env, logf func(string)) (any, error) {
	rt := newRuntime() // fresh runtime: user code may define globals
	bindEnv(rt, env)
	console := rt.NewObject()
	logFn := func(call goja.FunctionCall) goja.Value {
		parts := make([]string, len(call.Arguments))
		for i, a := range call.Arguments {
			parts[i] = Stringify(export(a))
		}
		if logf != nil {
			logf(strings.Join(parts, " "))
		}
		return goja.Undefined()
	}
	_ = console.Set("log", logFn)
	_ = console.Set("error", logFn)
	_ = console.Set("warn", logFn)
	_ = rt.Set("console", console)
	items := make([]any, len(env.Items))
	at := make(map[uintptr]int, 2*len(env.Items)) // where each copy came from
	for i, it := range env.Items {
		cp := DeepCopy(it)
		item := map[string]any{"json": cp}
		items[i], at[address(cp)], at[address(item)] = item, i, i
	}
	_ = rt.Set("items", items)
	if env.JSON != nil {
		cp := DeepCopy(env.JSON)
		_ = rt.Set("$json", cp)
		_ = rt.Set("item", map[string]any{"json": cp})
	}
	prog, err := goja.Compile("code", "(function(){\n"+code+"\n})()", false)
	if err != nil {
		return nil, fmt.Errorf("syntax error: %w", cleanErr(err))
	}
	release := watch(ctx, rt, e.timeout*10)
	defer release()
	v, err := rt.RunProgram(prog)
	if err != nil {
		return nil, cleanErr(err)
	}
	// Support async code: resolve a returned promise.
	if p, ok := v.Export().(*goja.Promise); ok {
		switch p.State() {
		case goja.PromiseStateFulfilled:
			v = p.Result()
		case goja.PromiseStateRejected:
			return nil, fmt.Errorf("%v", export(p.Result()))
		default:
			return nil, errors.New("the returned promise never resolved")
		}
	}
	out := export(v)
	if env.Same != nil && out != nil {
		env.recognize(v.Export(), out, at)
	}
	return out, nil
}

// recognize tells Same which of the items code returned are the ones it got.
// returned is what the code gave and out the same as plain values; at says
// where among the items each copy the code worked on came from.
func (env *Env) recognize(returned, out any, at map[uintptr]int) {
	was, _ := returned.([]any)
	is, _ := out.([]any)
	for i := range min(len(was), len(is)) {
		wrap, _ := was[i].(map[string]any)
		inner, _ := wrap["json"].(map[string]any)
		from, ok := at[address(wrap)]
		if !ok {
			if from, ok = at[address(inner)]; !ok {
				continue
			}
		}
		m, _ := is[i].(map[string]any)
		env.Same(m, from)
		if j, ok := m["json"].(map[string]any); ok {
			env.Same(j, from)
		}
	}
}

func address(m map[string]any) uintptr { return reflect.ValueOf(m).Pointer() }

func bindEnv(rt *goja.Runtime, env *Env) {
	if env == nil {
		env = &Env{}
	}
	j := env.JSON
	if j == nil {
		j = map[string]any{}
	}
	_ = rt.Set("$json", j)
	_ = rt.Set("$itemIndex", env.ItemIndex)
	items := env.Items
	input := rt.NewObject()
	_ = input.Set("all", func() any {
		out := make([]any, len(items))
		for i, it := range items {
			out[i] = map[string]any{"json": it}
		}
		return out
	})
	_ = input.Set("first", func() any {
		if len(items) == 0 {
			return nil
		}
		return map[string]any{"json": items[0]}
	})
	_ = input.Set("last", func() any {
		if len(items) == 0 {
			return nil
		}
		return map[string]any{"json": items[len(items)-1]}
	})
	_ = input.Set("item", map[string]any{"json": j})
	_ = rt.Set("$input", input)

	nodes := rt.NewObject()
	for name := range env.Nodes {
		_ = nodes.DefineAccessorProperty(name, rt.ToValue(func() any { return env.step(rt, name) }), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
	_ = rt.Set("$node", nodes)
	_ = rt.Set("$", func(name string) any {
		if _, ok := env.Nodes[name]; ok {
			return env.step(rt, name)
		}
		panic(failure(rt, "step %q has not run yet or does not exist", name))
	})
	_ = rt.Set("$vars", orEmpty(env.Vars))
	_ = rt.Set("$env", orEmpty(env.EnvVars))
	_ = rt.Set("$execution", orEmpty(env.Execution))
	_ = rt.Set("$workflow", orEmpty(env.Workflow))
	now := time.Now()
	nowV, _ := rt.New(rt.Get("Date"), rt.ToValue(now.UnixMilli()))
	_ = rt.Set("$now", nowV)
	y, m, d := now.Date()
	today, _ := rt.New(rt.Get("Date"), rt.ToValue(time.Date(y, m, d, 0, 0, 0, 0, now.Location()).UnixMilli()))
	_ = rt.Set("$today", today)
	for k, v := range env.Globals {
		_ = rt.Set(k, v)
	}
}

// step is what an expression sees of another step.
func (env *Env) step(rt *goja.Runtime, name string) *goja.Object {
	items := env.Nodes[name]
	first := map[string]any{}
	if len(items) > 0 {
		first = items[0]
	}
	all := make([]any, len(items))
	for i, it := range items {
		all[i] = map[string]any{"json": it}
	}
	o := rt.NewObject()
	_ = o.Set("json", first)
	_ = o.Set("items", all)
	_ = o.Set("all", func() any { return all })
	_ = o.Set("first", func() any { return map[string]any{"json": first} })
	_ = o.DefineAccessorProperty("item", rt.ToValue(func() any {
		it := first
		if env.Origin != nil {
			var err error
			if it, err = env.Origin(name); err != nil {
				panic(failure(rt, "%v", err))
			}
		}
		return map[string]any{"json": it}
	}), nil, goja.FLAG_TRUE, goja.FLAG_FALSE)
	return o
}

// failure is an error of ours as a script sees it: whoever reads it gets its
// text and nothing else.
func failure(rt *goja.Runtime, format string, args ...any) *goja.Object {
	text := fmt.Sprintf(format, args...)
	e, err := rt.New(rt.Get("Error"), rt.ToValue(text))
	if err != nil { // the code has an Error of its own
		return rt.NewTypeError("%s", text)
	}
	_ = e.Set("name", "")
	return e
}

func orEmpty(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

func fastPath(expr string, env *Env) (any, bool) {
	if env == nil || env.JSON == nil {
		return nil, false
	}
	m := fieldPath.FindStringSubmatch(expr)
	if m == nil {
		return nil, false
	}
	var cur any = env.JSON
	for _, s := range segment.FindAllStringSubmatch(m[1], -1) {
		switch {
		case s[1] != "":
			mm, ok := cur.(map[string]any)
			if !ok {
				return nil, false
			}
			cur = mm[s[1]]
		case s[3] != "":
			mm, ok := cur.(map[string]any)
			if !ok {
				return nil, false
			}
			cur = mm[s[3]]
		default:
			arr, ok := cur.([]any)
			if !ok {
				return nil, false
			}
			var i int
			fmt.Sscan(s[2], &i)
			if i >= len(arr) {
				return nil, true
			}
			cur = arr[i]
		}
		if cur == nil {
			return nil, true
		}
	}
	return cur, true
}

// export converts a goja value into plain JSON-friendly Go values.
func export(v goja.Value) any {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil
	}
	return Normalize(v.Export())
}

// Normalize converts exported JS values (dates, typed numbers, nested Go
// structures) into JSON-compatible values.
func Normalize(v any) any {
	switch x := v.(type) {
	case time.Time:
		return x.UTC().Format(time.RFC3339Nano)
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = Normalize(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = Normalize(val)
		}
		return out
	case []map[string]any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = Normalize(val)
		}
		return out
	case float64:
		if x == float64(int64(x)) && x < 1e15 && x > -1e15 {
			return int64(x)
		}
		return x
	default:
		return x
	}
}

// DeepCopy copies a JSON-like map.
func DeepCopy(m map[string]any) map[string]any {
	b, err := json.Marshal(m)
	if err != nil {
		return map[string]any{}
	}
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	return out
}

func cleanErr(err error) error {
	var ex *goja.Exception
	if errors.As(err, &ex) {
		return errors.New(ex.Value().String())
	}
	var ie *goja.InterruptedError
	if errors.As(err, &ie) {
		return fmt.Errorf("execution stopped: %v", ie.Value())
	}
	return err
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

// watch interrupts rt on timeout, context cancellation or when the memory
// grew too much while it ran. The returned
// release stops the watchers, waits for them to exit and only then clears
// any interrupt, so a pooled runtime never carries a stale interrupt into
// its next use.
func watch(ctx context.Context, rt *goja.Runtime, timeout time.Duration) func() {
	return watchIdle(ctx, rt, timeout, nil)
}

// watchIdle is watch for a script that may wait: memory that grows while it is
// idle is the rest of the server's, not the script's.
func watchIdle(ctx context.Context, rt *goja.Runtime, timeout time.Duration, idle *atomic.Bool) func() {
	stop := make(chan struct{})
	done := make(chan struct{})
	before := heapInUse()
	go func() {
		defer close(done)
		t := time.NewTimer(timeout)
		defer t.Stop()
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				rt.Interrupt("canceled")
			case <-t.C:
				rt.Interrupt("timeout")
			case <-tick.C:
				if idle != nil && idle.Load() {
					before = heapInUse()
					continue
				}
				if now := heapInUse(); now <= before+maxGrowth {
					continue
				}
				rt.Interrupt(tooMuchMemory)
			case <-stop:
			}
			return
		}
	}()
	return func() {
		close(stop)
		<-done
		rt.ClearInterrupt()
	}
}
