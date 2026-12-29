package wallcron

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/robfig/cron/v3"
)

// oversleep leaves the runner as it is when the machine wakes up: the time
// of its next run has passed, and its timer, which stood still, does not know.
func oversleep(c *Cron) {
	c.Entries() // the runner is waiting on its timer
	first := reflect.ValueOf(c.Cron).Elem().FieldByName("entries").Index(0).UnsafePointer()
	(*cron.Entry)(first).Next = time.Now().Add(-2 * time.Hour)
}

func TestRunsWhatWasSleptThrough(t *testing.T) {
	ran, look := make(chan struct{}, 10), make(chan time.Time)
	quiet := func(what string) {
		t.Helper()
		select {
		case <-ran:
			t.Fatal(what)
		case <-time.After(100 * time.Millisecond):
		}
	}
	c := New()
	c.look = look
	at := time.Now().Add(-time.Hour) // the next one is 23 hours away
	id, err := c.AddFunc(at.Format("4 15 * * *"), func() { ran <- struct{}{} })
	if err != nil {
		t.Fatal(err)
	}
	c.Start()
	c.Start() // as with cron.Cron, twice is once
	look <- time.Now()
	quiet("it ran before its time")

	oversleep(c)
	quiet("the timer knew that the machine had slept: this package is not needed")
	look <- time.Now()
	select {
	case <-ran:
	case <-time.After(5 * time.Second):
		t.Fatal("what was slept through did not run")
	}
	look <- time.Now()
	quiet("it ran twice")

	if next := c.Next(id); !next.After(time.Now()) || next.Format("15:04") != at.Format("15:04") {
		t.Errorf("the next one is %v", next)
	}
	if !c.Next(id + 1).IsZero() {
		t.Error("an entry that is not there has a next run")
	}
	<-c.Stop().Done()
	select {
	case look <- time.Now():
		t.Error("it still looks at the clock after Stop")
	case <-time.After(100 * time.Millisecond):
	}
}

// Everything that runs on a schedule does it through this package.
func TestSchedulesUseIt(t *testing.T) {
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "node_modules" || path == filepath.Join("..", "wallcron")) {
			return filepath.SkipDir
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if strings.Contains(string(b), "cron.New(") && !strings.Contains(string(b), "wallcron.New(") {
			t.Errorf("%s: use wallcron.New, or its schedules wait for a machine that slept", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// By default it looks by itself.
func TestStartAndStop(t *testing.T) {
	c := New()
	ran := make(chan struct{}, 1)
	if _, err := c.AddFunc("@every 1s", func() {
		select {
		case ran <- struct{}{}:
		default:
		}
	}); err != nil {
		t.Fatal(err)
	}
	c.Start()
	select {
	case <-ran:
	case <-time.After(10 * time.Second):
		t.Fatal("the entry did not run")
	}
	<-c.Stop().Done()
	<-c.Stop().Done()
}
