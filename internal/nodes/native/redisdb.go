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

	"github.com/redis/go-redis/v9"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// The user's own Redis (or a compatible server), reached through a
// connection. The step does one thing per item.

func redisOptions(cred map[string]any) (*redis.Options, error) {
	host := credString(cred, "host")
	if host == "" {
		return nil, errors.New("the connection has no host")
	}
	port := credString(cred, "port")
	if port == "" || port == "0" {
		port = "6379"
	}
	db, _ := strconv.Atoi(credString(cred, "database"))
	o := &redis.Options{Addr: net.JoinHostPort(host, port), Username: credString(cred, "username"), Password: credString(cred, "password"),
		DB: db, DialTimeout: 15 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, MaxRetries: 1, PoolSize: 2}
	if cred["tls"] == true {
		o.TLSConfig = &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	}
	return o, nil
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
			{Name: "onlyNew", Label: "Only if the key does not exist", Type: nodes.TBoolean, Default: false, ShowIf: show("set"),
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
		opt, err := redisOptions(cred)
		if err != nil {
			return nil, err
		}
		dial := c.Dial
		opt.Dialer = func(ctx context.Context, _, addr string) (net.Conn, error) { return dial(ctx, addr) }
		rdb := redis.NewClient(opt)
		defer rdb.Close()
		op := str(c.Raw("operation"))
		if c.Check() && redisRisk[op] != nodes.RiskRead {
			return nodes.Main([]domain.Item{{"wouldRun": op}}), nil
		}
		out, err := perItem(c, 1, func(i int, _ domain.Item) ([]domain.Item, error) {
			ctx, cancel := context.WithTimeout(c.Ctx(), time.Minute)
			defer cancel()
			return redisDo(ctx, rdb, c, op, i)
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

func redisDo(ctx context.Context, rdb *redis.Client, c redisParams, op string, i int) ([]domain.Item, error) {
	key, _ := c.String("key", i)
	key = strings.TrimSpace(key)
	need := func() error {
		if key == "" {
			return errors.New("give the key")
		}
		return nil
	}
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
		v, err := rdb.Get(ctx, key).Result()
		if errors.Is(err, redis.Nil) {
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
		secs, _ := c.Number("seconds", i)
		ttl := time.Duration(secs * float64(time.Second))
		if only, _ := c.Bool("onlyNew", i); only {
			ok, err := rdb.SetNX(ctx, key, redisText(val), ttl).Result()
			if err != nil {
				return nil, err
			}
			return one(domain.Item{"key": key, "saved": ok})
		}
		if err := rdb.Set(ctx, key, redisText(val), ttl).Err(); err != nil {
			return nil, err
		}
		return one(domain.Item{"key": key, "saved": true})
	case "delete":
		keys := strings.Fields(key)
		if len(keys) == 0 {
			return nil, errors.New("give the key")
		}
		n, err := rdb.Del(ctx, keys...).Result()
		if err != nil {
			return nil, err
		}
		return one(domain.Item{"deleted": float64(n)})
	case "exists":
		if err := need(); err != nil {
			return nil, err
		}
		n, err := rdb.Exists(ctx, key).Result()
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
			v, err := rdb.IncrBy(ctx, key, int64(by)).Result()
			if err != nil {
				return nil, err
			}
			return one(domain.Item{"key": key, "value": float64(v)})
		}
		v, err := rdb.IncrByFloat(ctx, key, by).Result()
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
			ok, err = rdb.Persist(ctx, key).Result()
		} else {
			ok, err = rdb.Expire(ctx, key, time.Duration(secs*float64(time.Second))).Result()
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
		it := rdb.Scan(ctx, 0, pattern, 500).Iterator()
		for int64(len(out)) < max && it.Next(ctx) {
			out = append(out, domain.Item{"key": it.Val()})
		}
		return out, it.Err()
	case "hashGet":
		if err := need(); err != nil {
			return nil, err
		}
		m, err := rdb.HGetAll(ctx, key).Result()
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
		args := make([]any, 0, len(m)*2)
		for k, x := range m {
			args = append(args, k, redisText(x))
		}
		n, err := rdb.HSet(ctx, key, args...).Result()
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
			n, err = rdb.LPush(ctx, key, redisText(val)).Result()
		} else {
			n, err = rdb.RPush(ctx, key, redisText(val)).Result()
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
			v, err = rdb.LPop(ctx, key).Result()
		} else {
			v, err = rdb.RPop(ctx, key).Result()
		}
		if errors.Is(err, redis.Nil) {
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
		vals, err := rdb.LRange(ctx, key, 0, limit()-1).Result()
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
		n, err := rdb.Publish(ctx, ch, redisText(val)).Result()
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
		res, err := rdb.Do(ctx, args...).Result()
		if errors.Is(err, redis.Nil) {
			return one(domain.Item{"result": nil})
		}
		if err != nil {
			return nil, err
		}
		return one(domain.Item{"result": redisPlain(res)})
	}
	return nil, fmt.Errorf("unknown operation %q", op)
}

// redisPlain turns an answer into plain values (text, numbers, lists).
func redisPlain(v any) any {
	switch x := v.(type) {
	case int64:
		return float64(x)
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = redisPlain(e)
		}
		return out
	case map[any]any:
		out := map[string]any{}
		for k, e := range x {
			out[fmt.Sprint(k)] = redisPlain(e)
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
