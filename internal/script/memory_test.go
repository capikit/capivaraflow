package script

import (
	"context"
	"strings"
	"testing"
	"time"
)

// A script that asks for more memory than one may have gets an error, and
// the program that runs it goes on.
func TestScriptMemory(t *testing.T) {
	e := New(5 * time.Second)
	for _, js := range []string{
		"new ArrayBuffer(1e12).byteLength",
		"new Uint8Array(4e12).length",
		"new Uint8Array({valueOf: () => 4e12, length: 1}).constructor(1e12)",
		"new (new Uint8Array(1)).constructor(1e12)",
		"'x'.repeat(4e12)", "'x'.repeat({valueOf: () => 4e12})", "'x'.padStart(4e12)", "'x'.padEnd(4e12)",
		"Array(3e9).fill(1)", "Array(4e8).join('abcdefgh')", "String(Array(4e8))",
		"Array(1000).fill('x'.repeat(1e6)).join('')",
	} {
		start := time.Now()
		if v, err := e.Eval(context.Background(), js, &Env{}); err == nil {
			t.Errorf("%s gave %.40v", js, v)
		}
		if d := time.Since(start); d > 4*time.Second {
			t.Errorf("%s took %s", js, d)
		}
	}
	// Large copies, so it reaches the limit long before the time ends even
	// on a busy machine.
	_, err := New(time.Minute).Eval(context.Background(), "(() => { const a = [], big = 'x'.repeat(3e7); while (true) a.push((big + a.length).toUpperCase()) })()", &Env{})
	if err == nil || !strings.Contains(err.Error(), "too much memory") {
		t.Errorf("a script that only grows: %v", err)
	}
}

// What scripts normally do is as it was.
func TestScriptBuiltinsKept(t *testing.T) {
	e := New(5 * time.Second)
	for js, want := range map[string]string{
		"'ab'.repeat(3) + 'x'.padStart(3, '-') + 'y'.padEnd(2) + '|'":                 "ababab--xy |",
		"[3,1,2].sort().reverse().concat([9]).slice(1).join('-')":                     "2-1-9",
		"[1,[2,null]].toString() + [1,2,3,4].fill(0, 2).join()":                       "1,2,1,2,0,0",
		"[[1],[2]].flat().length + ',' + Array.prototype.join.call({length:1,0:'a'})": "2,a",
		"(() => { const b = new Uint8Array([1,2,3]); return [b.length, new Uint8Array(b.buffer)[2], b instanceof Uint8Array, new Uint16Array(4).length, new Uint8Array(b).join('')].join() })()": "3,3,true,4,123",
		"(() => { class A extends Uint8Array {}; return new A(2).length + '' + (new A(1) instanceof A) })()":                                                                                     "2true",
		"Uint8Array.from([5,6]).join() + Array.from(new Set([1])).length + new Uint8Array().length + Uint8Array.BYTES_PER_ELEMENT":                                                               "5,6101",
	} {
		v, err := e.Eval(context.Background(), js, &Env{})
		if err != nil || Stringify(v) != want {
			t.Errorf("%s = %v, %v; want %s", js, v, err, want)
		}
	}
	if _, err := e.Eval(context.Background(), "'x'.repeat(-1)", &Env{}); err == nil {
		t.Error("repeat(-1) gave no error")
	}
}

func BenchmarkRuntime(b *testing.B) {
	for b.Loop() {
		newRuntime()
	}
}
