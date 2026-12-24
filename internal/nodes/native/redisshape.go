package native

import (
	"slices"
	"strconv"
	"strings"
)

// redisShape gives a command's answer the form a newer server gives it
// (RESP3): fields and values as an object, scores as numbers, members with
// their scores in pairs. The server sends flat lists of text.
func redisShape(cmd []string, v any) any {
	for i := range cmd {
		cmd[i] = strings.ToUpper(cmd[i])
	}
	has := func(word string) bool { return len(cmd) > 2 && slices.Contains(cmd[2:], word) }
	list, isList := v.([]any)
	switch cmd[0] {
	case "HGETALL":
		return redisObject(list, isList, v)
	case "CONFIG", "ACL", "MEMORY", "XINFO":
		switch strings.Join(cmd[:min(2, len(cmd))], " ") {
		case "MEMORY STATS": // counts and ratios
			for i := 1; i < len(list); i += 2 {
				list[i] = redisNumber(list[i])
			}
			return redisObject(list, isList, v)
		case "CONFIG GET", "ACL GETUSER", "XINFO STREAM":
			return redisObject(list, isList, v)
		case "XINFO GROUPS", "XINFO CONSUMERS":
			for i, e := range list {
				l, ok := e.([]any)
				list[i] = redisObject(l, ok, e)
			}
		}
	case "GEOPOS":
		for _, e := range list {
			if at, ok := e.([]any); ok {
				for i := range at {
					at[i] = redisNumber(at[i])
				}
			}
		}
	case "XREAD", "XREADGROUP": // [[stream, entries], ...]
		out := map[string]any{}
		for _, e := range list {
			if p, ok := e.([]any); ok && len(p) == 2 {
				out[redisText(p[0])] = p[1]
			}
		}
		if isList {
			return out
		}
	case "ZSCORE", "ZINCRBY":
		return redisNumber(v)
	case "ZADD":
		if has("INCR") {
			return redisNumber(v)
		}
	case "ZMSCORE":
		for i := range list {
			list[i] = redisNumber(list[i])
		}
	case "ZPOPMIN", "ZPOPMAX":
		if len(cmd) > 2 {
			return redisPairs(list, true, v)
		}
		if len(list) == 2 {
			list[1] = redisNumber(list[1])
		}
	case "ZRANK", "ZREVRANK":
		if len(list) == 2 {
			list[1] = redisNumber(list[1])
		}
	case "BZPOPMIN", "BZPOPMAX":
		if len(list) == 3 {
			list[2] = redisNumber(list[2])
		}
	case "HRANDFIELD":
		if has("WITHVALUES") {
			return redisPairs(list, false, v)
		}
	case "ZRANGE", "ZREVRANGE", "ZRANGEBYSCORE", "ZREVRANGEBYSCORE", "ZRANDMEMBER", "ZUNION", "ZINTER", "ZDIFF":
		if has("WITHSCORES") {
			return redisPairs(list, true, v)
		}
	}
	return v
}

func redisObject(list []any, isList bool, v any) any {
	if !isList || len(list)%2 != 0 {
		return v
	}
	out := map[string]any{}
	for i := 0; i < len(list); i += 2 {
		out[redisText(list[i])] = list[i+1]
	}
	return out
}

func redisPairs(list []any, scores bool, v any) any {
	if list == nil || len(list)%2 != 0 {
		return v
	}
	out := make([]any, 0, len(list)/2)
	for i := 0; i < len(list); i += 2 {
		second := list[i+1]
		if scores {
			second = redisNumber(second)
		}
		out = append(out, []any{list[i], second})
	}
	return out
}

func redisNumber(v any) any {
	if s, ok := v.(string); ok {
		if n, err := strconv.ParseFloat(s, 64); err == nil {
			return n
		}
	}
	return v
}
