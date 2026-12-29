package orchestrator

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/build"
	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
)

const shopImage = "local/shop:latest"

// buildShop gives the name local/shop:latest to a new image, made of the test
// image and lines, and returns its id.
func buildShop(t *testing.T, eng *container.Native, lines string) string {
	t.Helper()
	plan, err := build.ParseDockerfile([]byte("FROM test/app:1\n" + lines + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := eng.Build(context.Background(), container.BuildRequest{Plan: plan, Tag: shopImage, Scope: "ws"})
	if err != nil {
		t.Fatal(err)
	}
	return res.Image.ID
}

// shopCopies are the images the ready copies of web run, by copy.
func shopCopies(t *testing.T, o *Orchestrator, eng container.Engine) map[string]string {
	t.Helper()
	svc, _ := rolloutOf(t, o, "web")
	out := map[string]string{}
	for _, r := range o.Status(svc).Replicas {
		if info, err := eng.Inspect(context.Background(), r.ID); err == nil && r.Current && r.Ready {
			out[r.ID] = info.ImageID
			if info.Image != shopImage {
				t.Errorf("the copy is called %q", info.Image)
			}
		}
	}
	return out
}

// A name such as app:latest is another image after every build. The copies of
// a version run the image it began with, also those that come later, and an
// update that fails goes back to the program that worked, not to its name.
func TestVersionKeepsItsImage(t *testing.T) {
	MinReady = 300 * time.Millisecond
	t.Cleanup(func() { MinReady = 5 * time.Second })
	o, eng, st := setup(t)
	ctx := context.Background()
	good := buildShop(t, eng, "ENV RELEASE=1")
	v1, _, err := o.Apply(ctx, domain.Service{WorkspaceID: "ws", ProjectID: "p", Name: "web", Image: shopImage, Replicas: 1,
		RolloutPolicy: domain.RolloutPolicy{ProgressDeadlineSec: 3}})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "version 1 to complete", func() bool {
		_, ro := rolloutOf(t, o, "web")
		return ro != nil && ro.State == domain.RolloutComplete
	})
	if rev, _ := st.ServiceRevision(ctx, v1.ID, 1); rev.ImageID != good {
		t.Fatalf("version 1 keeps the image %q, want %q", rev.ImageID, good)
	}

	// The name passes to a program that ends at once. Another copy of the
	// version on the air is still the program on the air.
	bad := buildShop(t, eng, `CMD ["/bin/app", "serve", "nowhere"]`)
	if bad == good {
		t.Fatal("the same image twice")
	}
	v1.Replicas = 2
	if _, _, err := o.Apply(ctx, v1); err != nil {
		t.Fatal(err)
	}
	onGood := func(want int, except map[string]string) func() bool {
		return func() bool {
			got := shopCopies(t, o, eng)
			for id, image := range got {
				if _, old := except[id]; old || image != good {
					return false
				}
			}
			return len(got) == want
		}
	}
	waitFor(t, "two copies of version 1", onGood(2, nil))

	// A restart takes what the name stands for now. It fails, and version 1
	// comes back.
	if _, err := o.Restart(ctx, "ws", "web"); err != nil {
		t.Fatal(err)
	}
	waitLong(t, "the version before to come back", func() bool {
		_, ro := rolloutOf(t, o, "web")
		return ro != nil && ro.State == domain.RolloutRolledBack
	})
	if rev, _ := st.ServiceRevision(ctx, v1.ID, 2); rev.ImageID != bad {
		t.Errorf("the restart ran %q, want what the name stands for now", rev.ImageID)
	}
	if rev, _ := st.ServiceRevision(ctx, v1.ID, 3); rev.ImageID != good || rev.RestoredFrom != 1 {
		t.Errorf("version 3: %+v", rev)
	}
	waitLong(t, "the copies of version 1", onGood(2, nil))

	// The copies that take the place of those are the good program as well.
	before := shopCopies(t, o, eng)
	svc, _ := rolloutOf(t, o, "web")
	for _, r := range o.Status(svc).Replicas {
		if err := o.RemoveReplica(ctx, "ws", "web", r.Name); err != nil {
			t.Fatal(err)
		}
	}
	waitLong(t, "new copies of version 1", onGood(2, before))

	// Built right, the next restart takes the new image.
	fixed := buildShop(t, eng, "ENV RELEASE=2")
	if _, err := o.Restart(ctx, "ws", "web"); err != nil {
		t.Fatal(err)
	}
	waitLong(t, "the corrected program", func() bool {
		got := shopCopies(t, o, eng)
		for _, image := range got {
			if image != fixed {
				return false
			}
		}
		return len(got) == 2
	})
}

// A version of before images were kept learns its image from the copies it
// has.
func TestImageOfAnOlderVersion(t *testing.T) {
	MinReady = 300 * time.Millisecond
	t.Cleanup(func() { MinReady = 5 * time.Second })
	o, eng, st := setup(t)
	ctx := context.Background()
	v1 := startGood(t, o, "web")
	want, _ := st.ServiceRevision(ctx, v1.ID, 1)
	if want.ImageID == "" {
		t.Fatal("no image kept")
	}
	if err := st.SetRevisionImage(ctx, v1.ID, 1, ""); err != nil {
		t.Fatal(err)
	}
	next := New(st, listsNoImage{eng}, slog.New(slog.NewTextHandler(io.Discard, nil))) // as after an update of capivaraflow
	next.reconcile(ctx)
	if got, _ := st.ServiceRevision(ctx, v1.ID, 1); got.ImageID != want.ImageID {
		t.Fatalf("image %q, want %q", got.ImageID, want.ImageID)
	}
}

// listsNoImage is an engine whose list leaves out the image's id, as that of
// a daemon does.
type listsNoImage struct{ *container.Native }

func (e listsNoImage) List(ctx context.Context, labels map[string]string, all bool) ([]container.Info, error) {
	list, err := e.Native.List(ctx, labels, all)
	for i := range list {
		list[i].ImageID = ""
	}
	return list, err
}

// The image of a version may be removed while nothing runs from it: its
// copies then start from what the name stands for, and that is told.
func TestImageOfAVersionGone(t *testing.T) {
	MinReady = 300 * time.Millisecond
	t.Cleanup(func() { MinReady = 5 * time.Second })
	o, rec := setupEvents(t)
	eng := o.eng.(*container.Native)
	ctx := context.Background()
	first := buildShop(t, eng, "ENV RELEASE=1")
	v1, _, err := o.Apply(ctx, domain.Service{WorkspaceID: "ws", ProjectID: "p", Name: "web", Image: shopImage, Replicas: 1})
	if err != nil {
		t.Fatal(err)
	}
	running := func(id string) func() bool {
		return func() bool {
			got := shopCopies(t, o, eng)
			for _, image := range got {
				if image != id {
					return false
				}
			}
			return len(got) == 1
		}
	}
	waitFor(t, "version 1", running(first))
	second := buildShop(t, eng, "ENV RELEASE=2")
	v1.Stopped = true
	if _, _, err := o.Apply(ctx, v1); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "it to stop", func() bool {
		list, _ := eng.List(ctx, map[string]string{LabelService: v1.ID}, true)
		return len(list) == 0
	})
	if err := eng.RemoveImage(ctx, "sha256:"+first); err != nil {
		t.Fatal(err)
	}
	v1.Stopped = false
	if _, _, err := o.Apply(ctx, v1); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "a copy of what the name stands for", running(second))
	if ev := waitEvent(t, rec, v1, domain.ReasonFailed); !strings.Contains(ev.Message, "version 1 ran is no longer on the server") || !strings.Contains(ev.Message, shopImage) {
		t.Errorf("event: %q", ev.Message)
	}
}
