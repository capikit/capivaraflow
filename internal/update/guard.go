package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// An update that does not come up must not leave the server down. Install
// keeps the binary it replaces; after the restart the updater asks the new
// server for its health, and if it does not answer with the new version in
// time the old binary goes back and the result says why. The app shows that
// result, so the administrator learns what happened without reading logs.

// previous is where the replaced binary is kept until the next update.
func previous(target string) string { return target + ".previous" }

// keepPrevious copies the running binary aside before it is replaced.
func keepPrevious(target string) error {
	src, err := os.Open(target)
	if err != nil {
		return err
	}
	defer src.Close()
	tmp, err := os.CreateTemp(filepath.Dir(target), ".capivaraflow-previous-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, src); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), previous(target))
}

// Rollback puts back the binary the last Install replaced.
func Rollback(target string) error {
	if _, err := os.Stat(previous(target)); err != nil {
		return errors.New("the previous binary was not kept")
	}
	return os.Rename(previous(target), target)
}

// WaitHealthy polls the server's health address until it reports version, or
// gives up after wait. The address is on this machine, so a certificate made
// for the public name is not checked.
func WaitHealthy(ctx context.Context, client *http.Client, url, version string, wait time.Duration) error {
	want := strings.TrimPrefix(version, "v")
	deadline := time.Now().Add(wait)
	last := errors.New("no answer")
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		res, err := client.Do(req)
		if err != nil {
			last = err
			continue
		}
		var h struct {
			Status  string `json:"status"`
			Version string `json:"version"`
		}
		err = json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&h)
		res.Body.Close()
		switch {
		case err != nil || res.StatusCode != http.StatusOK:
			last = fmt.Errorf("health answered %d", res.StatusCode)
		case strings.TrimPrefix(h.Version, "v") != want:
			last = fmt.Errorf("the server reports %s", h.Version)
		default:
			return nil
		}
	}
	return fmt.Errorf("capivaraflow %s did not come up in %s: %w", version, wait, last)
}

// Result is how the last update ended.
type Result struct {
	Version    string    `json:"version"` // the release asked for
	From       string    `json:"from"`    // what was installed before
	OK         bool      `json:"ok"`
	Error      string    `json:"error,omitempty"`
	RolledBack bool      `json:"rolledBack,omitempty"` // the previous version is running again
	At         time.Time `json:"at"`
}

// ResultFile is where the updater leaves the Result, beside the request.
func ResultFile(requestFile string) string {
	return filepath.Join(filepath.Dir(requestFile), "result")
}

// WriteResult records how an update ended. The folder belongs to the service
// user and this runs as root: the file is created anew and never followed.
func WriteResult(requestFile string, r Result) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	file := ResultFile(requestFile)
	if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscallNoFollow, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// readResult reads the last Result; nil when there is none or it is not one.
func readResult(requestFile string) *Result {
	st, err := os.Lstat(ResultFile(requestFile))
	if err != nil || !st.Mode().IsRegular() || st.Size() > 8<<10 {
		return nil
	}
	b, err := os.ReadFile(ResultFile(requestFile))
	if err != nil {
		return nil
	}
	var r Result
	if json.Unmarshal(b, &r) != nil || !Valid(r.Version) {
		return nil
	}
	return &r
}
