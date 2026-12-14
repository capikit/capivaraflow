//go:build linux

package container

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func openTestLog(t *testing.T, dir string, maxSize int64, maxFiles int) *logWriter {
	t.Helper()
	d, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	w, err := openLogWriter(d, maxSize, maxFiles)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Close() })
	return w
}

func logFiles(t *testing.T, dir string) map[string]int64 {
	t.Helper()
	out := map[string]int64{}
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		fi, _ := e.Info()
		out[e.Name()] = fi.Size()
	}
	return out
}

// wantSequence checks lines are "line N" for consecutive N ending at last.
func wantSequence(t *testing.T, lines []LogLine, last int) {
	t.Helper()
	for i, l := range lines {
		if want := "line " + strconv.Itoa(last-len(lines)+1+i); l.Text != want {
			t.Fatalf("line %d = %q, want %q (of %d lines)", i, l.Text, want, len(lines))
		}
	}
}

func TestLogRotation(t *testing.T) {
	// The directory is renamed after the writer opens it, the way the host
	// path disappears for init after pivot_root: rotation must still work.
	opened := t.TempDir()
	w := openTestLog(t, opened, 1000, 3)
	dir := opened + "-moved"
	if err := os.Rename(opened, dir); err != nil {
		t.Fatal(err)
	}
	defer os.Rename(dir, opened)

	lf := &logFollower{dir: dir}
	defer lf.Close()
	var followed []LogLine
	const total = 200
	for i := 1; i <= total; i++ {
		w.write("stdout", fmt.Sprintf("line %d", i))
		if i%5 == 0 { // fewer than one rotation between reads
			followed = append(followed, lf.next()...)
		}
	}
	followed = append(followed, lf.next()...)

	files := logFiles(t, dir)
	if len(files) != 3 {
		t.Fatalf("files = %v, want log.jsonl, .1 and .2", files)
	}
	for name, size := range files {
		if size > 1000 {
			t.Errorf("%s has %d bytes, over the limit", name, size)
		}
	}

	all, err := readLogs(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) < 20 || len(all) >= total {
		t.Fatalf("kept %d lines", len(all))
	}
	wantSequence(t, all, total)

	tail, _ := readLogs(dir, 25) // spans more than the current file
	if len(tail) != 25 {
		t.Fatalf("tail = %d lines", len(tail))
	}
	wantSequence(t, tail, total)

	if len(followed) != total {
		t.Fatalf("followed %d lines, want %d", len(followed), total)
	}
	wantSequence(t, followed, total)
}

func TestLogRotationSingleFileAndReopen(t *testing.T) {
	dir := t.TempDir()
	w := openTestLog(t, dir, 500, 1)
	for i := 1; i <= 50; i++ {
		w.write("stderr", fmt.Sprintf("line %d", i))
	}
	if files := logFiles(t, dir); len(files) != 1 || files[logName] > 500 {
		t.Fatalf("files = %v", files)
	}
	w.Close()

	// A restarted container appends and counts what is there.
	w = openTestLog(t, dir, 500, 1)
	before := logFiles(t, dir)[logName]
	if w.size != before {
		t.Fatalf("size = %d, file has %d", w.size, before)
	}
	w.write("stdout", "line 51")
	lines, _ := readLogs(dir, 0)
	wantSequence(t, lines, 51)
	if lines[len(lines)-1].Stream != "stdout" {
		t.Fatalf("last = %+v", lines[len(lines)-1])
	}
}

func TestReadLogsMissing(t *testing.T) {
	lines, err := readLogs(filepath.Join(t.TempDir(), "none"), 10)
	if err != nil || lines == nil || len(lines) != 0 {
		t.Fatalf("lines = %v, err = %v", lines, err)
	}
}

func TestEngineLogRotation(t *testing.T) {
	n := engine(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	// About 4 MB of records against 2 files of 1 MB.
	const total = 60000
	res, err := n.RunOnce(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "spam", strconv.Itoa(total)},
		LogMaxSizeMB: 1, LogMaxFiles: 2})
	if err != nil || res.ExitCode != 0 {
		t.Fatalf("run: %+v %v", res, err)
	}
	var lines []LogLine
	for _, l := range strings.Split(strings.TrimSuffix(res.Stdout, "\n"), "\n") {
		lines = append(lines, LogLine{Text: l})
	}
	if len(lines) >= total || len(lines) < total/10 {
		t.Fatalf("kept %d of %d lines", len(lines), total)
	}
	wantSequence(t, lines, total)
}
