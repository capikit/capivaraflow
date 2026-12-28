// Package wallcron runs things on cron schedules by the clock on the wall,
// also on a machine that goes to sleep.
package wallcron

import (
	"context"
	"sync"
	"time"

	"github.com/robfig/cron/v3"
)

// Cron is a cron.Cron that a machine going to sleep does not hold back.
//
// The runner waits for its next run on a timer, and Go's timers stand still
// while the machine is suspended: after a night with the lid closed,
// everything would run that many hours late. This one looks at the clock again
// every minute, and what came due meanwhile runs, once.
type Cron struct {
	*cron.Cron
	mu   sync.Mutex
	stop chan struct{}
	look <-chan time.Time // when to look at the clock; nil: every minute
}

// New gives a runner without entries, not started.
func New() *Cron { return &Cron{Cron: cron.New()} }

// Start runs the entries until Stop.
func (c *Cron) Start() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Cron.Start()
	if c.stop != nil {
		return
	}
	stop, look := make(chan struct{}), c.look
	c.stop = stop
	go func() {
		if look == nil {
			t := time.NewTicker(time.Minute)
			defer t.Stop()
			look = t.C
		}
		for {
			select {
			case <-stop:
				return
			case <-look:
				// The runner reads the clock whenever an entry is taken out,
				// and no entry has the number 0.
				c.Remove(0)
			}
		}
	}()
}

// Stop starts no more entries; the context ends with the ones running.
func (c *Cron) Stop() context.Context {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stop != nil {
		close(c.stop)
		c.stop = nil
	}
	return c.Cron.Stop()
}

// Next is when an entry runs next, zero for one that is not there.
func (c *Cron) Next(id cron.EntryID) time.Time {
	e := c.Entry(id)
	if e.Schedule == nil {
		return time.Time{}
	}
	return e.Schedule.Next(time.Now())
}
