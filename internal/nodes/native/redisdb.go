package native

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/gomodule/redigo/redis"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// The user's own Redis (or a compatible server), reached through a
// connection. The step does one thing per item.

// redisPool opens connections as the credential says, through dial. A
// connection that broke is not used again; the next item gets a new one.
func redisPool(cred map[string]any, dial func(ctx context.Context, addr string) (net.Conn, error)) (*redis.Pool, error) {
	host := credString(cred, "host")
	if host == "" {
		return nil, errors.New("the connection has no host")
	}
	port := credString(cred, "port")
	if port == "" || port == "0" {
		port = "6379"
	}
	db, _ := strconv.Atoi(credString(cred, "database"))
	opts := []redis.DialOption{
		redis.DialUsername(credString(cred, "username")), redis.DialPassword(credString(cred, "password")), redis.DialDatabase(db),
		redis.DialReadTimeout(30 * time.Second), redis.DialWriteTimeout(30 * time.Second),
		redis.DialContextFunc(func(ctx context.Context, _, addr string) (net.Conn, error) {
			ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			return dial(ctx, addr)
		}),
	}
	if cred["tls"] == true {
		opts = append(opts, redis.DialUseTLS(true), redis.DialTLSConfig(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}))
	}
	return &redis.Pool{MaxIdle: 1, DialContext: func(ctx context.Context) (redis.Conn, error) {
		return redis.DialContext(ctx, "tcp", net.JoinHostPort(host, port), opts...)
	}}, nil
}

// redisRisk is the risk of each operation.
var redisRisk = map[string]nodes.Risk{
	"get": nodes.RiskRead, "exists": nodes.RiskRead, "keys": nodes.RiskRead, "hashGet": nodes.RiskRead, "listRead": nodes.RiskRead,
	"set": nodes.RiskWrite, "increment": nodes.RiskWrite, "expire": nodes.RiskWrite, "hashSet": nodes.RiskWrite,
	"push": nodes.RiskWrite, "pop": nodes.RiskWrite, "publish": nodes.RiskWrite,
	"delete": nodes.RiskDestructive, "command": nodes.RiskDestructive,
}

func redisRun() nodes.Node {
	show := func(ops ...string) map[string][]string { return map[string][]string{"operation": ops} }
	return define(nodes.Descriptor{
		Type: "redis.run", DisplayName: "Redis: read or write", Category: "data", Layer: "data", Product: "Redis", Brand: "redis", Icon: "database",
		Risk: nodes.RiskWrite, Credentials: []string{"redis"},
		RiskBy:      &nodes.RiskBy{Param: "operation", Values: redisRisk},
		Description: "Reads or changes a value on your Redis server: keys, counters, lists, hashes and messages to channels.",
		Params: []nodes.ParamSpec{
			{Name: "operation", Label: "Do", Type: nodes.TOptions, Default: "get", NoExpr: true, Options: []nodes.Option{
				{Value: "get", Label: "Read a value"}, {Value: "set", Label: "Save a value"}, {Value: "delete", Label: "Delete keys"},
				{Value: "exists", Label: "Check that a key exists"}, {Value: "increment", Label: "Add to a counter"},
				{Value: "expire", Label: "Set when a key ends"}, {Value: "keys", Label: "Find keys"},
				{Value: "hashGet", Label: "Read a hash"}, {Value: "hashSet", Label: "Save fields of a hash"},
				{Value: "push", Label: "Add to a list"}, {Value: "pop", Label: "Take from a list"}, {Value: "listRead", Label: "Read a list"},
				{Value: "publish", Label: "Send to a channel"}, {Value: "command", Label: "Another command"}}},
			{Name: "key", Label: "Key", Type: nodes.TString, ShowIf: show("get", "set", "delete", "exists", "increment", "expire", "hashGet", "hashSet", "push", "pop", "listRead"),
				Description: "For Delete keys, several may be given separated by spaces."},
			{Name: "value", Label: "Value", Type: nodes.TString, Multiline: true, ShowIf: show("set", "push", "publish"),
				Description: "Text; an object or list is saved as JSON."},
			{Name: "seconds", Label: "Ends after (seconds)", Type: nodes.TNumber, ShowIf: show("set", "expire"), Description: "Empty or 0 keeps the value until it is deleted."},
			{Name: "onlyNew", Advanced: true, Label: "Only if the key does not exist", Type: nodes.TBoolean, Default: false, ShowIf: show("set"),
				Description: "A simple lock: the step tells whether it saved."},
			{Name: "amount", Label: "Add", Type: nodes.TNumber, Default: 1, ShowIf: show("increment")},
			{Name: "pattern", Label: "Keys like", Type: nodes.TString, Default: "*", Placeholder: "orders:*", ShowIf: show("keys")},
			{Name: "limit", Label: "At most", Type: nodes.TNumber, Default: 100, ShowIf: show("keys", "listRead")},
			{Name: "fields", Label: "Fields", Type: nodes.TJSON, ShowIf: show("hashSet"), Description: "An object of field and value."},
			{Name: "side", Label: "At", Type: nodes.TOptions, Default: "end", ShowIf: show("push", "pop"), Options: []nodes.Option{
				{Value: "end", Label: "The end"}, {Value: "start", Label: "The start"}}},
			{Name: "channel", Label: "Channel", Type: nodes.TString, ShowIf: show("publish")},
			{Name: "args", Label: "Command", Type: nodes.TJSON, ShowIf: show("command"), Placeholder: `["ZADD", "scores", 10, "ana"]`,
				Description: "The command and its arguments as a list."},
		},
		AgentHints: `Needs a credential of type redis. Runs once per item. Output by operation: get {key, value, found} (value parsed when it is JSON); set {key, saved}; delete {deleted}; exists {key, exists}; ` +
			`increment {key, value}; expire {key, set}; keys one item per key {key}; hashGet {key, found, fields:{...}}; hashSet {key, added}; push {key, length}; pop {key, value, found}; ` +
			`listRead one item per element {index, value}; publish {channel, receivers}; command {result}. Example: {"operation":"set","key":"order:{{ $json.id }}","value":"{{ $json }}","seconds":3600}.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		_, cred, err := c.Credential()
		if err != nil {
			return nil, err
		}
		if cred == nil {
			return nil, errors.New("choose a Redis connection")
		}
		pool, err := redisPool(cred, c.Dial)
		if err != nil {
			return nil, err
		}
		defer pool.Close()
		op := str(c.Raw("operation"))
		if c.Check() && redisRisk[op] != nodes.RiskRead {
			return nodes.Main([]domain.Item{{"wouldRun": op}}), nil
		}
		out, err := perItem(c, 1, func(i int, _ domain.Item) ([]domain.Item, error) {
			ctx, cancel := context.WithTimeout(c.Ctx(), time.Minute)
			defer cancel()
			conn, err := pool.GetContext(ctx)
			if err != nil {
				return nil, err
			}
			defer conn.Close()
			return redisDo(ctx, conn, c, op, i)
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}

// redisText is how a value is stored: text as it is, anything else as JSON.
func redisText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	}
	return jsonText(v)
}

// redisValue reads a stored value back: JSON objects and lists are parsed.
func redisValue(s string) any {
	t := strings.TrimSpace(s)
	if len(t) > 1 && (t[0] == '{' || t[0] == '[') {
		if v, ok := parseJSON(t); ok {
			return v
		}
	}
	return s
}

// redisParams is what an operation reads of the step's settings.
type redisParams interface {
	String(name string, i int) (string, error)
	Number(name string, i int) (float64, error)
	Bool(name string, i int) (bool, error)
	Param(name string, i int) (any, error)
}

func redisDo(ctx context.Context, conn redis.Conn, c redisParams, op string, i int) ([]domain.Item, error) {
	key, _ := c.String("key", i)
	key = strings.TrimSpace(key)
	need := func() error {
		if key == "" {
			return errors.New("give the key")
		}
		return nil
	}
	do := func(cmd string, args ...any) (any, error) { return redis.DoContext(conn, ctx, cmd, args...) }
	one := func(it domain.Item) ([]domain.Item, error) { return []domain.Item{it}, nil }
	limit := func() int64 {
		n, _ := c.Number("limit", i)
		if n <= 0 || n > 10000 {
			return 100
		}
		return int64(n)
	}
	start, _ := c.String("side", i)
	atStart := start == "start"
	switch op {
	case "get":
		if err := need(); err != nil {
			return nil, err
		}
		v, err := redis.String(do("GET", key))
		if errors.Is(err, redis.ErrNil) {
			return one(domain.Item{"key": key, "value": nil, "found": false})
		}
		if err != nil {
			return nil, err
		}
		return one(domain.Item{"key": key, "value": redisValue(v), "found": true})
	case "set":
		if err := need(); err != nil {
			return nil, err
		}
		val, err := c.Param("value", i)
		if err != nil {
			return nil, err
		}
		args := []any{key, redisText(val)}
		if secs, _ := c.Number("seconds", i); secs > 0 {
			args = append(args, "PX", redisMillis(secs))
		}
		if only, _ := c.Bool("onlyNew", i); only {
			args = append(args, "NX")
		}
		// Without an answer, the key was already there (onlyNew).
		res, err := do("SET", args...)
		if err != nil {
			return nil, err
		}
		return one(domain.Item{"key": key, "saved": res != nil})
	case "delete":
		keys := strings.Fields(key)
		if len(keys) == 0 {
			return nil, errors.New("give the key")
		}
		n, err := redis.Int64(do("DEL", redis.Args{}.AddFlat(keys)...))
		if err != nil {
			return nil, err
		}
		return one(domain.Item{"deleted": float64(n)})
	case "exists":
		if err := need(); err != nil {
			return nil, err
		}
		n, err := redis.Int64(do("EXISTS", key))
		if err != nil {
			return nil, err
		}
		return one(domain.Item{"key": key, "exists": n > 0})
	case "increment":
		if err := need(); err != nil {
			return nil, err
		}
		by, err := c.Number("amount", i)
		if err != nil {
			return nil, err
		}
		if by == float64(int64(by)) {
			v, err := redis.Int64(do("INCRBY", key, int64(by)))
			if err != nil {
				return nil, err
			}
			return one(domain.Item{"key": key, "value": float64(v)})
		}
		v, err := redis.Float64(do("INCRBYFLOAT", key, redisArg(by)))
		if err != nil {
			return nil, err
		}
		return one(domain.Item{"key": key, "value": v})
	case "expire":
		if err := need(); err != nil {
			return nil, err
		}
		secs, _ := c.Number("seconds", i)
		var ok bool
		var err error
		if secs <= 0 {
			ok, err = redis.Bool(do("PERSIST", key))
		} else {
			ok, err = redis.Bool(do("PEXPIRE", key, redisMillis(secs)))
		}
		if err != nil {
			return nil, err
		}
		return one(domain.Item{"key": key, "set": ok})
	case "keys":
		pattern, _ := c.String("pattern", i)
		if pattern == "" {
			pattern = "*"
		}
		max := limit()
		out := []domain.Item{}
		// SCAN, not KEYS: it does not stop a large server while it looks.
		for cursor := "0"; ; {
			res, err := redis.Values(do("SCAN", cursor, "MATCH", pattern, "COUNT", 500))
			if err != nil {
				return nil, err
			}
			var keys []string
			if _, err := redis.Scan(res, &cursor, &keys); err != nil {
				return nil, err
			}
			for _, k := range keys {
				if int64(len(out)) == max {
					return out, nil
				}
				out = append(out, domain.Item{"key": k})
			}
			if cursor == "0" {
				return out, nil
			}
		}
	case "hashGet":
		if err := need(); err != nil {
			return nil, err
		}
		m, err := redis.StringMap(do("HGETALL", key))
		if err != nil {
			return nil, err
		}
		fields := map[string]any{}
		for k, v := range m {
			fields[k] = redisValue(v)
		}
		return one(domain.Item{"key": key, "found": len(m) > 0, "fields": fields})
	case "hashSet":
		if err := need(); err != nil {
			return nil, err
		}
		v, err := c.Param("fields", i)
		if err != nil {
			return nil, err
		}
		if s, ok := v.(string); ok {
			v, _ = parseJSON(s)
		}
		m, ok := v.(map[string]any)
		if !ok || len(m) == 0 {
			return nil, errors.New("fields must be an object of field and value")
		}
		args := []any{key}
		for k, x := range m {
			args = append(args, k, redisText(x))
		}
		n, err := redis.Int64(do("HSET", args...))
		if err != nil {
			return nil, err
		}
		return one(domain.Item{"key": key, "added": float64(n)})
	case "push":
		if err := need(); err != nil {
			return nil, err
		}
		val, err := c.Param("value", i)
		if err != nil {
			return nil, err
		}
		var n int64
		if atStart {
			n, err = redis.Int64(do("LPUSH", key, redisText(val)))
		} else {
			n, err = redis.Int64(do("RPUSH", key, redisText(val)))
		}
		if err != nil {
			return nil, err
		}
		return one(domain.Item{"key": key, "length": float64(n)})
	case "pop":
		if err := need(); err != nil {
			return nil, err
		}
		var v string
		var err error
		if atStart {
			v, err = redis.String(do("LPOP", key))
		} else {
			v, err = redis.String(do("RPOP", key))
		}
		if errors.Is(err, redis.ErrNil) {
			return one(domain.Item{"key": key, "value": nil, "found": false})
		}
		if err != nil {
			return nil, err
		}
		return one(domain.Item{"key": key, "value": redisValue(v), "found": true})
	case "listRead":
		if err := need(); err != nil {
			return nil, err
		}
		vals, err := redis.Strings(do("LRANGE", key, 0, limit()-1))
		if err != nil {
			return nil, err
		}
		out := make([]domain.Item, len(vals))
		for k, v := range vals {
			out[k] = domain.Item{"index": float64(k), "value": redisValue(v)}
		}
		return out, nil
	case "publish":
		ch, _ := c.String("channel", i)
		if strings.TrimSpace(ch) == "" {
			return nil, errors.New("give the channel")
		}
		val, err := c.Param("value", i)
		if err != nil {
			return nil, err
		}
		n, err := redis.Int64(do("PUBLISH", ch, redisText(val)))
		if err != nil {
			return nil, err
		}
		return one(domain.Item{"channel": ch, "receivers": float64(n)})
	case "command":
		v, err := c.Param("args", i)
		if err != nil {
			return nil, err
		}
		if s, ok := v.(string); ok {
			v, _ = parseJSON(s)
		}
		args, ok := v.([]any)
		if !ok || len(args) == 0 {
			return nil, errors.New(`the command must be a list such as ["ZADD", "scores", 10, "ana"]`)
		}
		words := make([]string, len(args))
		send := make([]any, len(args))
		for k, a := range args {
			words[k] = redisArg(a)
			send[k] = words[k]
		}
		res, err := do(words[0], send[1:]...)
		if err != nil {
			return nil, err
		}
		return one(domain.Item{"result": redisShape(words, redisPlain(res))})
	}
	return nil, fmt.Errorf("unknown operation %q", op)
}

// redisMillis is a time in whole milliseconds, one at least.
func redisMillis(secs float64) int64 { return max(int64(secs*1000), 1) }

// redisArg is an argument as the server reads it.
func redisArg(v any) string {
	switch x := v.(type) {
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		if x {
			return "1"
		}
		return "0"
	}
	return redisText(v)
}

// redisPlain turns an answer into plain values (text, numbers, lists).
func redisPlain(v any) any {
	switch x := v.(type) {
	case []byte:
		return string(x)
	case int64:
		return float64(x)
	case redis.Error:
		return x.Error()
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = redisPlain(e)
		}
		return out
	}
	return v
}

func jsonText(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

func parseJSON(s string) (any, bool) {
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return nil, false
	}
	return v, true
}
