package app

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/modules"
	"capivaraflow/internal/modules/modulestest"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/scheduler"
	"capivaraflow/internal/script"
	"capivaraflow/internal/store"
)

type noRuns struct{}

func (noRuns) Submit(context.Context, *domain.Execution) error { return nil }

type usedTypes map[string]int

func (usedTypes) Load() (map[string]bool, error)  { return nil, nil }
func (usedTypes) Save(map[string]bool) error      { return nil }
func (u usedTypes) Used() (map[string]int, error) { return u, nil }

// slow makes a source that fails its first times.
type slow struct {
	modules.Source
	fails int
}

func (s *slow) Get(ctx context.Context, name string) ([]byte, error) {
	if s.fails > 0 {
		s.fails--
		return nil, errors.New("offline")
	}
	return s.Source.Get(ctx, name)
}

// A server that had Telegram built in has it again before its triggers start;
// without the network it starts all the same and brings it later.
func TestModulesInUseComeBeforeTheTriggers(t *testing.T) {
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	for _, fails := range []int{0, 1} {
		packed := &modules.Manager{Dir: t.TempDir(), Registry: nodes.NewRegistry(), JS: script.New(time.Second)}
		modulestest.Offer(t, packed, os.DirFS("../../modules"))
		reg := nodes.NewRegistry()
		src := &slow{Source: packed.Source, fails: fails}
		m := &modules.Manager{Dir: t.TempDir(), Registry: reg, JS: packed.JS, Source: src, Key: packed.Key, Choices: usedTypes{"trigger.telegram": 1}}
		if err := m.LoadAll(); err != nil {
			t.Fatal(err)
		}
		a := &App{Log: log, Modules: m, Scheduler: scheduler.New(st, noRuns{}, log), Bus: eventbus.New()}
		ctx, stop := context.WithCancel(t.Context())
		a.readyModules(ctx)
		_, there := reg.Get("trigger.telegram")
		if there != (fails == 0) {
			t.Errorf("%d failures: there is a trigger: %v", fails, there)
		}
		stop()
		if fails == 0 {
			continue
		}
		again, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { a.keepModules(again, 0); close(done) }()
		for range 200 {
			if _, there = reg.Get("trigger.telegram"); there {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		cancel()
		<-done
		if !there {
			t.Error("it never came")
		}
	}

	// Without official modules the folder is still watched, and screens hear.
	ctx, stop := context.WithCancel(t.Context())
	reg := nodes.NewRegistry()
	m := &modules.Manager{Dir: t.TempDir(), Registry: reg, JS: script.New(time.Second)}
	a := &App{Log: log, Modules: m, Scheduler: scheduler.New(st, noRuns{}, log), Bus: eventbus.New()}
	a.readyModules(ctx)
	told, leave := a.Bus.Subscribe(eventbus.ServerTopic)
	defer leave()
	done := make(chan struct{})
	go func() { a.watchModules(ctx, 10*time.Millisecond); close(done) }()
	_ = os.Mkdir(m.Dir+"/bird", 0o755)
	_ = os.WriteFile(m.Dir+"/bird/module.yaml", []byte("module: bird\nversion: 1.0.0\nname: Bird\nhosts: [example.com]\nnodes:\n  - {type: say, displayName: Say, description: Says., request: {method: GET, url: 'https://example.com/'}}\n"), 0o644)
	select {
	case <-told:
	case <-time.After(5 * time.Second):
		t.Error("nobody was told")
	}
	if _, ok := reg.Get("bird.say"); !ok {
		t.Error("the module put in the folder is not there")
	}
	stop()
	<-done
}
