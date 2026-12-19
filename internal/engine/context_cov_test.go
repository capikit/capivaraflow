package engine

import (
	"context"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

type stubImages struct{ nodes.Images }
type stubInfra struct{ nodes.Infra }

// A step gets the image builder and the infrastructure only when the
// server has them, with an error that says why otherwise.
func TestStepImagesAndInfra(t *testing.T) {
	e := &Engine{}
	c := &nodeContext{ctx: context.Background(), eng: e, ex: &domain.Execution{WorkspaceID: "w1"}}
	if _, err := c.Images(); err == nil || !strings.Contains(err.Error(), "building images needs containers") {
		t.Fatalf("images without builder: %v", err)
	}
	if _, err := c.Infra(); err == nil || err.Error() != "infrastructure is unavailable on this server" {
		t.Fatalf("infra without manager: %v", err)
	}
	im, in := &stubImages{}, &stubInfra{}
	e.SetImages(im)
	e.SetInfra(in)
	if got, err := c.Images(); err != nil || got != im {
		t.Fatalf("images = %v, %v", got, err)
	}
	if got, err := c.Infra(); err != nil || got != in {
		t.Fatalf("infra = %v, %v", got, err)
	}
}

// volumeStore makes the volumes a step names, in the run's workspace.
type volumeStore struct {
	Store
	ws    string
	names []string
}

func (s *volumeStore) EnsureVolumes(_ context.Context, ws string, names []string) (map[string]string, error) {
	s.ws, s.names = ws, names
	out := map[string]string{}
	for _, n := range names {
		out[n] = "/volumes/" + ws + "/" + n
	}
	return out, nil
}

func TestStepVolumesAreTheWorkspaces(t *testing.T) {
	st := &volumeStore{}
	c := &nodeContext{ctx: context.Background(), eng: &Engine{store: st}, ex: &domain.Execution{WorkspaceID: "w1"}}
	got, err := c.Volumes([]string{"data"})
	if err != nil || got["data"] != "/volumes/w1/data" || st.ws != "w1" || len(st.names) != 1 {
		t.Fatalf("volumes = %v, %v (asked %s %v)", got, err, st.ws, st.names)
	}
}
