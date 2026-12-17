package api

import "capivaraflow/internal/domain"

// Secret step settings (a webhook's secret, a signing key) never leave the
// server: every answer and live event that carries a workflow graph shows
// them as nodes.SecretPlaceholder, and every write puts the stored value
// back where the mark comes in again (keepSecrets).

func (s *Server) redactGraph(g domain.Graph) domain.Graph {
	if s.Engine == nil {
		return g
	}
	return s.Engine.Registry().RedactGraph(g)
}

func (s *Server) redactWorkflow(wf domain.Workflow) domain.Workflow {
	wf.Graph = s.redactGraph(wf.Graph)
	return wf
}

func (s *Server) redactVersion(v domain.WorkflowVersion) domain.WorkflowVersion {
	v.Graph = s.redactGraph(v.Graph)
	return v
}

func (s *Server) keepSecrets(next *domain.Graph, old *domain.Graph) error {
	if s.Engine == nil {
		return nil
	}
	return s.Engine.Registry().KeepSecrets(next, old)
}
