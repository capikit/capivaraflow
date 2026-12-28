package api

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/llm"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/nodes/native"
	"capivaraflow/internal/oauthconn"
	"capivaraflow/internal/store"
)

func (s *Server) listCredentials(w http.ResponseWriter, r *http.Request) {
	cs, err := s.Store.ListCredentials(r.Context(), wsID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if cs == nil {
		cs = []domain.Credential{}
	}
	for i, c := range cs {
		if ct, ok := s.Engine.Registry().Credential(c.Type); ok && ct.OAuth != nil {
			data := map[string]any{}
			if full, err := s.Store.Credential(r.Context(), c.WorkspaceID, c.ID); err == nil { // the list comes without values
				_ = s.Vault.DecryptJSON(r.Context(), c.WorkspaceID, full.Data, &data)
			}
			on := oauthconn.StatusOf(data).Connected
			cs[i].Connected = &on
		}
	}
	writeJSON(w, http.StatusOK, cs)
}

func (s *Server) createCredential(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string         `json:"name"`
		Type string         `json:"type"`
		Data map[string]any `json:"data"`
	}
	if !decode(w, r, &in) {
		return
	}
	ct, ok := s.Engine.Registry().Credential(in.Type)
	if !ok {
		s.fail(w, r, domain.Invalid("type", "unknown credential type"))
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		in.Name = ct.DisplayName
	}
	in.Data = withChoices(ct, in.Data)
	if err := missingField(ct, in.Data); err != nil {
		s.fail(w, r, err)
		return
	}
	for k := range in.Data {
		if strings.HasPrefix(k, "_") {
			delete(in.Data, k)
		}
	}
	enc, err := s.Vault.EncryptJSON(r.Context(), wsID(r), in.Data)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	c := &domain.Credential{WorkspaceID: wsID(r), Name: strings.TrimSpace(in.Name), Type: in.Type, Data: enc, CreatedBy: userFrom(r).ID}
	if err := s.Store.CreateCredential(r.Context(), c); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "credential.create", Target: c.ID, TargetName: c.Name, Details: map[string]any{"type": c.Type}})
	c.Data = nil
	writeJSON(w, http.StatusCreated, c)
}

// getCredential returns metadata and non-secret fields only.
func (s *Server) getCredential(w http.ResponseWriter, r *http.Request) {
	c, err := s.Store.Credential(r.Context(), wsID(r), chi.URLParam(r, "id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data := map[string]any{}
	_ = s.Vault.DecryptJSON(r.Context(), c.WorkspaceID, c.Data, &data)
	public := map[string]any{}
	if ct, ok := s.Engine.Registry().Credential(c.Type); ok {
		secret := map[string]bool{}
		for _, f := range ct.Secret {
			secret[f] = true
		}
		for k, v := range data {
			if strings.HasPrefix(k, "_") {
				continue // kept by the server (tokens)
			}
			if secret[k] {
				if toString(v) != "" {
					public[k] = nodes.SecretPlaceholder
				}
				continue
			}
			public[k] = v
		}
	}
	c.Data = nil
	uses, err := s.Store.ConnectionUses(r.Context(), c.WorkspaceID, c.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := map[string]any{"credential": c, "fields": public, "uses": uses}
	if ct, ok := s.Engine.Registry().Credential(c.Type); ok && ct.OAuth != nil {
		out["oauth"] = oauthconn.StatusOf(data)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) updateCredential(w http.ResponseWriter, r *http.Request) {
	c, err := s.Store.Credential(r.Context(), wsID(r), chi.URLParam(r, "id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var in struct {
		Name string         `json:"name"`
		Data map[string]any `json:"data"`
	}
	if !decode(w, r, &in) {
		return
	}
	if name := strings.TrimSpace(in.Name); name != "" && name != c.Name {
		// Applications and jobs read connections by name.
		if err := s.refuseInUse(r, c.Name, "renamed"); err != nil {
			s.fail(w, r, err)
			return
		}
		c.Name = name
	}
	if in.Data != nil {
		cur := map[string]any{}
		_ = s.Vault.DecryptJSON(r.Context(), c.WorkspaceID, c.Data, &cur)
		changeData(cur, in.Data)
		enc, err := s.Vault.EncryptJSON(r.Context(), c.WorkspaceID, cur)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		c.Data = enc
	} else {
		c.Data = nil
	}
	if err := s.Store.UpdateCredential(r.Context(), c); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "credential.update", Target: c.ID, TargetName: c.Name})
	if s.Orchestrator != nil {
		s.Orchestrator.Kick() // applications reading it roll to the new value
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) deleteCredential(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	name := ""
	if c, err := s.Store.Credential(r.Context(), wsID(r), id); err == nil {
		name = c.Name
		if err := s.refuseInUse(r, name, "deleted"); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	uses, err := s.Store.ConnectionUses(r.Context(), wsID(r), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if len(uses) > 0 && r.URL.Query().Get("confirm") != "1" {
		// They would stop working, today or at the next run: whoever deletes
		// it knows which ones first.
		list := usesText(uses)
		s.fail(w, r, &refusal{http.StatusConflict, "connection_used", fmt.Sprintf("steps use this connection and would stop working: %s; delete it with ?confirm=1", list),
			map[string]any{"list": list}})
		return
	}
	if err := s.Store.DeleteCredential(r.Context(), wsID(r), id); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "credential.delete", Target: id, TargetName: name})
	w.WriteHeader(http.StatusNoContent)
}

// usesText names the workflows and their steps: "New orders (Tell the team, Save)".
func usesText(uses []store.WorkflowUse) string {
	out := make([]string, len(uses))
	for i, u := range uses {
		out[i] = u.Workflow + " (" + strings.Join(u.Steps, ", ") + ")"
	}
	return strings.Join(out, "; ")
}

// testCredential tries a saved connection: the server signs in with it and
// leaves. With data, as it would be after that change, for whoever may make
// it: the kept password goes to the address given.
func (s *Server) testCredential(w http.ResponseWriter, r *http.Request) {
	c, err := s.Store.Credential(r.Context(), wsID(r), chi.URLParam(r, "id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var in struct {
		Data map[string]any `json:"data"`
	}
	if !decode(w, r, &in) {
		return
	}
	if role, _ := r.Context().Value(ctxRole).(domain.Role); len(in.Data) > 0 && !role.Can(domain.ActManageCreds) {
		writeError(w, http.StatusForbidden, "forbidden", whoMay[domain.ActManageCreds])
		return
	}
	data := map[string]any{}
	if err := s.Vault.DecryptJSON(r.Context(), c.WorkspaceID, c.Data, &data); err != nil {
		s.fail(w, r, err)
		return
	}
	changeData(data, in.Data)
	s.tryCredential(w, r, c.Type, data, c)
}

// testNewCredential tries what somebody typed, before it is saved.
func (s *Server) testNewCredential(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Type string         `json:"type"`
		Data map[string]any `json:"data"`
	}
	if !decode(w, r, &in) {
		return
	}
	s.tryCredential(w, r, in.Type, in.Data, domain.Credential{})
}

func (s *Server) tryCredential(w http.ResponseWriter, r *http.Request, typ string, data map[string]any, c domain.Credential) {
	ct, ok := s.Engine.Registry().Credential(typ)
	if !ok || !ct.Tests {
		s.fail(w, r, domain.Invalid("type", "connections of this type are tested by running a step that uses them"))
		return
	}
	data = withChoices(ct, data)
	if err := missingField(ct, data); err != nil {
		s.fail(w, r, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	err := native.Try(ctx, typ, data, func(ctx context.Context, addr string) (net.Conn, error) {
		return s.Engine.Dial(ctx, wsID(r), addr)
	})
	s.auditEvent(r, domain.AuditEvent{Action: "credential.test", Target: c.ID, TargetName: c.Name, Details: map[string]any{"type": typ, "ok": err == nil}})
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": map[string]any{"code": "connection_failed", "message": err.Error(), "problem": native.Trouble(err)}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// withChoices fills in the lists nobody touched: the form shows their first
// choice as made.
func withChoices(ct nodes.CredentialType, data map[string]any) map[string]any {
	if data == nil {
		data = map[string]any{}
	}
	for _, f := range ct.Fields {
		if f.Type == nodes.TOptions && f.Default != nil && toString(data[f.Name]) == "" {
			data[f.Name] = f.Default
		}
	}
	return data
}

// missingField refuses data without what the type requires.
func missingField(ct nodes.CredentialType, data map[string]any) error {
	for _, f := range ct.Fields {
		if f.Required && strings.TrimSpace(toString(data[f.Name])) == "" {
			return domain.Invalid(f.Name, "required")
		}
	}
	return nil
}

// changeData writes the values given over the ones kept. A masked secret
// stays as it is, and what the server keeps is not for a caller to set.
func changeData(kept, given map[string]any) {
	for k, v := range given {
		if toString(v) != nodes.SecretPlaceholder && !strings.HasPrefix(k, "_") {
			kept[k] = v
		}
	}
}

// refuseInUse keeps a connection that applications or jobs read from being
// deleted or renamed from under them.
func (s *Server) refuseInUse(r *http.Request, name, what string) error {
	uses, err := s.Store.CredentialUses(r.Context(), wsID(r), name)
	if err != nil || len(uses) == 0 {
		return err
	}
	list := make([]string, len(uses))
	for i, u := range uses {
		list[i] = u.Kind + " " + u.Name
	}
	return fmt.Errorf("%w: %s uses this connection, so it cannot be %s; change that first", domain.ErrConflict, strings.Join(list, ", "), what)
}

// --- AI providers -----------------------------------------------------------

func (s *Server) listProviders(w http.ResponseWriter, r *http.Request) {
	list, err := s.LLM.List(r.Context(), wsID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	stored, _ := s.Store.ListProviders(r.Context(), wsID(r))
	baseURLs := map[string]string{}
	for _, p := range stored {
		baseURLs[p.ID] = p.BaseURL
	}
	out := make([]map[string]any, 0, len(list))
	for _, p := range list {
		m := map[string]any{"id": p.ID, "kind": p.Kind, "name": p.Name, "defaultModel": p.DefaultModel,
			"fromEnv": p.FromEnv, "baseUrl": baseURLs[p.ID], "access": llm.AccessOf(p.Kind)}
		if m["access"] == llm.AccessCLI {
			m["installed"] = llm.CLIInstalled(p.Kind, baseURLs[p.ID])
		}
		out = append(out, m)
	}
	writeJSON(w, http.StatusOK, out)
}

type providerInput struct {
	Kind         string  `json:"kind"`
	Name         string  `json:"name"`
	BaseURL      string  `json:"baseUrl"`
	APIKey       *string `json:"apiKey"`
	DefaultModel string  `json:"defaultModel"`
}

// check refuses what a provider of a kind cannot work with, made or changed.
func (in *providerInput) check(kind llm.KindInfo) error {
	in.Name = strings.TrimSpace(in.Name)
	in.BaseURL = strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
	in.DefaultModel = strings.TrimSpace(in.DefaultModel)
	if kind.BaseURL == "required" && in.BaseURL == "" {
		return domain.Invalid("baseUrl", "required for "+kind.Name)
	}
	return nil
}

func (s *Server) createProvider(w http.ResponseWriter, r *http.Request) {
	var in providerInput
	if !decode(w, r, &in) {
		return
	}
	kind, ok := llm.Kind(in.Kind)
	if !ok {
		names := make([]string, 0, len(llm.Kinds))
		for _, k := range llm.Kinds {
			names = append(names, k.Kind)
		}
		s.fail(w, r, domain.Invalid("kind", "choose "+strings.Join(names, ", ")))
		return
	}
	if err := in.check(kind); err != nil {
		s.fail(w, r, err)
		return
	}
	if kind.Key == "required" && (in.APIKey == nil || *in.APIKey == "") {
		s.fail(w, r, domain.Invalid("apiKey", "required"))
		return
	}
	p := &domain.LLMProvider{WorkspaceID: wsID(r), Kind: in.Kind, Name: in.Name, BaseURL: in.BaseURL, DefaultModel: in.DefaultModel}
	if p.Name == "" {
		p.Name = kind.Name
	}
	if in.APIKey != nil && *in.APIKey != "" {
		enc, err := s.Vault.Encrypt(r.Context(), wsID(r), []byte(*in.APIKey))
		if err != nil {
			s.fail(w, r, err)
			return
		}
		p.APIKey = enc
	}
	if err := s.Store.CreateProvider(r.Context(), p); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "provider.create", Target: p.ID, TargetName: p.Name, Details: map[string]any{"kind": p.Kind}})
	p.APIKey = nil
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) updateProvider(w http.ResponseWriter, r *http.Request) {
	p, err := s.Store.Provider(r.Context(), wsID(r), chi.URLParam(r, "id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var in providerInput
	if !decode(w, r, &in) {
		return
	}
	kind, _ := llm.Kind(p.Kind)
	if err := in.check(kind); err != nil {
		s.fail(w, r, err)
		return
	}
	if in.Name != "" {
		p.Name = in.Name
	}
	p.BaseURL, p.DefaultModel = in.BaseURL, in.DefaultModel
	p.APIKey = nil
	if in.APIKey != nil && *in.APIKey != "" {
		enc, err := s.Vault.Encrypt(r.Context(), wsID(r), []byte(*in.APIKey))
		if err != nil {
			s.fail(w, r, err)
			return
		}
		p.APIKey = enc
	}
	if err := s.Store.UpdateProvider(r.Context(), p); err != nil {
		s.fail(w, r, err)
		return
	}
	s.LLM.Invalidate(wsID(r) + "/" + p.ID)
	s.auditEvent(r, domain.AuditEvent{Action: "provider.update", Target: p.ID, TargetName: p.Name,
		Details: map[string]any{"keyChanged": p.APIKey != nil}})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) deleteProvider(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	name := id
	if p, err := s.Store.Provider(r.Context(), wsID(r), id); err == nil {
		name = p.Name
	}
	if err := s.Store.DeleteProvider(r.Context(), wsID(r), id); err != nil {
		s.fail(w, r, err)
		return
	}
	s.LLM.Invalidate(wsID(r) + "/" + id)
	s.auditEvent(r, domain.AuditEvent{Action: "provider.delete", Target: id, TargetName: name})
	w.WriteHeader(http.StatusNoContent)
}

// providerModels lists the models a provider offers. With ?test=1, for one
// that was just saved, it also says how much of it that tried (llm.Test).
func (s *Server) providerModels(w http.ResponseWriter, r *http.Request) {
	p, _, err := s.LLM.Get(r.Context(), wsID(r), chi.URLParam(r, "id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	out := map[string]any{"default": p.DefaultModel()}
	if r.URL.Query().Get("test") != "" {
		out["models"], out["tested"], err = llm.Test(ctx, p)
	} else {
		out["models"], err = p.Models(ctx)
	}
	if err != nil {
		code := "provider_error"
		if llm.NoModelList(p, err) {
			code = "no_model_list"
		}
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": map[string]any{"code": code, "message": err.Error(),
			"problem": llm.Problem(err), "said": llm.Words(err)}})
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func toString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case nil:
		return ""
	}
	return fmtAny(v)
}
