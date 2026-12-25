package core

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"math/big"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

var hashAlgorithms = []nodes.Option{
	{Value: "sha256", Label: "SHA-256"}, {Value: "sha512", Label: "SHA-512"}, {Value: "sha384", Label: "SHA-384"},
	{Value: "sha1", Label: "SHA-1 (legacy)"}, {Value: "md5", Label: "MD5 (legacy)"},
}

func cryptoNode() nodes.Node {
	withValue := []string{"hash", "hmac", "base64Encode", "base64Decode", "urlEncode", "urlDecode", "hexEncode", "hexDecode"}
	return define(nodes.Descriptor{
		Type: "core.crypto", DisplayName: "Encode and hash", Category: "data", Icon: "shield-check", Kind: nodes.KindAction,
		Description: "Hashes, signs (HMAC), encodes and decodes text, and makes random strings and UUIDs.",
		Credentials: []string{"secretKey"}, CredentialOptional: true,
		Params: []nodes.ParamSpec{
			{Name: "operation", Label: "Operation", Type: nodes.TOptions, Default: "hash", NoExpr: true, Options: []nodes.Option{
				{Value: "hash", Label: "Hash"},
				{Value: "hmac", Label: "Sign with a secret (HMAC)"},
				{Value: "random", Label: "Random string"},
				{Value: "uuid", Label: "UUID"},
				{Value: "base64Encode", Label: "Base64 encode"},
				{Value: "base64Decode", Label: "Base64 decode"},
				{Value: "urlEncode", Label: "URL encode"},
				{Value: "urlDecode", Label: "URL decode"},
				{Value: "hexEncode", Label: "Hex encode"},
				{Value: "hexDecode", Label: "Hex decode"}}},
			{Name: "value", Label: "Value", Type: nodes.TString, Placeholder: "{{ $json.body }}", ShowIf: map[string][]string{"operation": withValue},
				Description: "Objects and lists are turned into JSON text first."},
			{Name: "algorithm", Label: "Algorithm", Type: nodes.TOptions, Default: "sha256", NoExpr: true, Options: hashAlgorithms,
				ShowIf: map[string][]string{"operation": {"hash", "hmac"}}},
			{Name: "secret", Label: "Secret", Type: nodes.TString, Secret: true, ShowIf: map[string][]string{"operation": {"hmac"}},
				Description: "Better: pick a Secret key connection, so the secret is stored encrypted."},
			{Name: "encoding", Advanced: true, Label: "Result as", Type: nodes.TOptions, Default: "hex", NoExpr: true, ShowIf: map[string][]string{"operation": {"hash", "hmac"}},
				Options: []nodes.Option{{Value: "hex", Label: "Hex"}, {Value: "base64", Label: "Base64"}, {Value: "base64url", Label: "Base64 URL-safe"}}},
			{Name: "variant", Advanced: true, Label: "Variant", Type: nodes.TOptions, Default: "standard", NoExpr: true, ShowIf: map[string][]string{"operation": {"base64Encode", "base64Decode"}},
				Options: []nodes.Option{{Value: "standard", Label: "Standard"}, {Value: "url", Label: "URL-safe without padding"}}},
			{Name: "urlMode", Advanced: true, Label: "Encode for", Type: nodes.TOptions, Default: "component", NoExpr: true, ShowIf: map[string][]string{"operation": {"urlEncode", "urlDecode"}},
				Options: []nodes.Option{
					{Value: "component", Label: "A value inside a URL (space as %20)"},
					{Value: "form", Label: "A form or query value (space as +)"},
					{Value: "path", Label: "A path segment"}}},
			{Name: "length", Label: "Length", Type: nodes.TNumber, Default: 16, ShowIf: map[string][]string{"operation": {"random"}}},
			{Name: "charset", Advanced: true, Label: "Characters", Type: nodes.TOptions, Default: "alphanumeric", NoExpr: true, ShowIf: map[string][]string{"operation": {"random"}},
				Options: []nodes.Option{
					{Value: "alphanumeric", Label: "Letters and digits"}, {Value: "letters", Label: "Letters"},
					{Value: "digits", Label: "Digits"}, {Value: "hex", Label: "Hex (0-9, a-f)"},
					{Value: "urlsafe", Label: "URL-safe (letters, digits, - and _)"}, {Value: "custom", Label: "Custom"}}},
			{Name: "characters", Advanced: true, Label: "Custom characters", Type: nodes.TString, NoExpr: true, ShowIf: map[string][]string{"charset": {"custom"}}},
			{Name: "output", Advanced: true, Label: "Result field", Type: nodes.TString, Placeholder: "automatic",
				Description: "Empty: hash, hmac, random, uuid or result."},
		},
		AgentHints: `Runs per item and adds the result to the item. Examples: {"operation":"hash","value":"{{ $json.email.toLowerCase() }}","algorithm":"md5"} (e.g. avatar ids); ` +
			`verify a webhook signature: {"operation":"hmac","value":"{{ $json.rawBody }}","algorithm":"sha256","encoding":"hex"} with a secretKey connection, then a Condition comparing $json.hmac with the header; ` +
			`{"operation":"random","length":32,"charset":"urlsafe","output":"token"}; {"operation":"uuid","output":"id"}; {"operation":"base64Decode","value":"{{ $json.data }}"}. ` +
			`Never put secrets in params: ask the user for a secretKey connection (field "secret").`,
	}, func(c nodes.Context) (nodes.Result, error) {
		op := rawString(c, "operation")
		in := itemsOrEmpty(c)
		out := make([]domain.Item, 0, len(in))
		for i, it := range in {
			v, field, err := cryptoOp(c, op, i)
			if err != nil {
				return nil, fmt.Errorf("item %d: %w", i, err)
			}
			name, err := outputName(c, i, field)
			if err != nil {
				return nil, err
			}
			m := copyItem(it)
			SetPath(m, name, v)
			out = append(out, m)
		}
		return nodes.Main(out), nil
	})
}

func cryptoOp(c nodes.Context, op string, i int) (any, string, error) {
	value := func() (string, error) {
		v, err := c.Param("value", i)
		return stringValue(v), err
	}
	switch op {
	case "uuid":
		return uuid.NewString(), "uuid", nil
	case "random":
		n, err := c.Number("length", i)
		if err != nil {
			return nil, "", err
		}
		set := rawString(c, "characters")
		if rawString(c, "charset") != "custom" {
			set = charsets[rawString(c, "charset")]
		}
		s, err := randomString(int(n), set)
		return s, "random", err
	case "hash", "hmac":
		s, err := value()
		if err != nil {
			return nil, "", err
		}
		newHash, err := hashFunc(rawString(c, "algorithm"))
		if err != nil {
			return nil, "", err
		}
		var h hash.Hash
		if op == "hmac" {
			secret, err := secretFor(c, i)
			if err != nil {
				return nil, "", err
			}
			h = hmac.New(newHash, []byte(secret))
		} else {
			h = newHash()
		}
		h.Write([]byte(s))
		return encodeBytes(h.Sum(nil), rawString(c, "encoding")), op, nil
	}
	s, err := value()
	if err != nil {
		return nil, "", err
	}
	switch op {
	case "base64Encode":
		if rawString(c, "variant") == "url" {
			return base64.RawURLEncoding.EncodeToString([]byte(s)), "result", nil
		}
		return base64.StdEncoding.EncodeToString([]byte(s)), "result", nil
	case "base64Decode":
		b, err := decodeBase64(s)
		return string(b), "result", err
	case "hexEncode":
		return hex.EncodeToString([]byte(s)), "result", nil
	case "hexDecode":
		b, err := hex.DecodeString(strings.TrimSpace(s))
		if err != nil {
			return nil, "", fmt.Errorf("not valid hex: %w", err)
		}
		return string(b), "result", nil
	case "urlEncode":
		switch rawString(c, "urlMode") {
		case "form":
			return url.QueryEscape(s), "result", nil
		case "path":
			return url.PathEscape(s), "result", nil
		}
		return strings.ReplaceAll(url.QueryEscape(s), "+", "%20"), "result", nil
	case "urlDecode":
		var r string
		var err error
		if rawString(c, "urlMode") == "path" {
			r, err = url.PathUnescape(s)
		} else {
			r, err = url.QueryUnescape(s)
		}
		if err != nil {
			return nil, "", fmt.Errorf("not valid URL encoding: %w", err)
		}
		return r, "result", nil
	}
	return nil, "", fmt.Errorf("unknown operation %q", op)
}

var charsets = map[string]string{
	"alphanumeric": "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789",
	"letters":      "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz",
	"digits":       "0123456789",
	"hex":          "0123456789abcdef",
	"urlsafe":      "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_",
}

func randomString(n int, set string) (string, error) {
	if n < 1 || n > 4096 {
		return "", fmt.Errorf("length must be between 1 and 4096")
	}
	runes := []rune(set)
	if len(runes) < 2 {
		return "", fmt.Errorf("give at least two characters to choose from")
	}
	max := big.NewInt(int64(len(runes)))
	out := make([]rune, n)
	for i := range out {
		k, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		out[i] = runes[k.Int64()]
	}
	return string(out), nil
}

func hashFunc(alg string) (func() hash.Hash, error) {
	switch alg {
	case "md5":
		return md5.New, nil
	case "sha1":
		return sha1.New, nil
	case "sha256", "":
		return sha256.New, nil
	case "sha384":
		return sha512.New384, nil
	case "sha512":
		return sha512.New, nil
	}
	return nil, fmt.Errorf("unknown algorithm %q", alg)
}

func encodeBytes(b []byte, enc string) string {
	switch enc {
	case "base64":
		return base64.StdEncoding.EncodeToString(b)
	case "base64url":
		return base64.RawURLEncoding.EncodeToString(b)
	}
	return hex.EncodeToString(b)
}

// decodeBase64 accepts standard and URL-safe Base64, with or without padding.
func decodeBase64(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	s = strings.NewReplacer("\n", "", "\r", "", " ", "").Replace(s)
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil {
			return b, nil
		}
	}
	return nil, fmt.Errorf("not valid Base64")
}

// secretFor reads the secret from the node's connection, else from the
// "secret" parameter.
func secretFor(c nodes.Context, i int) (string, error) {
	_, data, err := c.Credential()
	if err != nil {
		return "", err
	}
	if s := credText(data, "secret"); s != "" {
		return s, nil
	}
	s, err := c.String("secret", i)
	if err != nil {
		return "", err
	}
	if s == "" {
		return "", fmt.Errorf("no secret: pick a Secret key connection or fill in Secret")
	}
	return s, nil
}

func credText(m map[string]any, key string) string {
	if v, ok := m[key]; ok && v != nil {
		return fmt.Sprint(v)
	}
	return ""
}

// JWT (HMAC algorithms only, written with the standard library).

var jwtAlgs = map[string]func() hash.Hash{"HS256": sha256.New, "HS384": sha512.New384, "HS512": sha512.New}

func jwtNode() nodes.Node {
	return define(nodes.Descriptor{
		Type: "core.jwt", DisplayName: "Signed token (JWT)", Category: "data", Icon: "badge-check", Kind: nodes.KindAction,
		Description: "Creates, checks or reads JSON Web Tokens signed with a shared secret (HS256, HS384, HS512).",
		Credentials: []string{"secretKey"}, CredentialOptional: true,
		Outputs: []string{"main", "invalid"},
		Params: []nodes.ParamSpec{
			{Name: "operation", Label: "Operation", Type: nodes.TOptions, Default: "sign", NoExpr: true, Options: []nodes.Option{
				{Value: "sign", Label: "Create a token"},
				{Value: "verify", Label: "Check a token"},
				{Value: "decode", Label: "Read without checking"}}},
			{Name: "payload", Label: "Claims", Type: nodes.TJSON, Default: map[string]any{}, ShowIf: map[string][]string{"operation": {"sign"}},
				Description: "The token's content, as a JSON object."},
			{Name: "expiresIn", Label: "Valid for (seconds)", Type: nodes.TNumber, Default: 3600, ShowIf: map[string][]string{"operation": {"sign"}},
				Description: "0: never expires."},
			{Name: "token", Label: "Token", Type: nodes.TString, Placeholder: "{{ $json.headers.authorization }}",
				ShowIf: map[string][]string{"operation": {"verify", "decode"}}, Description: "A leading \"Bearer \" is removed."},
			{Name: "algorithm", Label: "Algorithm", Type: nodes.TOptions, Default: "HS256", NoExpr: true, ShowIf: map[string][]string{"operation": {"sign", "verify"}},
				Options: []nodes.Option{{Value: "HS256", Label: "HS256"}, {Value: "HS384", Label: "HS384"}, {Value: "HS512", Label: "HS512"}}},
			{Name: "secret", Label: "Secret", Type: nodes.TString, Secret: true, ShowIf: map[string][]string{"operation": {"sign", "verify"}},
				Description: "Better: pick a Secret key connection, so the secret is stored encrypted."},
			{Name: "leeway", Advanced: true, Label: "Clock tolerance (seconds)", Type: nodes.TNumber, Default: 30, ShowIf: map[string][]string{"operation": {"verify"}}},
			{Name: "output", Advanced: true, Label: "Result field", Type: nodes.TString, Placeholder: "automatic", Description: "Empty: token (create) or claims (check, read)."},
		},
		AgentHints: `Create: {"operation":"sign","payload":{"sub":"{{ $json.userId }}","role":"admin"},"expiresIn":3600} adds "token" (iat and exp are set for you). ` +
			`Check: {"operation":"verify","token":"{{ $json.headers.authorization }}"} adds "claims" and goes to "main"; a bad signature, wrong algorithm or expired token goes to the "invalid" output with "error". ` +
			`decode reads header and claims without checking (never trust it for access). Use a secretKey connection for the secret.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		op := rawString(c, "operation")
		res := nodes.Result{"main": {}, "invalid": {}}
		for i, it := range itemsOrEmpty(c) {
			m := copyItem(it)
			switch op {
			case "sign":
				tok, err := jwtSign(c, i)
				if err != nil {
					return nil, fmt.Errorf("item %d: %w", i, err)
				}
				name, err := outputName(c, i, "token")
				if err != nil {
					return nil, err
				}
				SetPath(m, name, tok)
				res["main"] = append(res["main"], m)
			case "verify", "decode":
				tok, err := c.String("token", i)
				if err != nil {
					return nil, err
				}
				name, err := outputName(c, i, "claims")
				if err != nil {
					return nil, err
				}
				var claims map[string]any
				var header map[string]any
				if op == "decode" {
					header, claims, err = jwtDecode(tok)
					if err != nil {
						return nil, fmt.Errorf("item %d: %w", i, err)
					}
					SetPath(m, name, claims)
					m["header"] = header
					res["main"] = append(res["main"], m)
					continue
				}
				secret, err := secretFor(c, i)
				if err != nil {
					return nil, err
				}
				leeway, _ := c.Number("leeway", i)
				claims, err = jwtVerify(tok, rawString(c, "algorithm"), secret, time.Now(), time.Duration(leeway*float64(time.Second)))
				if err != nil {
					m["error"] = err.Error()
					res["invalid"] = append(res["invalid"], m)
					continue
				}
				SetPath(m, name, claims)
				res["main"] = append(res["main"], m)
			default:
				return nil, fmt.Errorf("unknown operation %q", op)
			}
		}
		return res, nil
	})
}

func jwtSign(c nodes.Context, i int) (string, error) {
	alg := rawString(c, "algorithm")
	if alg == "" {
		alg = "HS256"
	}
	raw, err := c.Param("payload", i)
	if err != nil {
		return "", err
	}
	if s, ok := raw.(string); ok {
		if strings.TrimSpace(s) == "" {
			raw = map[string]any{}
		} else if err := json.Unmarshal([]byte(s), &raw); err != nil {
			return "", fmt.Errorf("claims are not valid JSON: %w", err)
		}
	}
	claims, ok := raw.(map[string]any)
	if !ok {
		if raw != nil {
			return "", fmt.Errorf("claims must be a JSON object")
		}
		claims = map[string]any{}
	}
	claims = deepCopy(claims).(map[string]any)
	secret, err := secretFor(c, i)
	if err != nil {
		return "", err
	}
	exp, _ := c.Number("expiresIn", i)
	now := time.Now()
	if _, set := claims["iat"]; !set {
		claims["iat"] = now.Unix()
	}
	if _, set := claims["exp"]; !set && exp > 0 {
		claims["exp"] = now.Add(time.Duration(exp * float64(time.Second))).Unix()
	}
	return jwtEncode(alg, secret, claims)
}

func jwtEncode(alg, secret string, claims map[string]any) (string, error) {
	newHash, ok := jwtAlgs[alg]
	if !ok {
		return "", fmt.Errorf("unsupported algorithm %q", alg)
	}
	h, _ := json.Marshal(map[string]any{"alg": alg, "typ": "JWT"})
	p, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding
	signing := enc.EncodeToString(h) + "." + enc.EncodeToString(p)
	mac := hmac.New(newHash, []byte(secret))
	mac.Write([]byte(signing))
	return signing + "." + enc.EncodeToString(mac.Sum(nil)), nil
}

func jwtParts(tok string) ([]string, map[string]any, map[string]any, error) {
	tok = strings.TrimSpace(tok)
	if len(tok) > 7 && strings.EqualFold(tok[:7], "bearer ") {
		tok = strings.TrimSpace(tok[7:])
	}
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return nil, nil, nil, fmt.Errorf("not a JWT (expected three parts separated by dots)")
	}
	var header, claims map[string]any
	for k, dst := range []*map[string]any{&header, &claims} {
		b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[k], "="))
		if err != nil {
			return nil, nil, nil, fmt.Errorf("token part %d is not Base64 URL", k+1)
		}
		if err := json.Unmarshal(b, dst); err != nil {
			return nil, nil, nil, fmt.Errorf("token part %d is not a JSON object", k+1)
		}
	}
	return parts, header, claims, nil
}

func jwtDecode(tok string) (map[string]any, map[string]any, error) {
	_, h, c, err := jwtParts(tok)
	return h, c, err
}

func jwtVerify(tok, alg, secret string, now time.Time, leeway time.Duration) (map[string]any, error) {
	if alg == "" {
		alg = "HS256"
	}
	parts, header, claims, err := jwtParts(tok)
	if err != nil {
		return nil, err
	}
	if header["alg"] != alg { // refuse "none" and algorithm swaps
		return nil, fmt.Errorf("token algorithm %v is not the expected %s", header["alg"], alg)
	}
	newHash, ok := jwtAlgs[alg]
	if !ok {
		return nil, fmt.Errorf("unsupported algorithm %q", alg)
	}
	mac := hmac.New(newHash, []byte(secret))
	mac.Write([]byte(parts[0] + "." + parts[1]))
	sig, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[2], "="))
	if err != nil || !hmac.Equal(sig, mac.Sum(nil)) {
		return nil, fmt.Errorf("invalid signature")
	}
	if exp, ok := toFloat(claims["exp"]); ok && now.After(unixFloat(exp).Add(leeway)) {
		return nil, fmt.Errorf("token expired at %s", unixFloat(exp).UTC().Format(time.RFC3339))
	}
	if nbf, ok := toFloat(claims["nbf"]); ok && now.Add(leeway).Before(unixFloat(nbf)) {
		return nil, fmt.Errorf("token not valid before %s", unixFloat(nbf).UTC().Format(time.RFC3339))
	}
	return claims, nil
}
