package native

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"reflect"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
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

func plainDial(ctx context.Context, addr string) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
}

func TestRedisOperations(t *testing.T) {
	srv := miniredis.RunT(t)
	pool, err := redisPool(map[string]any{"host": srv.Host(), "port": srv.Port()}, plainDial)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	rdb := pool.Get()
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

// The connection signs in, picks its database, and speaks TLS when asked,
// checking who answers.
func TestRedisConnection(t *testing.T) {
	ctx := context.Background()
	srv := miniredis.RunT(t)
	srv.RequireUserAuth("ana", "right")
	cred := map[string]any{"host": srv.Host(), "port": srv.Port(), "username": "ana", "password": "right", "database": "2"}
	pool, err := redisPool(cred, plainDial)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	conn, err := pool.GetContext(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := redisDo(ctx, conn, fakeParams{"key": "k", "value": "v"}, "set", 0); err != nil {
		t.Fatal(err)
	}
	conn.Close()
	if v, _ := srv.DB(2).Get("k"); v != "v" {
		t.Error("not in database 2")
	}
	cred["password"] = "wrong"
	pool, _ = redisPool(cred, plainDial)
	if _, err := pool.GetContext(ctx); err == nil {
		t.Error("a wrong password got in")
	}
	if _, err := redisPool(map[string]any{}, plainDial); err == nil {
		t.Error("no host")
	}
	// A server with a password and no users: the form does not ask for one.
	alone := miniredis.RunT(t)
	alone.RequireAuth("right")
	pool, _ = redisPool(map[string]any{"host": alone.Host(), "port": alone.Port(), "username": "", "password": "right"}, plainDial)
	if _, err := pool.GetContext(ctx); err != nil {
		t.Errorf("without a user name: %v", err)
	}
	for _, c := range Credentials() {
		for _, f := range c.Fields {
			if c.Name == "redis" && f.Name == "username" && f.Required {
				t.Error("the form asks for a user name that many servers do not have")
			}
		}
	}

	hello := make(chan byte, 1)
	pool, _ = redisPool(map[string]any{"host": "redis.example.com", "port": "0", "tls": true}, func(_ context.Context, addr string) (net.Conn, error) {
		if addr != "redis.example.com:6379" {
			t.Errorf("address %s", addr)
		}
		a, b := net.Pipe()
		go func() {
			first := make([]byte, 1)
			_, _ = b.Read(first)
			hello <- first[0]
			b.Close()
		}()
		return a, nil
	})
	if _, err := pool.GetContext(ctx); err == nil {
		t.Error("a server without TLS was accepted")
	}
	if got := <-hello; got != 22 { // a TLS handshake record
		t.Errorf("the first byte sent is %d: not TLS (version %x expected at least)", got, tls.VersionTLS12)
	}
}

// Answers of any command keep one form, whatever the server's version sends.
func TestRedisAnswers(t *testing.T) {
	for _, c := range []struct {
		cmd  string
		in   any
		want string
	}{
		{"hgetall h", []any{"a", "1", "b", "x"}, `{"a":"1","b":"x"}`},
		{"CONFIG GET save", []any{"save", ""}, `{"save":""}`},
		{"XINFO GROUPS s", []any{[]any{"name", "g"}}, `[{"name":"g"}]`},
		{"GEOPOS g a b", []any{[]any{"1.5", "2"}, nil}, `[[1.5,2],null]`},
		{"MEMORY STATS", []any{"peak", 2.0, "ratio", "1.5"}, `{"peak":2,"ratio":1.5}`},
		{"CONFIG SET save x", "OK", `"OK"`},
		{"XREAD STREAMS s 0", []any{[]any{"s", []any{"e"}}}, `{"s":["e"]}`},
		{"XREAD STREAMS s 0", nil, `null`},
		{"ZSCORE z a", "1.5", `1.5`},
		{"ZSCORE z a", nil, `null`},
		{"ZADD z INCR 1 a", "2.5", `2.5`},
		{"ZADD z 1 a", 1.0, `1`},
		{"ZMSCORE z a b", []any{"1", nil}, `[1,null]`},
		{"ZPOPMIN z", []any{"a", "1"}, `["a",1]`},
		{"ZPOPMAX z 2", []any{"b", "2", "a", "1"}, `[["b",2],["a",1]]`},
		{"ZRANK z a WITHSCORE", []any{0.0, "1"}, `[0,1]`},
		{"BZPOPMIN z 1", []any{"z", "a", "1"}, `["z","a",1]`},
		{"HRANDFIELD h 1 WITHVALUES", []any{"a", "1"}, `[["a","1"]]`},
		{"ZRANGE z 0 -1 withscores", []any{"a", "1"}, `[["a",1]]`},
		{"ZRANGE z 0 -1", []any{"a", "1"}, `["a","1"]`},
		{"ZRANGE z 0 -1 WITHSCORES", []any{"a"}, `["a"]`},
		{"HGETALL h", "odd", `"odd"`},
		{"PING", "PONG", `"PONG"`},
	} {
		if got := jsonText(redisShape(strings.Fields(c.cmd), c.in)); got != c.want {
			t.Errorf("%s: %s, want %s", c.cmd, got, c.want)
		}
	}
	for in, want := range map[any]string{1e6: "1000000", 0.25: "0.25", true: "1", false: "0", "x": "x"} {
		if got := redisArg(in); got != want {
			t.Errorf("argument %v is %q", in, got)
		}
	}
	if redisMillis(0.0001) != 1 || redisMillis(1.5) != 1500 {
		t.Error("times")
	}
}
