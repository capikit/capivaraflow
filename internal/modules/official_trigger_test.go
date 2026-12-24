package modules

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"capivaraflow/internal/nodes"
)

// sign proves body the way a trigger's signature scheme expects.
func sign(s *SignatureSpec, key string, body []byte) http.Header {
	h := http.Header{}
	if s == nil || s.Scheme == "none" {
		return h
	}
	if s.Scheme == "token" {
		h.Set(s.Header, key)
		return h
	}
	var fn func() hash.Hash = sha256.New
	if s.Scheme == "hmac-sha1" {
		fn = sha1.New
	}
	mac := hmac.New(fn, []byte(key))
	mac.Write(body)
	sum := mac.Sum(nil)
	v := hex.EncodeToString(sum)
	if s.Encoding == "base64" {
		v = base64.StdEncoding.EncodeToString(sum)
	}
	h.Set(s.Header, s.Prefix+v)
	return h
}

// Every trigger of every official module refuses calls it cannot prove,
// answers its handshake only with the right token, and turns its sample
// delivery (testdata/samples.json: {"<trigger>": {"params", "body", "expect"}})
// into the expected events.
func TestOfficialTriggers(t *testing.T) {
	dir := "../../modules"
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		man, code, err := readDir(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Errorf("%s: %v", e.Name(), err)
			continue
		}
		var samples map[string]struct {
			Params map[string]any  `json:"params"`
			Body   json.RawMessage `json:"body"`
			Expect json.RawMessage `json:"expect"`
		}
		if b, err := os.ReadFile(filepath.Join(dir, e.Name(), "testdata", "samples.json")); err == nil {
			_ = json.Unmarshal(b, &samples)
		}
		for _, spec := range man.Triggers {
			if spec.Poll != "" {
				continue // it asks the service: own_server_test.go
			}
			t.Run(man.Module+"."+spec.Type, func(t *testing.T) {
				tr := &hook{trigger{m: man, spec: spec, code: code[spec.Events]}}
				cred := map[string]any{}
				for _, c := range man.Credentials {
					if c.Name == spec.Credential {
						for _, f := range c.Fields {
							cred[f.Name] = "SECRET-" + f.Name
						}
					}
				}
				smp := samples[spec.Type]
				body := []byte(smp.Body)
				if len(body) == 0 {
					body = []byte("{}")
				}
				ctx := context.Background()
				if spec.Signature.Scheme != "none" {
					_, err := tr.Hook(ctx, nodes.Delivery{Method: "POST", Header: http.Header{}, Body: body}, smp.Params, cred)
					if !errors.Is(err, nodes.ErrHookForbidden) {
						t.Errorf("an unsigned delivery: %v", err)
					}
				}
				if v := spec.Verify; v != nil {
					q := url.Values{v.Query.Token: {"SECRET-" + v.TokenFrom}, v.Query.Challenge: {"12345"}}
					if v.Query.Mode != "" {
						q.Set(v.Query.Mode, v.ExpectMode)
					}
					res, err := tr.Hook(ctx, nodes.Delivery{Method: "GET", Query: q}, smp.Params, cred)
					if err != nil || res.Answer != "12345" {
						t.Errorf("handshake = %q, %v", res.Answer, err)
					}
				}
				res, err := tr.Hook(ctx, nodes.Delivery{Method: "POST", Header: sign(spec.Signature, "SECRET-"+spec.Signature.KeyFrom, body), Body: body}, smp.Params, cred)
				if err != nil {
					t.Fatalf("signed delivery: %v", err)
				}
				if len(smp.Expect) > 0 {
					got, _ := json.Marshal(res.Events)
					var a, b any
					_ = json.Unmarshal(got, &a)
					_ = json.Unmarshal(smp.Expect, &b)
					ga, _ := json.Marshal(a)
					gb, _ := json.Marshal(b)
					if string(ga) != string(gb) {
						t.Errorf("events\n got: %s\nwant: %s", ga, gb)
					}
				}
			})
		}
	}
}
