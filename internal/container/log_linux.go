//go:build linux

package container

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// A container's output is kept in log.jsonl in its directory. Init rotates
// it at a size limit: log.jsonl becomes log.jsonl.1, .1 becomes .2 and so on,
// and the oldest beyond the file limit is removed. Readers that hold the old
// file keep reading it (it is renamed, never truncated), the way Docker's
// json-file driver does.
const (
	logName = "log.jsonl"
	// DefaultLogMaxSize and DefaultLogMaxFiles bound each container's log:
	// at most 3 files of 10 MiB (the current one and two rotated).
	DefaultLogMaxSize  = 10 << 20
	DefaultLogMaxFiles = 3
)

// logWriter appends records to log.jsonl and rotates it. It works on a
// descriptor of the container directory (renameat/openat), so it keeps
// working after init's pivot_root, when the host path is no longer visible.
type logWriter struct {
	mu sync.Mutex
	// dir is the container directory, kept referenced here: an unreachable
	// *os.File is closed by its finalizer.
	dir      *os.File
	f        *os.File
	size     int64
	maxSize  int64
	maxFiles int
}

// openLogWriter opens (appending) the log in dir, opened by the caller.
// Limits of zero or less mean the defaults.
func openLogWriter(dir *os.File, maxSize int64, maxFiles int) (*logWriter, error) {
	if maxSize <= 0 {
		maxSize = DefaultLogMaxSize
	}
	if maxFiles <= 0 {
		maxFiles = DefaultLogMaxFiles
	}
	w := &logWriter{dir: dir, maxSize: maxSize, maxFiles: maxFiles}
	f, err := w.open(unix.O_APPEND)
	if err != nil {
		return nil, err
	}
	w.f = f
	if fi, err := f.Stat(); err == nil {
		w.size = fi.Size()
	}
	return w, nil
}

func (w *logWriter) fd() int { return int(w.dir.Fd()) }

func (w *logWriter) open(flags int) (*os.File, error) {
	fd, err := unix.Openat(w.fd(), logName, flags|unix.O_CREAT|unix.O_WRONLY|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: logName, Err: err}
	}
	return os.NewFile(uintptr(fd), logName), nil
}

// write appends one record, rotating first when it would pass the limit.
func (w *logWriter) write(stream, text string) {
	b, _ := json.Marshal(logRecord{T: time.Now().UTC(), S: stream, M: text})
	b = append(b, '\n')
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.size > 0 && w.size+int64(len(b)) > w.maxSize {
		if err := w.rotate(); err != nil && w.size >= w.maxSize {
			return // could not rotate: keep what is there rather than grow
		}
	}
	n, _ := w.f.Write(b)
	w.size += int64(n)
}

// rotate shifts the rotated files up by one, dropping the oldest, renames
// the current file to .1 and starts a new one.
func (w *logWriter) rotate() error {
	name := func(i int) string { return logName + "." + strconv.Itoa(i) }
	if w.maxFiles > 1 {
		if err := unix.Unlinkat(w.fd(), name(w.maxFiles-1), 0); err != nil && err != unix.ENOENT {
			return err
		}
		for i := w.maxFiles - 1; i > 1; i-- {
			if err := unix.Renameat(w.fd(), name(i-1), w.fd(), name(i)); err != nil && err != unix.ENOENT {
				return err
			}
		}
		if err := unix.Renameat(w.fd(), logName, w.fd(), name(1)); err != nil {
			return err
		}
	} else if err := unix.Unlinkat(w.fd(), logName, 0); err != nil && err != unix.ENOENT {
		return err
	}
	f, err := w.open(unix.O_TRUNC | unix.O_APPEND)
	if err != nil {
		return err
	}
	w.f.Close()
	w.f, w.size = f, 0
	return nil
}

func (w *logWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.f.Close()
}

// openLogFiles opens a container's log files, oldest first. The current
// file is opened first and then .1, .2...: if init rotates meanwhile, a name
// may point at a file already open, which is skipped (same inode).
func openLogFiles(dir string) ([]*os.File, error) {
	var files []*os.File
	var infos []os.FileInfo
	for i := 0; ; i++ {
		p := filepath.Join(dir, logName)
		if i > 0 {
			p += "." + strconv.Itoa(i)
		}
		f, err := os.Open(p)
		if errors.Is(err, fs.ErrNotExist) {
			if i == 0 {
				continue // rotating right now, or nothing written yet
			}
			break
		}
		if err != nil {
			for _, f := range files {
				f.Close()
			}
			return nil, err
		}
		fi, err := f.Stat()
		dup := err != nil
		for _, o := range infos {
			if !dup && os.SameFile(o, fi) {
				dup = true
			}
		}
		if dup {
			f.Close()
			continue
		}
		files, infos = append(files, f), append(infos, fi)
	}
	for i, j := 0, len(files)-1; i < j; i, j = i+1, j-1 {
		files[i], files[j] = files[j], files[i]
	}
	return files, nil
}

// readLogs returns the last tail lines of a container's log (all with 0),
// across rotated files, oldest first. Files are read newest first and
// reading stops once tail lines were found.
func readLogs(dir string, tail int) ([]LogLine, error) {
	files, err := openLogFiles(dir)
	if err != nil {
		return nil, err
	}
	defer func() {
		for _, f := range files {
			f.Close()
		}
	}()
	out := []LogLine{}
	for i := len(files) - 1; i >= 0; i-- {
		lines, err := decodeLog(files[i], tail)
		if err != nil {
			return nil, err
		}
		out = append(lines, out...)
		if tail > 0 && len(out) >= tail {
			return out[len(out)-tail:], nil
		}
	}
	return out, nil
}

// decodeLog reads the records of one file, keeping the last tail (0: all).
func decodeLog(r io.Reader, tail int) ([]LogLine, error) {
	var out []LogLine
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var rec logRecord
		if json.Unmarshal(sc.Bytes(), &rec) == nil {
			out = append(out, LogLine{Time: rec.T, Stream: rec.S, Text: rec.M})
			if tail > 0 && len(out) > 2*tail {
				out = append([]LogLine(nil), out[len(out)-tail:]...)
			}
		}
	}
	if tail > 0 && len(out) > tail {
		out = out[len(out)-tail:]
	}
	return out, sc.Err()
}

// logFollower reads a container's log as it grows, across rotations: it
// keeps the file it reads open, and when log.jsonl is a new file it first
// finishes the old one (now log.jsonl.1), then moves to the new one. More
// than one rotation between two reads skips the files in between.
type logFollower struct {
	dir     string
	f       *os.File
	pending []byte // a partial last line
}

// next returns the complete records written since the last call.
func (lf *logFollower) next() []LogLine {
	var out []LogLine
	for {
		if lf.f == nil {
			f, err := os.Open(filepath.Join(lf.dir, logName))
			if err != nil {
				return out
			}
			lf.f, lf.pending = f, nil
		}
		out = append(out, lf.drain()...)
		cur, err1 := lf.f.Stat()
		now, err2 := os.Stat(filepath.Join(lf.dir, logName))
		if err1 != nil || err2 != nil || os.SameFile(cur, now) {
			return out
		}
		// Rotated: read what was written before the rename, then switch.
		out = append(out, lf.drain()...)
		lf.f.Close()
		lf.f = nil
	}
}

func (lf *logFollower) drain() []LogLine {
	b, _ := io.ReadAll(lf.f)
	b = append(lf.pending, b...)
	end := bytes.LastIndexByte(b, '\n')
	if end < 0 {
		lf.pending = b
		return nil
	}
	lf.pending = append([]byte(nil), b[end+1:]...)
	lines, _ := decodeLog(bytes.NewReader(b[:end+1]), 0)
	return lines
}

func (lf *logFollower) Close() {
	if lf.f != nil {
		lf.f.Close()
	}
}
