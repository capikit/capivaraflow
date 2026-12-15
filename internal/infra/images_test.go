package infra

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"capivaraflow/internal/domain"
)

type fakeBuilder struct {
	mu    sync.Mutex
	calls int
	fail  bool
}

func (f *fakeBuilder) BuildImage(ctx context.Context, b domain.ImageBuild, _ bool, log func(string)) (BuildOutcome, error) {
	f.mu.Lock()
	f.calls++
	fail := f.fail
	f.mu.Unlock()
	log("STEP 1/1: RUN true")
	if fail {
		return BuildOutcome{}, context.Canceled
	}
	return BuildOutcome{ImageID: "sha256:abc", Steps: 1}, nil
}

func waitStatus(t *testing.T, m *Manager, name string) domain.ImageBuild {
	t.Helper()
	for range 200 {
		b, err := m.Image(context.Background(), "ws", name)
		if err == nil && b.Status != "building" {
			return b
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("build never finished")
	return domain.ImageBuild{}
}

func TestImageApplyBuildsOnlyWhenChanged(t *testing.T) {
	m, st := setup(t)
	fb := &fakeBuilder{}
	m.Builder = fb
	ctx := context.Background()
	file := []byte("image: tools\nrecipe:\n  from: alpine:3.20\n  packages: [curl]\n")
	res, err := m.Apply(ctx, "ws", "u", file, false)
	if err != nil || res.Action != "created" || !strings.Contains(res.Message, "building local/tools") {
		t.Fatalf("apply: %+v %v", res, err)
	}
	b := waitStatus(t, m, "tools")
	if b.Status != "ready" || b.ImageID != "sha256:abc" || !strings.Contains(b.Log, "STEP 1/1") {
		t.Fatalf("after build: %+v", b)
	}
	if res, _ := m.Apply(ctx, "ws", "u", file, false); res.Action != "unchanged" || fb.calls != 1 {
		t.Fatalf("second apply: %+v, %d builds", res, fb.calls)
	}
	// A failing build is reported and kept.
	fb.fail = true
	if _, err := m.Apply(ctx, "ws", "u", []byte("image: tools\nrecipe:\n  from: alpine:3.21\n"), false); err != nil {
		t.Fatal(err)
	}
	if b := waitStatus(t, m, "tools"); b.Status != "failed" || b.Error == "" || b.ImageID != "sha256:abc" {
		t.Fatalf("failed build: %+v", b)
	}
	// Another workspace cannot take the name.
	if _, err := m.Apply(ctx, "other", "u", file, false); err == nil {
		t.Fatal("another workspace took the image name")
	}
	if items, _ := m.Inventory(ctx, "ws"); len(items) != 1 || items[0].Kind != "image" {
		t.Fatalf("inventory: %+v", items)
	}
	if _, err := st.ImageBuild(ctx, "ws", "tools"); err != nil {
		t.Fatal(err)
	}
}
