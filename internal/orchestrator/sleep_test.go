package orchestrator

import (
	"bufio"
	"context"
	"net"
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
