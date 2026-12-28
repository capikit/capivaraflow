// Package backup makes and restores copies of a whole capivaraflow server: its
// database, the users' own tables, named volumes, certificates, installed
// modules and the images made on it, in one .tar.gz.
//
// It follows how k3s snapshots its datastore (etcd-snapshot: on a schedule,
// the newest N kept, restored with the server stopped), reduced to what
// capivaraflow keeps on disk. Images a registry has are left out: they are
// pulled again. The master key is never in a backup; a restore needs the same
// key to open the vault.
package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/robfig/cron/v3"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/oci"
	"capivaraflow/internal/wallcron"
)

// Format is the version of the archive layout.
const Format = 1

// Manifest describes a backup; it is the archive's first entry.
type Manifest struct {
	Format  int       `json:"format"`
	Version string    `json:"version"` // capivaraflow version that made it
	Created time.Time `json:"created"`
	Trigger string    `json:"trigger"` // schedule | manual | update
	// Database is "included" (SQLite) or "external" (Postgres, MySQL: back it
	// up with the database's own tools).
	Database   string   `json:"database"`
	Driver     string   `json:"driver"`
	Workspaces []string `json:"workspaces"` // users' data files included
	Volumes    []string `json:"volumes"`
	Images     []string `json:"images,omitempty"` // made on the server
}

// Info is a stored backup.
type Info struct {
	Name     string    `json:"name"`
	Size     int64     `json:"size"`
	Created  time.Time `json:"created"`
	Manifest *Manifest `json:"manifest,omitempty"`
}

// Snapshotter writes consistent copies of live SQLite databases.
type Snapshotter interface {
	// Database copies capivaraflow's own database to dst (SQLite only).
	Database(ctx context.Context, dst string) error
	// Workspaces lists the users' data files; Workspace copies one.
	Workspaces() ([]string, error)
	Workspace(ctx context.Context, ws, dst string) error
}

// Manager makes, lists and deletes backups, and runs the schedule.
type Manager struct {
	DataDir  string
	Dir      string // where backups are written
	Keep     int    // newest backups kept (0: no limit by count)
	KeepDays int    // days a backup is kept (0: no limit by age)
	// Persist remembers settings changed while running (Configure).
	Persist    func(ctx context.Context, s Settings) error
	Volumes    bool
	VolumesDir string // built-in engine's named volumes; empty when none
	// PackVolume, when set, writes a volume as a tar archive (names relative
	// to it). The engine reads as the containers' own users: a database
	// keeps its files closed to everyone else, this server's user included.
	PackVolume func(ctx context.Context, name string, w io.Writer) error
	Images     ImageSource // images made on this server; nil: left out
	Driver     string      // db.driver
	Version    string
	Snap       Snapshotter
	Log        *slog.Logger
	Paused     bool // none is made on the schedule
	// OnDone is told about each finished backup (audit), err nil on success.
	OnDone func(info Info, trigger string, err error)

	mu   sync.Mutex // one backup at a time
	cron *wallcron.Cron
	job  cron.EntryID

	state    sync.Mutex
	since    time.Time // when the backup being made started (zero: none)
	last     string    // why the last backup failed ("" when it worked)
	schedule string
}

// Status says whether a backup is being made and how the last one ended.
type Status struct {
	Running   bool       `json:"running"`
	Since     *time.Time `json:"since,omitempty"`
	LastError string     `json:"lastError,omitempty"`
}

// Status reports the backup being made, if any.
func (m *Manager) Status() Status {
	m.state.Lock()
	defer m.state.Unlock()
	st := Status{Running: !m.since.IsZero(), LastError: m.last}
	if st.Running {
		since := m.since
		st.Since = &since
	}
	return st
}

// ErrBusy is returned while another backup is being made.
var ErrBusy = errors.New("a backup is already being made")

// Begin starts a backup in the background (a large server takes minutes);
// done, if set, is told how it ended.
func (m *Manager) Begin(trigger string, done func(Info, error)) error {
	if !m.mu.TryLock() {
		return ErrBusy
	}
	go func() {
		defer m.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Hour)
		defer cancel()
		info, err := m.run(ctx, trigger)
		if err != nil {
			m.Log.Error("backup failed", "error", err)
		} else {
			m.Log.Info("backup made", "name", info.Name, "bytes", info.Size)
		}
		if done != nil {
			done(info, err)
		}
	}()
	return nil
}

var nameRe = regexp.MustCompile(`^capivaraflow-\d{8}-\d{6}(-\d+)?\.tar\.gz$`)

// ValidName tells whether name is a backup file name this package makes.
func ValidName(name string) bool { return nameRe.MatchString(name) }

// copied lists the data_dir folders a backup carries besides databases.
var copied = []string{"acme", "modules", "media"}

// Create makes a backup now and waits for it.
func (m *Manager) Create(ctx context.Context, trigger string) (Info, error) {
	if !m.mu.TryLock() {
		return Info{}, ErrBusy
	}
	defer m.mu.Unlock()
	return m.run(ctx, trigger)
}

// run makes a backup; the caller holds mu.
func (m *Manager) run(ctx context.Context, trigger string) (Info, error) {
	m.state.Lock()
	m.since = time.Now()
	m.state.Unlock()
	info, err := m.create(ctx, trigger)
	m.state.Lock()
	m.since, m.last = time.Time{}, ""
	if err != nil {
		m.last = err.Error()
	}
	m.state.Unlock()
	if m.OnDone != nil {
		m.OnDone(info, trigger, err)
	}
	if err == nil {
		m.prune()
	}
	return info, err
}

func (m *Manager) create(ctx context.Context, trigger string) (Info, error) {
	if err := os.MkdirAll(m.Dir, 0o700); err != nil {
		return Info{}, err
	}
	now := time.Now()
	name := "capivaraflow-" + now.Format("20060102-150405") + ".tar.gz"
	for i := 2; fileExists(filepath.Join(m.Dir, name)); i++ {
		name = fmt.Sprintf("capivaraflow-%s-%d.tar.gz", now.Format("20060102-150405"), i)
	}
	// Database copies are staged next to the backups (same disk, removed after).
	stage, err := os.MkdirTemp(m.Dir, ".stage-")
	if err != nil {
		return Info{}, err
	}
	defer os.RemoveAll(stage)

	man := Manifest{Format: Format, Version: m.Version, Created: now.UTC(), Trigger: trigger, Driver: m.Driver, Database: "external"}
	if m.Driver == "sqlite" {
		if err := m.Snap.Database(ctx, filepath.Join(stage, "capivaraflow.db")); err != nil {
			return Info{}, fmt.Errorf("copying the database: %w", err)
		}
		man.Database = "included"
	}
	wss, err := m.Snap.Workspaces()
	if err != nil {
		return Info{}, err
	}
	if err := os.Mkdir(filepath.Join(stage, "userdata"), 0o700); err != nil {
		return Info{}, err
	}
	for _, ws := range wss {
		if err := m.Snap.Workspace(ctx, ws, filepath.Join(stage, "userdata", ws+".db")); err != nil {
			return Info{}, fmt.Errorf("copying the data of workspace %s: %w", ws, err)
		}
		man.Workspaces = append(man.Workspaces, ws)
	}
	if m.Volumes && m.VolumesDir != "" {
		entries, _ := os.ReadDir(m.VolumesDir)
		for _, e := range entries {
			if e.IsDir() {
				man.Volumes = append(man.Volumes, e.Name())
			}
		}
	}

	var images []oci.Copy
	if m.Images != nil {
		if images, err = m.Images.Made(ctx); err != nil {
			return Info{}, fmt.Errorf("listing the images made here: %w", err)
		}
		man.Images = imageNames(images)
	}

	part := filepath.Join(m.Dir, "."+name+".partial")
	f, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return Info{}, err
	}
	defer os.Remove(part)
	// Fast compression: volumes often hold data that is compressed already.
	gz, _ := gzip.NewWriterLevel(f, gzip.BestSpeed)
	tw := tar.NewWriter(gz)
	werr := func() error {
		raw, _ := json.MarshalIndent(man, "", "  ")
		if err := tw.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o600, Size: int64(len(raw)), ModTime: now, Typeflag: tar.TypeReg}); err != nil {
			return err
		}
		if _, err := tw.Write(raw); err != nil {
			return err
		}
		if err := addTree(ctx, tw, stage, ""); err != nil {
			return err
		}
		for _, dir := range copied {
			if err := addTree(ctx, tw, filepath.Join(m.DataDir, dir), dir); err != nil {
				return err
			}
		}
		for _, v := range man.Volumes {
			if m.PackVolume != nil {
				if err := m.addPacked(ctx, tw, v); err != nil {
					return fmt.Errorf("volume %s: %w", v, err)
				}
				continue
			}
			if err := addTree(ctx, tw, filepath.Join(m.VolumesDir, v), "volumes/"+v); err != nil {
				return err
			}
		}
		if len(images) > 0 {
			if err := m.addImages(ctx, tw, images); err != nil {
				return err
			}
		}
		if err := tw.Close(); err != nil {
			return err
		}
		if err := gz.Close(); err != nil {
			return err
		}
		return f.Sync()
	}()
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return Info{}, werr
	}
	final := filepath.Join(m.Dir, name)
	if err := os.Rename(part, final); err != nil {
		return Info{}, err
	}
	st, err := os.Stat(final)
	if err != nil {
		return Info{}, err
	}
	return Info{Name: name, Size: st.Size(), Created: now, Manifest: &man}, nil
}

// addPacked copies a volume, as the engine archives it, into the backup
// under volumes/NAME.
func (m *Manager) addPacked(ctx context.Context, tw *tar.Writer, name string) error {
	return relay(ctx, tw, func(w io.Writer) error { return m.PackVolume(ctx, name, w) }, func(hdr *tar.Header) {
		// "./" is the volume's own folder.
		hdr.Name = "volumes/" + name + "/" + strings.TrimPrefix(hdr.Name, "./")
	})
}

// relay copies the entries of the archive pack writes into tw, each named
// anew.
func relay(ctx context.Context, tw *tar.Writer, pack func(io.Writer) error, rename func(*tar.Header)) error {
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := pack(pw)
		pw.CloseWithError(err)
		done <- err
	}()
	tr := tar.NewReader(pr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err == nil {
			err = ctx.Err()
		}
		if err == nil {
			rename(hdr)
			if err = tw.WriteHeader(hdr); err == nil && hdr.Typeflag == tar.TypeReg {
				_, err = io.Copy(tw, tr)
			}
		}
		if err != nil {
			pr.CloseWithError(err)
			if perr := <-done; perr != nil {
				return perr
			}
			return err
		}
	}
	return <-done
}

// addTree writes the files under root into the archive under prefix.
// Missing roots are skipped; only regular files, folders and links are kept.
func addTree(ctx context.Context, tw *tar.Writer, root, prefix string) error {
	if _, err := os.Lstat(root); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			// A file removed while walking (a container writing) is not an error.
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		name := filepath.ToSlash(filepath.Join(prefix, rel))
		if name == "." || name == "" {
			return nil
		}
		info, err := d.Info()
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		link := ""
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			if link, err = os.Readlink(p); err != nil {
				return nil
			}
		case info.IsDir(), info.Mode().IsRegular():
		default:
			return nil // sockets, devices, pipes
		}
		hdr, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return err
		}
		hdr.Name = name
		if info.IsDir() {
			hdr.Name += "/"
		}
		hdr.Uname, hdr.Gname = "", ""
		if !info.Mode().IsRegular() {
			return tw.WriteHeader(hdr)
		}
		f, err := os.Open(p)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		defer f.Close()
		// The size may change while a container writes; copy what the header says.
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		n, err := io.CopyN(tw, f, hdr.Size)
		if err == io.EOF {
			// The file shrank: pad so the archive stays valid.
			_, err = io.CopyN(tw, zeros{}, hdr.Size-n)
		}
		return err
	})
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

// List returns the stored backups, newest first.
func (m *Manager) List() ([]Info, error) {
	entries, err := os.ReadDir(m.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return []Info{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []Info{}
	for _, e := range entries {
		if e.IsDir() || !ValidName(e.Name()) {
			continue
		}
		st, err := e.Info()
		if err != nil {
			continue
		}
		info := Info{Name: e.Name(), Size: st.Size(), Created: st.ModTime()}
		if man, err := ReadManifest(filepath.Join(m.Dir, e.Name())); err == nil {
			info.Manifest = man
			info.Created = man.Created
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.After(out[j].Created) })
	return out, nil
}

// Path returns a stored backup's file, or an error for an unknown name.
func (m *Manager) Path(name string) (string, error) {
	if !ValidName(name) {
		return "", os.ErrNotExist
	}
	p := filepath.Join(m.Dir, name)
	if !fileExists(p) {
		return "", os.ErrNotExist
	}
	return p, nil
}

// Delete removes a stored backup.
func (m *Manager) Delete(name string) error {
	p, err := m.Path(name)
	if err != nil {
		return err
	}
	return os.Remove(p)
}

// prune deletes the backups past Keep and those older than KeepDays. The
// newest one always stays, whatever its age.
func (m *Manager) prune() {
	list, err := m.List()
	if err != nil {
		return
	}
	set := m.Settings()
	for i, b := range list {
		if i == 0 {
			continue
		}
		old := set.KeepDays > 0 && time.Since(b.Created) > time.Duration(set.KeepDays)*24*time.Hour
		if !old && (set.Keep <= 0 || i < set.Keep) {
			continue
		}
		if err := os.Remove(filepath.Join(m.Dir, b.Name)); err != nil {
			m.Log.Warn("could not delete an old backup", "name", b.Name, "error", err)
		}
	}
}

// Settings is what an administrator chooses about scheduled backups.
type Settings struct {
	Schedule string `json:"schedule"` // cron, server time; empty: off
	Keep     int    `json:"keep"`     // newest backups kept; 0: no limit by count
	KeepDays int    `json:"keepDays"` // days a backup is kept; 0: no limit by age
}

// Validate refuses a schedule that is not cron and limits that make no sense.
func (s Settings) Validate() error {
	if strings.TrimSpace(s.Schedule) != "" {
		if _, err := domain.ParseSchedule(s.Schedule); err != nil {
			return &domain.ValidationError{Field: "schedule", Message: "not a valid schedule (cron: minute hour day month weekday): " + err.Error()}
		}
	}
	if s.Keep < 0 || s.Keep > 1000 {
		return &domain.ValidationError{Field: "keep", Message: "keep between 1 and 1000 backups, or 0 for no limit"}
	}
	if s.KeepDays < 0 || s.KeepDays > 3650 {
		return &domain.ValidationError{Field: "keepDays", Message: "keep backups between 1 and 3650 days, or 0 for no limit"}
	}
	return nil
}

// Settings reports the schedule and retention in use.
func (m *Manager) Settings() Settings {
	m.state.Lock()
	defer m.state.Unlock()
	return Settings{Schedule: m.schedule, Keep: m.Keep, KeepDays: m.KeepDays}
}

// Configure changes the schedule and retention at once, while the server
// runs, and remembers them (Persist) so they survive a restart.
func (m *Manager) Configure(ctx context.Context, set Settings) error {
	set.Schedule = strings.TrimSpace(set.Schedule)
	if err := set.Validate(); err != nil {
		return err
	}
	if m.Persist != nil {
		if err := m.Persist(ctx, set); err != nil {
			return err
		}
	}
	return m.apply(set)
}

func (m *Manager) apply(set Settings) error {
	m.Stop()
	m.state.Lock()
	m.schedule, m.Keep, m.KeepDays = set.Schedule, set.Keep, set.KeepDays
	m.cron = nil
	m.state.Unlock()
	if set.Schedule == "" || m.Paused {
		return nil
	}
	when, err := domain.ParseSchedule(set.Schedule)
	if err != nil {
		return fmt.Errorf("backup.schedule: %w", err)
	}
	c := wallcron.New()
	job := c.Schedule(when, cron.FuncJob(func() {
		if err := m.Begin("schedule", nil); err != nil {
			m.Log.Warn("scheduled backup skipped", "error", err)
		}
	}))
	c.Start()
	m.state.Lock()
	m.cron, m.job = c, job
	m.state.Unlock()
	return nil
}

// Start runs scheduled backups until Stop, with the retention already set
// on the manager.
func (m *Manager) Start(schedule string) error {
	return m.apply(Settings{Schedule: strings.TrimSpace(schedule), Keep: m.Keep, KeepDays: m.KeepDays})
}

// Next is when the next scheduled backup runs (zero when off).
func (m *Manager) Next() time.Time {
	m.state.Lock()
	c, job := m.cron, m.job
	m.state.Unlock()
	if c == nil {
		return time.Time{}
	}
	return c.Next(job)
}

// Stop ends the schedule.
func (m *Manager) Stop() {
	m.state.Lock()
	c := m.cron
	m.state.Unlock()
	if c != nil {
		<-c.Stop().Done()
	}
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// ReadManifest reads a backup's manifest (its first entry).
func ReadManifest(file string) (*Manifest, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("not a capivaraflow backup: %w", err)
	}
	tr := tar.NewReader(gz)
	hdr, err := tr.Next()
	if err != nil || hdr.Name != "manifest.json" {
		return nil, errors.New("not a capivaraflow backup: no manifest")
	}
	var man Manifest
	if err := json.NewDecoder(io.LimitReader(tr, 1<<20)).Decode(&man); err != nil {
		return nil, fmt.Errorf("not a capivaraflow backup: %w", err)
	}
	if man.Format < 1 || man.Format > Format {
		return nil, fmt.Errorf("backup format %d is not supported by this version (up to %d): update capivaraflow first", man.Format, Format)
	}
	return &man, nil
}
