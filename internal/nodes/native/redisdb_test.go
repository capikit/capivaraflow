package native

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

type fakeParams map[string]any

func (f fakeParams) Param(n string, _ int) (any, error) { return f[n], nil }
func (f fakeParams) String(n string, _ int) (string, error) {
	if f[n] == nil {
		return "", nil
	}
	return fmt.Sprint(f[n]), nil
}
func (f fakeParams) Number(n string, _ int) (float64, error) { v, _ := f[n].(float64); return v, nil }
func (f fakeParams) Bool(n string, _ int) (bool, error)      { v, _ := f[n].(bool); return v, nil }

func TestRedisOperations(t *testing.T) {
	srv := miniredis.RunT(t)
	opt, err := redisOptions(map[string]any{"host": srv.Host(), "port": srv.Port()})
	if err != nil {
		t.Fatal(err)
	}
	rdb := redis.NewClient(opt)
	defer rdb.Close()
	do := func(op string, p fakeParams) []map[string]any {
		t.Helper()
		out, err := redisDo(context.Background(), rdb, p, op, 0)
		if err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		res := make([]map[string]any, len(out))
		for i, it := range out {
			res[i] = it
		}
		return res
	}
	one := func(op string, p fakeParams, want map[string]any) {
		t.Helper()
		if got := do(op, p); len(got) != 1 || !reflect.DeepEqual(got[0], want) {
			t.Errorf("%s = %v, want %v", op, got, want)
		}
	}
	order := map[string]any{"id": float64(7), "items": []any{"tea"}}
	one("get", fakeParams{"key": "order:7"}, map[string]any{"key": "order:7", "value": nil, "found": false})
	one("set", fakeParams{"key": "order:7", "value": order, "seconds": float64(60)}, map[string]any{"key": "order:7", "saved": true})
	one("get", fakeParams{"key": "order:7"}, map[string]any{"key": "order:7", "value": order, "found": true})
	if ttl := srv.TTL("order:7"); ttl.Seconds() != 60 {
		t.Errorf("ttl = %v", ttl)
	}
	one("set", fakeParams{"key": "order:7", "value": "x", "onlyNew": true}, map[string]any{"key": "order:7", "saved": false})
	one("expire", fakeParams{"key": "order:7"}, map[string]any{"key": "order:7", "set": true})
	one("exists", fakeParams{"key": "order:7"}, map[string]any{"key": "order:7", "exists": true})
	one("increment", fakeParams{"key": "n", "amount": float64(2)}, map[string]any{"key": "n", "value": float64(2)})
	one("increment", fakeParams{"key": "n", "amount": 0.5}, map[string]any{"key": "n", "value": 2.5})
	one("hashSet", fakeParams{"key": "h", "fields": map[string]any{"name": "Ana", "tags": []any{"a"}}}, map[string]any{"key": "h", "added": float64(2)})
	one("hashGet", fakeParams{"key": "h"}, map[string]any{"key": "h", "found": true, "fields": map[string]any{"name": "Ana", "tags": []any{"a"}}})
	one("push", fakeParams{"key": "q", "value": "a"}, map[string]any{"key": "q", "length": float64(1)})
	one("push", fakeParams{"key": "q", "value": "b"}, map[string]any{"key": "q", "length": float64(2)})
	one("push", fakeParams{"key": "q", "value": "first", "side": "start"}, map[string]any{"key": "q", "length": float64(3)})
	if got := do("listRead", fakeParams{"key": "q"}); len(got) != 3 || got[0]["value"] != "first" || got[2]["index"] != float64(2) {
		t.Errorf("listRead = %v", got)
	}
	one("pop", fakeParams{"key": "q", "side": "start"}, map[string]any{"key": "q", "value": "first", "found": true})
	one("pop", fakeParams{"key": "none"}, map[string]any{"key": "none", "value": nil, "found": false})
	if got := do("keys", fakeParams{"pattern": "order:*"}); len(got) != 1 || got[0]["key"] != "order:7" {
		t.Errorf("keys = %v", got)
	}
	one("publish", fakeParams{"channel": "news", "value": "hi"}, map[string]any{"channel": "news", "receivers": float64(0)})
	one("command", fakeParams{"args": `["LLEN", "q"]`}, map[string]any{"result": float64(2)})
	one("delete", fakeParams{"key": "order:7 n missing"}, map[string]any{"deleted": float64(2)})
	for op, p := range map[string]fakeParams{"get": {}, "command": {"args": "x"}, "hashSet": {"key": "h"}, "publish": {}, "nope": {}} {
		if _, err := redisDo(context.Background(), rdb, p, op, 0); err == nil {
			t.Errorf("%s with %v passed", op, p)
		}
	}
}
