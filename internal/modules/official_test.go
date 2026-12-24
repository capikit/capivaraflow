package modules

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/script"
)

// stub answers every request with the next canned body ({} when there is none) and keeps what was asked.
type stub struct {
	answers []json.RawMessage
	asked   []*http.Request
	bodies  []string
}

func (s *stub) RoundTrip(r *http.Request) (*http.Response, error) {
	body := ""
	if r.Body != nil {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
	}
	s.asked, s.bodies = append(s.asked, r), append(s.bodies, body)
	out := []byte("{}")
	if len(s.answers) > 0 {
		out, s.answers = s.answers[0], s.answers[1:]
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(bytes.NewReader(out)), Request: r}, nil
}

// sample is a believable value for a setting left to the test.
func sample(p nodes.ParamSpec) any {
	if p.Default != nil {
		return p.Default
	}
	switch p.Type {
	case nodes.TNumber:
		return float64(5)
	case nodes.TBoolean:
		return false
	case nodes.TOptions:
		if len(p.Options) > 0 {
			return p.Options[0].Value
		}
	case nodes.TJSON:
		return map[string]any{"name": "Ana"}
	case nodes.TKeyValue, nodes.TCollection:
		return []any{}
	}
	if p.Required {
		return "sample-" + p.Name
	}
	return ""
}

// Every step of every official module builds its requests and reads an
// answer without an error, calls only the module's hosts over HTTPS, and
// sends the connection's secret. A folder's testdata/samples.json gives
// settings, canned answers and what to expect for the steps that need it:
//
//	{"<type>": {"params": {...}, "credential": {...}, "answers": [...], "expect": [...], "sent": ["text in a request"]}}
func TestOfficialModulesRun(t *testing.T) {
	dir := "../../modules"
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	js := script.New(2 * time.Second)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		man, code, err := readDir(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Errorf("%s: %v", e.Name(), err)
			continue
		}
		type spec struct {
			Params  map[string]any    `json:"params"`
			Answers []json.RawMessage `json:"answers"`
			Expect  json.RawMessage   `json:"expect"`
			Sent    []string          `json:"sent"`
			Cred    map[string]any    `json:"credential"`
		}
		samples := map[string]spec{}
		if b, err := os.ReadFile(filepath.Join(dir, e.Name(), "testdata", "samples.json")); err == nil {
			if err := json.Unmarshal(b, &samples); err != nil {
				t.Errorf("%s: samples.json: %v", e.Name(), err)
			}
		}
		for name := range samples {
			found := false
			for _, n := range man.Nodes {
				found = found || n.Type == name
			}
			for _, tr := range man.Triggers {
				found = found || tr.Type == name
			}
			if !found {
				t.Errorf("%s: samples.json names a step that does not exist: %s", e.Name(), name)
			}
		}
		for _, ns := range man.Nodes {
			t.Run(man.Module+"."+ns.Type, func(t *testing.T) {
				st := &stub{answers: samples[ns.Type].Answers}
				n := &node{m: man, spec: ns, code: code[ns.Script], js: js}
				n.client = &http.Client{Transport: st}
				params := map[string]any{}
				for _, p := range ns.Params {
					params[p.Name] = sample(p)
				}
				for k, v := range samples[ns.Type].Params {
					params[k] = v
				}
				cred := map[string]any{}
				for _, c := range man.Credentials {
					if c.Name != ns.Credential {
						continue
					}
					if c.OAuth != nil {
						cred["accessToken"] = "SECRET-accessToken"
					}
					for _, f := range c.Fields {
						cred[f.Name] = "SECRET-" + f.Name
						if !f.Secret {
							cred[f.Name] = "plain-" + f.Name
						}
					}
				}
				for k, v := range samples[ns.Type].Cred {
					cred[k] = v
				}
				res, err := n.Execute(&fakeCtx{params: params, input: []domain.Item{{}}, cred: cred})
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				if len(st.asked) == 0 {
					t.Fatal("the step made no request")
				}
				all := ""
				for i, r := range st.asked {
					if r.URL.Scheme != "https" || !(man.Allowed(r.URL.Hostname()) || ownHost(man, ns, cred) == r.URL.Hostname()) {
						t.Errorf("request to %s", r.URL)
					}
					if strings.Contains(r.URL.String(), "undefined") || strings.Contains(r.URL.String(), "%5Bobject") {
						t.Errorf("address built from a missing value: %s", r.URL)
					}
					all += r.Method + " " + r.URL.String() + "\n" + st.bodies[i] + "\n"
					if _, pass, ok := r.BasicAuth(); ok {
						all += "password: " + pass + "\n"
					}
					for k, v := range r.Header {
						all += k + ": " + strings.Join(v, ",") + "\n"
					}
				}
				if ns.Credential != "" && !strings.Contains(all, "SECRET-") {
					t.Errorf("the connection's secret was not sent:\n%s", all)
				}
				for _, want := range samples[ns.Type].Sent {
					if !strings.Contains(all, want) {
						t.Errorf("no request holds %q:\n%s", want, all)
					}
				}
				if want := samples[ns.Type].Expect; len(want) > 0 {
					got, _ := json.Marshal(res["main"])
					var a, b any
					_ = json.Unmarshal(got, &a)
					_ = json.Unmarshal(want, &b)
					ga, _ := json.Marshal(a)
					gb, _ := json.Marshal(b)
					if string(ga) != string(gb) {
						t.Errorf("output\n got: %s\nwant: %s", ga, gb)
					}
				}
			})
		}
	}
}

// ownHost is the host written in the connection of a module for a server of
// the person's own.
func ownHost(man Manifest, ns NodeSpec, cred map[string]any) string {
	u, err := url.Parse(credString(cred, man.credential(ns.Credential).HostFrom))
	if err != nil {
		return ""
	}
	return u.Hostname()
}
