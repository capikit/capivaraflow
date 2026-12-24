package script

import (
	"runtime/metrics"
	"sync"

	"github.com/dop251/goja"
)

// A script shares the server's memory with everything else, and the
// interpreter has no limit of its own. Two things keep one script from
// taking it all: the watcher stops a script while which the server's memory
// grew too much (maxGrowth), and the built-in functions that ask for one
// large piece at once refuse to (maxPiece).
const (
	maxPiece  = 64 << 20  // characters, bytes or items asked for in one call
	maxGrowth = 512 << 20 // bytes the heap may grow while a script runs
)

const tooMuchMemory = "it used too much memory; work with less data at a time"

// heapInUse is the memory the program's objects take now.
func heapInUse() uint64 {
	s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(s)
	if s[0].Value.Kind() != metrics.KindUint64 {
		return 0
	}
	return s[0].Value.Uint64()
}

// guardJS wraps the built-ins that allocate as much as they are told to.
// Numbers are read once and passed on as numbers, so what was checked is
// what is used.
const guardJS = `(function (max, why) {
	'use strict';
	const refuse = (n) => { if (n > max) throw new RangeError(why); return n; };
	const apply = Reflect.apply, construct = Reflect.construct, str = String, num = Number, from = Array.from;
	const wrap = (proto, name, make) => {
		const f = proto[name];
		if (typeof f !== 'function') return;
		Object.defineProperty(proto, name, { value: make(f), writable: true, configurable: true, enumerable: false });
	};
	wrap(String.prototype, 'repeat', (f) => function repeat(n) {
		const s = str(this); n = num(n);
		refuse(s.length * n);
		return apply(f, s, [n]);
	});
	for (const name of ['padStart', 'padEnd'])
		wrap(String.prototype, name, (f) => function (n, fill) {
			n = refuse(num(n));
			return apply(f, this, fill === undefined ? [n] : [n, fill]);
		});
	for (const name of ['fill', 'concat', 'slice', 'splice', 'reverse', 'sort', 'copyWithin', 'flat', 'toReversed', 'toSorted', 'toSpliced', 'with'])
		wrap(Array.prototype, name, (f) => function (...a) {
			if (this != null) refuse(this.length);
			return apply(f, this, a);
		});
	wrap(Array.prototype, 'join', (f) => function join(sep) {
		sep = sep === undefined ? ',' : str(sep);
		if (this != null) {
			const n = refuse(this.length);
			let size = refuse(n * sep.length);
			for (let i = 0; i < n; i++) if (typeof this[i] === 'string') size += this[i].length;
			refuse(size);
		}
		return apply(f, this, [sep]);
	});
	// The typed arrays are wrapped the first time one is named: most scripts
	// never do, and a runtime is made for each expression.
	let ready = false;
	const own = Object.create(null);
	const names = ['ArrayBuffer', 'Int8Array', 'Uint8Array', 'Uint8ClampedArray', 'Int16Array', 'Uint16Array',
		'Int32Array', 'Uint32Array', 'Float32Array', 'Float64Array', 'BigInt64Array', 'BigUint64Array'];
	const define = Object.defineProperty, inherit = Object.setPrototypeOf;
	const wrapAll = () => {
		ready = true;
		const size = Object.getOwnPropertyDescriptor(own.ArrayBuffer.prototype, 'byteLength').get;
		const isView = own.ArrayBuffer.isView;
		const isBuffer = (v) => { try { apply(size, v, []); return true; } catch (e) { return false; } };
		for (const name of names) {
			const C = own[name];
			const W = function (...a) {
				if (new.target === undefined) throw new TypeError(name + ' needs new');
				const v = a[0];
				if (a.length > 0) {
					if (typeof v !== 'object' || v === null || name === 'ArrayBuffer') a[0] = refuse(num(v));
					else if (!isView(v) && !isBuffer(v)) a[0] = from(v);
				}
				return construct(C, a, new.target === W ? C : new.target);
			};
			define(W, 'name', { value: name });
			define(W, 'prototype', { value: C.prototype, writable: false });
			define(C.prototype, 'constructor', { value: W, writable: true, configurable: true, enumerable: false });
			inherit(W, C);
			own[name] = W;
		}
	};
	for (const name of names) {
		own[name] = globalThis[name];
		define(globalThis, name, {
			configurable: true, enumerable: false,
			get() { if (!ready) wrapAll(); return own[name]; },
			set(v) { define(globalThis, name, { value: v, writable: true, configurable: true, enumerable: false }); }
		});
	}
})`

var guardProgram = sync.OnceValue(func() *goja.Program { return goja.MustCompile("guard", guardJS, true) })

// guardMemory puts the limits on a new runtime.
func guardMemory(rt *goja.Runtime) {
	v, err := rt.RunProgram(guardProgram())
	if err != nil {
		panic(err)
	}
	f, _ := goja.AssertFunction(v)
	if _, err := f(goja.Undefined(), rt.ToValue(maxPiece), rt.ToValue(tooMuchMemory)); err != nil {
		panic(err)
	}
}
