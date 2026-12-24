package modules

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"capivaraflow/internal/nodes"
)

// TriggerSpec declares a trigger: the service calls a public address
// capivaraflow gives each active workflow (/hooks/m/<workflow id>), the call
// is proved with Signature, and the Events script turns its body into the
// events that each start a run.
type TriggerSpec struct {
	Type        string            `json:"type"` // the step type is <module>.<type>
	DisplayName string            `json:"displayName"`
	Description string            `json:"description"`
	Icon        string            `json:"icon,omitempty"`
	Credential  string            `json:"credential,omitempty"`
	Params      []nodes.ParamSpec `json:"params,omitempty"`
	AgentHints  string            `json:"agentHints,omitempty"`
	// Verify is the subscription handshake the service makes with a GET.
	Verify *VerifySpec `json:"verify,omitempty"`
	// Signature proves a delivery came from the service. Required; a
	// trigger that takes unsigned calls says {scheme: none}.
	Signature *SignatureSpec `json:"signature,omitempty"`
	// Poll is a .js file of the module, instead of Signature and Events, for a
	// service that is asked for news: execute({params, credential, state, wait,
	// test}) returns a list of {event, state}. Each event starts a run; state
	// is kept and given to the next check (null at the first one, which only
	// notes where the news are).
	Poll string `json:"poll,omitempty"`
	As   string `json:"as,omitempty"` // the step type's full name (see CredentialSpec.As)
	// Events is a .js file of the module defining execute(input), which
	// gets {body, query, params} and returns a list of flat events.
	Events string `json:"events,omitempty"`
	// Output lists the fields of an event, with a sample value each.
	Output []OutputField `json:"output"`
	// Filters keep only some events, from settings the person chooses.
	Filters []FilterSpec `json:"filters,omitempty"`
	// IDField names the field (or fields, joined) that identify an event:
	// an event seen before is not started again (services retry).
	IDField fieldList `json:"idField,omitempty"`
}

// VerifySpec is a subscription handshake by query parameters: the service
// sends a mode, a token and a challenge, and gets the challenge back when
// the mode is ExpectMode and the token equals a connection field.
type VerifySpec struct {
	Query struct {
		Mode      string `json:"mode,omitempty"`
		Token     string `json:"token"`
		Challenge string `json:"challenge"`
	} `json:"query"`
	ExpectMode string `json:"expectMode,omitempty"`
	TokenFrom  string `json:"tokenFrom"` // a field of the trigger's connection
}

// SignatureSpec says how a delivery proves where it came from.
type SignatureSpec struct {
	// Scheme: hmac-sha256 or hmac-sha1 (a keyed hash of the raw body in a
	// header), token (a header equal to a connection field), or none.
	Scheme   string `json:"scheme"`
	Header   string `json:"header,omitempty"`
	Prefix   string `json:"prefix,omitempty"`   // before the hash in the header ("sha256=")
	KeyFrom  string `json:"keyFrom,omitempty"`  // the connection field holding the key or token
	Encoding string `json:"encoding,omitempty"` // hex (default) or base64
}

// OutputField is a field of a trigger's events.
type OutputField struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Sample      any    `json:"sample,omitempty"`
}

// FilterSpec keeps events whose Field is one of the values chosen in the
// setting Param (comma-separated; empty, "all" or "*" keep everything).
type FilterSpec struct {
	Param string `json:"param"`
	Field string `json:"field"`
}

// fieldList is one field name or a list of them.
type fieldList []string

func (f *fieldList) UnmarshalJSON(b []byte) error {
	var one string
	if json.Unmarshal(b, &one) == nil {
		*f = fieldList{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(b, &many); err != nil {
		return fmt.Errorf("idField is a field name or a list of them")
	}
	*f = many
	return nil
}

var fieldRe = typeRe

func (m *Manifest) checkTriggers(creds, seen map[string]bool) error {
	for _, t := range m.Triggers {
		where := fmt.Sprintf("module %s, trigger %q%s", m.Module, t.Type, m.at("triggers", t.Type))
		if !typeRe.MatchString(t.Type) || seen[t.Type] {
			return fmt.Errorf("%s: type must be unique letters and digits (and not a node's)", where)
		}
		seen[t.Type] = true
		if t.DisplayName == "" || t.Description == "" {
			return fmt.Errorf("%s: displayName and description are required", where)
		}
		if t.Credential != "" && !creds[t.Credential] {
			return fmt.Errorf("%s: credential %q is not declared", where, t.Credential)
		}
		fields := map[string]bool{}
		for _, c := range m.Credentials {
			if c.Name == t.Credential {
				for _, f := range c.Fields {
					fields[f.Name] = true
				}
			}
		}
		if err := nodes.CheckAdvanced(t.Params); err != nil {
			return fmt.Errorf("%s: %w", where, err)
		}
		if t.Poll != "" {
			if strings.Contains(t.Poll, "..") || strings.HasPrefix(t.Poll, "/") || !strings.HasSuffix(t.Poll, ".js") {
				return fmt.Errorf("%s: poll must be a .js file inside the module", where)
			}
			if t.Signature != nil || t.Verify != nil || t.Events != "" || len(t.IDField) > 0 || len(t.Filters) > 0 {
				return fmt.Errorf("%s: poll takes no signature, verify, events, filters or idField", where)
			}
			if len(t.Output) == 0 {
				return fmt.Errorf("%s: list the fields of its events in output", where)
			}
			continue
		}
		if t.Events == "" || strings.Contains(t.Events, "..") || strings.HasPrefix(t.Events, "/") || !strings.HasSuffix(t.Events, ".js") {
			return fmt.Errorf("%s: events must be a .js file inside the module", where)
		}
		if v := t.Verify; v != nil {
			if v.Query.Token == "" || v.Query.Challenge == "" || v.TokenFrom == "" {
				return fmt.Errorf("%s: verify needs query.token, query.challenge and tokenFrom", where)
			}
			if !fields[v.TokenFrom] {
				return fmt.Errorf("%s: verify.tokenFrom %q is not a field of its connection", where, v.TokenFrom)
			}
		}
		s := t.Signature
		if s == nil {
			return fmt.Errorf("%s: signature is required (scheme: none for a service that signs nothing)", where)
		}
		switch s.Scheme {
		case "none":
		case "hmac-sha256", "hmac-sha1", "token":
			if http.CanonicalHeaderKey(s.Header) == "" || strings.ContainsAny(s.Header, " :") {
				return fmt.Errorf("%s: signature needs the header that carries it", where)
			}
			if !fields[s.KeyFrom] {
				return fmt.Errorf("%s: signature.keyFrom %q is not a field of its connection", where, s.KeyFrom)
			}
			if s.Encoding != "" && s.Encoding != "hex" && s.Encoding != "base64" {
				return fmt.Errorf("%s: signature encoding is hex or base64", where)
			}
		default:
			return fmt.Errorf("%s: signature scheme must be hmac-sha256, hmac-sha1, token or none", where)
		}
		if len(t.Output) == 0 {
			return fmt.Errorf("%s: list the fields of its events in output", where)
		}
		outs := map[string]bool{}
		for _, o := range t.Output {
			if !fieldRe.MatchString(o.Name) {
				return fmt.Errorf("%s: output field %q must be letters and digits", where, o.Name)
			}
			outs[o.Name] = true
		}
		params := map[string]bool{}
		for _, p := range t.Params {
			params[p.Name] = true
		}
		for _, f := range t.Filters {
			if !params[f.Param] || !outs[f.Field] {
				return fmt.Errorf("%s: filter %s/%s must name one of its params and one of its output fields", where, f.Param, f.Field)
			}
		}
		for _, f := range t.IDField {
			if !outs[f] {
				return fmt.Errorf("%s: idField %q is not one of its output fields", where, f)
			}
		}
	}
	return nil
}
