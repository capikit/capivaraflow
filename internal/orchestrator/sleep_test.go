package orchestrator

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
)

// A deployment nobody reaches goes to no copies; the next connection makes
// them again and is answered; while a connection is open it stays awake;
// one stopped by hand or without the setting never sleeps.
func TestDeploymentSleepsWhenIdleAndWakesOnAConnection(t *testing.T) {
	SleepUnit = 300 * time.Millisecond
	t.Cleanup(func() { SleepUnit = time.Minute })
	o, _, _ := setup(t)
	ctx := context.Background()
	apply := func(name string, sleep int) domain.Service {
		t.Helper()
		s, _, err := o.Apply(ctx, domain.Service{WorkspaceID: "ws", ProjectID: "p", Name: name, Image: "test/app:1", Replicas: 1,
			Ports: []domain.ServicePort{{Target: 8080}}, SleepAfterMin: sleep})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	web, always := apply("web", 2), apply("always", 0)
	for _, s := range []domain.Service{web, always} {
		wctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		if st, err := o.WaitReady(wctx, s); err != nil || st.Ready != 1 {
			t.Fatalf("%s ready: %+v %v", s.Name, st, err)
		}
		cancel()
	}

	waitFor(t, "web to fall asleep", func() bool {
		s := o.Status(web)
		return s.Asleep && s.Desired == 0 && len(s.Replicas) == 0
	})
	if s := o.Status(always); s.Asleep || s.Ready != 1 {
		t.Fatalf("a deployment without the setting slept: %+v", s)
	}

	// The connection that wakes it is answered by the new copy.
	ask := func() (net.Conn, string) {
		t.Helper()
		dctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		c, err := o.DialService(dctx, "ws", "web", 8080)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		c.SetDeadline(time.Now().Add(5 * time.Second))
		line, _ := bufio.NewReader(c).ReadString('\n')
		return c, line
	}
	c, line := ask()
	if line != "hello from web\n" {
		t.Fatalf("the waking connection got %q", line)
	}
	if s := o.Status(web); s.Asleep || s.Ready != 1 {
		t.Fatalf("after waking: %+v", s)
	}
	// Open, it stays awake well past the idle time.
	time.Sleep(4 * SleepUnit)
	if s := o.Status(web); s.Asleep {
		t.Fatal("it slept with a connection open")
	}
	c.Close()
	c.Close() // closing twice counts once
	waitFor(t, "web to sleep again after the connection closed", func() bool { return o.Status(web).Asleep })

	// Changing only the time is a change, and it is kept.
	web.SleepAfterMin = 3
	saved, changed, err := o.Apply(ctx, web)
	if err != nil || !changed || saved.SleepAfterMin != 3 {
		t.Fatalf("editing sleepAfterMin: changed %v, got %d, %v", changed, saved.SleepAfterMin, err)
	}
	if cur, _ := o.Get(ctx, "ws", "web"); cur.SleepAfterMin != 3 {
		t.Fatalf("stored sleepAfterMin = %d", cur.SleepAfterMin)
	}

	// Stopped by hand is stopped, not asleep, and a connection does not start it.
	web.Stopped = true
	if _, _, err := o.Apply(ctx, web); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the stop to be seen", func() bool { s := o.Status(web); return !s.Asleep && s.Desired == 0 })
	old := wakeWait
	wakeWait = 300 * time.Millisecond
	defer func() { wakeWait = old }()
	if _, err := o.DialService(ctx, "ws", "web", 8080); err == nil {
		t.Fatal("a stopped deployment answered")
	}
}

func TestSleepSettingIsChecked(t *testing.T) {
	for _, s := range []domain.Service{
		{WorkspaceID: "ws", Name: "a", Image: "x", Replicas: 1, SleepAfterMin: -1},
		{WorkspaceID: "ws", Name: "a", Image: "x", Replicas: 1, SleepAfterMin: 10081},
		{WorkspaceID: "ws", Name: "a", Image: "x", Replicas: 1, SleepAfterMin: 5, Kind: domain.KindPod},
	} {
		if err := s.Normalize(); err == nil {
			t.Errorf("sleepAfterMin %d on %q was accepted", s.SleepAfterMin, s.Kind)
		}
	}
	ok := domain.Service{WorkspaceID: "ws", Name: "a", Image: "x", Replicas: 1, SleepAfterMin: 30}
	if err := ok.Normalize(); err != nil {
		t.Fatal(err)
	}
}

// An update applied to a sleeping deployment wakes it, so its rollout can
// prove the new definition instead of failing and being undone; a wait for
// it does not return before the new copy is there.
func TestUpdateWakesASleepingDeployment(t *testing.T) {
	SleepUnit = 300 * time.Millisecond
	t.Cleanup(func() { SleepUnit = time.Minute })
	o, _, _ := setup(t)
	ctx := context.Background()
	web, _, err := o.Apply(ctx, domain.Service{WorkspaceID: "ws", ProjectID: "p", Name: "web", Image: "test/app:1", Replicas: 1,
		Ports: []domain.ServicePort{{Target: 8080}}, SleepAfterMin: 2})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "web to fall asleep", func() bool { s := o.Status(web); return s.Asleep && len(s.Replicas) == 0 })

	web.Env = map[string]string{"MODE": "new"}
	v2, changed, err := o.Apply(ctx, web)
	if err != nil || !changed || v2.Revision != web.Revision+1 {
		t.Fatalf("update: %+v %v %v", v2.Revision, changed, err)
	}
	if s := o.Status(v2); s.Asleep {
		t.Fatalf("a deployment just updated reads as asleep: %+v", s)
	}
	wctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	st, err := o.WaitReady(wctx, v2)
	if err != nil || st.Ready != 1 || len(st.Replicas) != 1 || !st.Replicas[0].Current {
		t.Fatalf("the update did not run: %+v %v", st, err)
	}
	if cur, _ := o.Get(ctx, "ws", "web"); cur.Revision != v2.Revision || cur.Env["MODE"] != "new" || cur.SleepAfterMin != 2 {
		t.Fatalf("after the update: rev %d env %v sleep %d", cur.Revision, cur.Env, cur.SleepAfterMin)
	}
	// And it sleeps again once quiet.
	waitFor(t, "web to sleep again", func() bool { return o.Status(v2).Asleep })
}

// A deployment that sleeps but is simply not running (never asleep, nothing
// waking) answers a connection at once instead of holding it for the wake
// time: only one being woken is waited for.
func TestSleeperThatIsNotWakingAnswersAtOnce(t *testing.T) {
	o, _, _ := setup(t)
	ctx := context.Background()
	if _, _, err := o.Apply(ctx, domain.Service{WorkspaceID: "ws", ProjectID: "p", Name: "broken", Image: "test/none:1", Replicas: 1,
		Ports: []domain.ServicePort{{Target: 8080}}, SleepAfterMin: 30}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the loop to see it", func() bool {
		_, err := o.DialService(ctx, "ws", "broken", 8080)
		return err != nil && !strings.Contains(err.Error(), "is starting")
	})
	start := time.Now()
	if _, err := o.DialService(ctx, "ws", "broken", 8080); err == nil {
		t.Fatal("a deployment with no copy answered")
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("the connection was held %v", d)
	}
}

// After a server restart a deployment that was asleep stays asleep (no
// container is made), and a connection still wakes it.
func TestSleeperStaysAsleepAcrossARestart(t *testing.T) {
	SleepUnit = 300 * time.Millisecond
	t.Cleanup(func() { SleepUnit = time.Minute })
	o, eng, st := setup(t)
	ctx := context.Background()
	web, _, err := o.Apply(ctx, domain.Service{WorkspaceID: "ws", ProjectID: "p", Name: "web", Image: "test/app:1", Replicas: 1,
		Ports: []domain.ServicePort{{Target: 8080}}, SleepAfterMin: 2})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "web to fall asleep", func() bool { s := o.Status(web); return s.Asleep && len(s.Replicas) == 0 })

	// "Restart": a new orchestrator over the same store and engine, made
	// after the deployment was stored. The first one only watches a
	// workspace nobody uses, so the two do not fight.
	SleepUnit = time.Hour // it must not be the idle time that puts it to sleep
	time.Sleep(10 * time.Millisecond)
	o2 := New(st, eng, slog.New(slog.NewTextHandler(io.Discard, nil)))
	o2.every = 200 * time.Millisecond
	cur, _ := o2.Get(ctx, "ws", "web")
	if err := o2.reconcileOne(ctx, o2.stateOf(cur), nil); err != nil {
		t.Fatal(err)
	}
	if s := o2.Status(cur); !s.Asleep || len(s.Replicas) != 0 {
		t.Fatalf("after a restart it was started: %+v", s)
	}
	// One stored after the start is new, and starts.
	fresh := cur
	fresh.ID, fresh.Name, fresh.UpdatedAt = "fresh", "fresh", time.Now().Add(time.Second)
	if o2.sleeps(o2.stateOf(fresh), time.Now(), 0) {
		t.Fatal("a deployment made after the start was taken for a sleeping one")
	}
	// A connection wakes the one that slept through the restart.
	if !o2.used(o2.stateOf(cur)) {
		t.Fatal("the connection does not wait for it")
	}
	if s := o2.Status(cur); s.Asleep || !s.Waking {
		t.Fatalf("after a connection: %+v", s)
	}
}
