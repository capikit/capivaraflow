package engine

import "context"

// CredentialData reads a connection's values for a part of the server that
// signs in somewhere on a workflow's behalf (a trigger looking for news).
func (e *Engine) CredentialData(ctx context.Context, workspaceID, id string) (map[string]any, error) {
	cred, err := e.store.Credential(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	data := map[string]any{}
	if err := e.vault.DecryptJSON(ctx, cred.WorkspaceID, cred.Data, &data); err != nil {
		return nil, err
	}
	if e.resolve != nil {
		return e.resolve(ctx, cred, data)
	}
	return data, nil
}
