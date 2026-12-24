package script

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/dop251/goja"
)

// HTTPFunc performs a request for a module script and returns
// {status, headers, body}; the host decides which addresses are allowed.
type HTTPFunc func(req map[string]any) (map[string]any, error)

// RunModule runs a module's script: it defines execute(input) and may call
// http.request({method, url, headers, query, body}) and sleep(seconds). The
// script sees only its input and these: no files, processes or other workflows.
func RunModule(ctx context.Context, code string, input map[string]any, httpFn HTTPFunc, logf func(string), timeout time.Duration) (any, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	rt := newRuntime()
	var idle atomic.Bool // waiting for an answer or asleep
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
	for _, k := range []string{"log", "error", "warn"} {
		_ = console.Set(k, logFn)
	}
	_ = rt.Set("console", console)
	h := rt.NewObject()
	_ = h.Set("request", func(call goja.FunctionCall) goja.Value {
		req, _ := export(call.Argument(0)).(map[string]any)
		if req == nil {
			panic(rt.NewTypeError("http.request needs {method, url, ...}"))
		}
		idle.Store(true)
		res, err := httpFn(req)
		idle.Store(false)
		if err != nil {
			panic(rt.NewGoError(err))
		}
		return rt.ToValue(res)
	})
	_ = rt.Set("http", h)
	_ = rt.Set("sleep", func(seconds float64) {
		idle.Store(true)
		defer idle.Store(false)
		select {
		case <-time.After(time.Duration(max(seconds, 0) * float64(time.Second))):
		case <-ctx.Done():
			panic(rt.NewGoError(ctx.Err()))
		}
	})
	prog, err := goja.Compile("module", code, false)
	if err != nil {
		return nil, fmt.Errorf("module script: %w", cleanErr(err))
	}
	release := watchIdle(ctx, rt, timeout, &idle)
	defer release()
	if _, err := rt.RunProgram(prog); err != nil {
		return nil, fmt.Errorf("module script: %w", cleanErr(err))
	}
	fn, ok := goja.AssertFunction(rt.Get("execute"))
	if !ok {
		return nil, errors.New("module script: it must define function execute(input)")
	}
	v, err := fn(goja.Undefined(), rt.ToValue(input))
	if err != nil {
		return nil, cleanErr(err)
	}
	if p, ok := v.Export().(*goja.Promise); ok {
		switch p.State() {
		case goja.PromiseStateFulfilled:
			return export(p.Result()), nil
		case goja.PromiseStateRejected:
			return nil, fmt.Errorf("%v", export(p.Result()))
		default:
			return nil, errors.New("the returned promise never resolved")
		}
	}
	return export(v), nil
}

// CompileModule checks a module script's syntax.
func CompileModule(code string) (*goja.Program, error) {
	p, err := goja.Compile("module", code, false)
	if err != nil {
		return nil, fmt.Errorf("syntax error: %w", cleanErr(err))
	}
	return p, nil
}
