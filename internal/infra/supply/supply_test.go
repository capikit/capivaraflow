package supply

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/store"
)

// users stands for whoever runs the containers: this part is tested with
// none, and with no engine.
type users struct {
	network map[string][]string
	volume  map[string][]string
	err     error
}

func (u users) UsingNetwork(_ context.Context, _, name string) ([]string, error) {
	return u.network[name], u.err
}

func (u users) MountingVolumes(context.Context, string) (map[string][]string, error) {
	return u.volume, u.err
}

func (u users) ImagesInUse(context.Context, string) ([]string, []string, error) {
	return nil, nil, u.err
}
func (u users) ImagesToGoBackTo(context.Context) ([]string, error) { return nil, u.err }

func TestWhatIsInUseStays(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	with := func(u users) *Desk { return New(st, Config{Store: st, Users: u}) }
	free := with(users{})
	vol, net := resource.Object{Kind: "volume", Name: "data"}, resource.Object{Kind: "network", Name: "back"}
	if err := free.VolumeOps().Save(ctx, "ws", vol, nil, desk.Opts{}); err != nil {
		t.Fatal(err)
	}
	if err := free.NetworkOps().Save(ctx, "ws", net, nil, desk.Opts{}); err != nil {
		t.Fatal(err)
	}
	ref, err := free.VolumeRef(ctx, "ws", "data")
	if err != nil || free.VolumeNames(ctx, "ws")[ref] != "data" {
		t.Fatalf("the volume's name in the engine: %q %v", ref, err)
	}
	if _, err := free.VolumeRef(ctx, "other", "data"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("another workspace's volume: %v", err)
	}
	if err := free.HasNetwork(ctx, "ws", "nope"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("a network that is not there: %v", err)
	}

	used := with(users{network: map[string][]string{"back": {"container/web"}}, volume: map[string][]string{ref: {"container/web"}}})
	broken := with(users{err: errors.New("cannot tell")})
	for _, d := range []*Desk{used, broken} { // who cannot tell refuses too
		if err := d.VolumeOps().Remove(ctx, "ws", vol, desk.Opts{}); err == nil {
			t.Error("a volume in use, or perhaps in use, was removed")
		}
		if err := d.NetworkOps().Remove(ctx, "ws", net, desk.Opts{}); err == nil {
			t.Error("a network in use, or perhaps in use, was removed")
		}
	}
	if err := free.VolumeOps().Remove(ctx, "ws", vol, desk.Opts{}); err != nil {
		t.Error(err)
	}
	if err := free.NetworkOps().Remove(ctx, "ws", net, desk.Opts{}); err != nil {
		t.Error(err)
	}
}
