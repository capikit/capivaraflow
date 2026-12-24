package app

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/modules"
	"capivaraflow/internal/store"
)

// officialSetting holds, as JSON, which official modules were installed
// (true) or left in the list (false).
const officialSetting = "modules.official"

// moduleChoices keeps the installed official modules with the settings.
type moduleChoices struct{ st *store.Store }

func (c moduleChoices) Load() (map[string]bool, error) {
	v, err := c.st.Setting(context.Background(), officialSetting)
	if errors.Is(err, domain.ErrNotFound) {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	return out, json.Unmarshal([]byte(v), &out)
}

func (c moduleChoices) Save(m map[string]bool) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return c.st.SetSetting(context.Background(), officialSetting, string(b))
}

func (c moduleChoices) Used() (map[string]int, error) {
	return c.st.TypesInUse(context.Background())
}

const (
	// modulesWait is how long the start waits for modules that saved
	// workflows use. An update waits two minutes for the server to answer.
	modulesWait = 45 * time.Second
	// modulesEvery is how often the list of official modules is looked up.
	modulesEvery = 12 * time.Hour
	// modulesLook is how often the modules folder is looked at.
	modulesLook = 3 * time.Second
)

// readyModules brings the official modules this server uses and does not have
// (it was updated from a version that had them built in, or restored from a
// backup) before its triggers start, then keeps the list up to date. Without
// the internet the server starts all the same and keeps trying; the modules
// already here need nothing.
func (a *App) readyModules(ctx context.Context) {
	if a.Modules == nil {
		return
	}
	go a.watchModules(ctx, modulesLook)
	if a.Modules.Source == nil {
		return
	}
	_, local := a.Modules.Source.(modules.Folder)
	wait := time.Duration(0)
	if a.Modules.Waiting() || local {
		first, cancel := context.WithTimeout(ctx, modulesWait)
		wait = a.syncModules(first, time.Minute)
		cancel()
	}
	go a.keepModules(ctx, wait)
}

// keepModules looks up the list now and then: soon after a failure, more and
// more apart while it lasts.
func (a *App) keepModules(ctx context.Context, wait time.Duration) {
	retry := time.Minute
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if wait = a.syncModules(ctx, retry); wait == modulesEvery {
			retry = time.Minute
		} else {
			retry = min(2*retry, time.Hour)
		}
	}
}

// syncModules answers when to look again: retry after a failure.
func (a *App) syncModules(ctx context.Context, retry time.Duration) time.Duration {
	changed, err := a.Modules.Sync(ctx)
	if changed {
		a.modulesChanged(ctx)
	}
	if err != nil {
		if ctx.Err() == nil || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			a.Log.Warn("official modules", "error", err)
		}
		return retry
	}
	return modulesEvery
}

// watchModules brings into use what is put or changed in the modules folder.
func (a *App) watchModules(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if a.Modules.Scan(false) {
				a.modulesChanged(ctx)
			}
		}
	}
}

// modulesChanged starts and stops the triggers that came and went, and tells
// the open screens.
func (a *App) modulesChanged(ctx context.Context) {
	if err := a.Scheduler.Reload(ctx); err != nil {
		a.Log.Error("reload triggers", "error", err)
	}
	a.Bus.Publish(eventbus.ServerTopic, "modules.changed", nil)
}
