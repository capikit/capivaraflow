// Package userdata keeps the data users store from their workflows and apps:
// tables of rows, in an SQLite file per workspace under <data_dir>/userdata.
//
// It is deliberately apart from capivaraflow's own database (users, workflows,
// executions): a user's rows never land there, and the file of a workspace is
// complete on its own (its table definitions live in it), so it can be backed
// up, exported or removed separately.
package userdata

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"capivaraflow/internal/sheet"
)

// ColumnType is the kind of value a column holds.
type ColumnType string

const (
	Text    ColumnType = "text"
	Number  ColumnType = "number"
	Boolean ColumnType = "boolean"
	Date    ColumnType = "date" // stored as RFC 3339 text
	JSON    ColumnType = "json" // objects and lists
)

// Column is one field of a table.
type Column struct {
	Name string     `json:"name" yaml:"name"`
	Type ColumnType `json:"type" yaml:"type"`
}

// Table describes a table and how many rows it holds.
type Table struct {
	Name    string   `json:"name"`
	Columns []Column `json:"columns"`
	Rows    int64    `json:"rows"`
	// ProjectID and FolderID place the table in a project of the workspace,
	// like a workflow; both are empty for a table in no project. The name stays
	// unique in the workspace, so steps and apps find a table by name wherever
	// it is.
	ProjectID string    `json:"projectId"`
	FolderID  string    `json:"folderId"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Place is where a table sits: a project of the workspace and a folder of
// that project. The zero value is "no project". Callers check that the
// project and folder exist; the user-data file does not know them.
type Place struct {
	ProjectID string `json:"projectId"`
	FolderID  string `json:"folderId"`
}

// Row is a stored row: the table's columns plus id, created_at, updated_at.
type Row = map[string]any

// Filter keeps rows whose column compares to Value. Ops: eq, ne, gt, gte, lt,
// lte, contains, startsWith, in (Value is a list), empty, notEmpty.
type Filter struct {
	Column string `json:"column"`
	Op     string `json:"op"`
	Value  any    `json:"value,omitempty"`
}

// Sort orders rows by a column.
type Sort struct {
	Column string `json:"column"`
	Desc   bool   `json:"desc,omitempty"`
}

// Query selects rows.
type Query struct {
	Where  []Filter `json:"where,omitempty"`
	Search string   `json:"search,omitempty"` // words, each in some column of the row
	Sort   []Sort   `json:"sort,omitempty"`
	Limit  int      `json:"limit,omitempty"` // default 100, at most MaxRows
	Offset int      `json:"offset,omitempty"`
}

// MaxRows bounds one query.
const MaxRows = 1000

// System columns every table has.
var system = []Column{{"id", Number}, {"created_at", Date}, {"updated_at", Date}}

var (
	// ErrNotFound is returned for a missing table or row.
	ErrNotFound = errors.New("not found")
	nameRE      = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)
)

// Store opens the workspace files on demand.
type Store struct {
	dir string
	mu  sync.Mutex
	dbs map[string]*sql.DB
	// one writer per workspace: schema changes and their row rewrites must not
	// interleave.
	locks map[string]*sync.Mutex
}

// New returns a store keeping its files in dir (created when first needed).
func New(dir string) *Store {
	return &Store{dir: dir, dbs: map[string]*sql.DB{}, locks: map[string]*sync.Mutex{}}
}

// Dir is where the workspace files live.
func (s *Store) Dir() string { return s.dir }

// Close closes every open file.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var first error
	for k, db := range s.dbs {
		if err := db.Close(); err != nil && first == nil {
			first = err
		}
		delete(s.dbs, k)
	}
	return first
}

// Path is the file of a workspace.
func (s *Store) Path(ws string) (string, error) {
	if ws == "" || strings.ContainsAny(ws, `/\.`) {
		return "", fmt.Errorf("invalid workspace id %q", ws)
	}
	return filepath.Join(s.dir, ws+".db"), nil
}

func (s *Store) open(ws string) (*sql.DB, *sync.Mutex, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if db, ok := s.dbs[ws]; ok {
		return db, s.locks[ws], nil
	}
	p, err := s.Path(ws)
	if err != nil {
		return nil, nil, err
	}
	if err := os.MkdirAll(s.dir, 0o750); err != nil {
		return nil, nil, fmt.Errorf("create %s: %w", s.dir, err)
	}
	// The driver by its own name: it is the one that has the function of
	// search.go.
	db, err := sql.Open("sqlite", "file:"+p+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(on)")
	if err != nil {
		return nil, nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS _capivaraflow_tables (
		name TEXT PRIMARY KEY, columns TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`); err != nil {
		db.Close()
		return nil, nil, fmt.Errorf("open user data: %w", err)
	}
	if err := upgrade(db); err != nil {
		db.Close()
		return nil, nil, fmt.Errorf("open user data: %w", err)
	}
	_ = os.Chmod(p, 0o640)
	s.dbs[ws] = db
	s.locks[ws] = &sync.Mutex{}
	return db, s.locks[ws], nil
}

// upgrade brings an older workspace file up to date. Changes are only
// additions: files written by earlier versions keep every table and row.
//
//   - project_id, folder_id (nullable): where the table sits; NULL in older
//     files, which is "no project".
func upgrade(db *sql.DB) error {
	for _, col := range []string{"project_id", "folder_id"} {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('_capivaraflow_tables') WHERE name = ?`, col).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			if _, err := db.Exec(`ALTER TABLE _capivaraflow_tables ADD COLUMN ` + col + ` TEXT`); err != nil {
				return err
			}
		}
	}
	return nil
}

// ValidName reports whether name can name a table or column.
func ValidName(name string) error {
	if !nameRE.MatchString(name) {
		return fmt.Errorf("%q is not a valid name: use lower-case letters, digits and _, starting with a letter", name)
	}
	return nil
}

// Slug turns a label ("Cotações do dia") into a valid name ("cotacoes_do_dia").
func Slug(label string) string {
	repl := strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "é", "e", "ê", "e", "è", "e", "í", "i", "î", "i",
		"ó", "o", "ô", "o", "õ", "o", "ö", "o", "ú", "u", "ü", "u", "ç", "c", "ñ", "n")
	s := repl.Replace(strings.ToLower(strings.TrimSpace(label)))
	var b strings.Builder
	last := byte('_')
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			b.WriteByte(c)
			last = c
		} else if last != '_' {
			b.WriteByte('_')
			last = '_'
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		return ""
	}
	if out[0] >= '0' && out[0] <= '9' {
		out = "t_" + out
	}
	if len(out) > 63 {
		out = out[:63]
	}
	return out
}

// ColumnFor is the column a field goes in: its own name when a column can have
// it, else the closest one ("submittedAt" is submittedat, "Valor total" is
// valor_total). A field that would become one of the columns every row has
// (id, created_at, updated_at) keeps its name, which no column has.
func ColumnFor(field string) string {
	field = strings.TrimSpace(field)
	if ValidName(field) == nil {
		return field
	}
	if s := Slug(field); s != "" && !isSystem(s) {
		return s
	}
	return field
}

func validType(t ColumnType) bool {
	switch t {
	case Text, Number, Boolean, Date, JSON:
		return true
	}
	return false
}

func isSystem(name string) bool { return name == "id" || name == "created_at" || name == "updated_at" }

func physical(table string) string { return `"t_` + table + `"` }
func quote(col string) string      { return `"` + col + `"` }

func sqlType(t ColumnType) string {
	switch t {
	case Number:
		return "REAL"
	case Boolean:
		return "INTEGER"
	}
	return "TEXT"
}

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

// ListTables lists the tables of a workspace, by name.
func (s *Store) ListTables(ctx context.Context, ws string) ([]Table, error) {
	db, _, err := s.open(ws)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT `+tableFields+` FROM _capivaraflow_tables ORDER BY name`)
	if err != nil {
		return nil, err
	}
	var out []Table
	for rows.Next() {
		t, err := scanTable(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+physical(out[i].Name)).Scan(&out[i].Rows)
	}
	return out, nil
}

type scanner interface{ Scan(...any) error }

const tableFields = `name, columns, created_at, updated_at, COALESCE(project_id, ''), COALESCE(folder_id, '')`

func scanTable(r scanner) (Table, error) {
	var t Table
	var cols, c, u string
	if err := r.Scan(&t.Name, &cols, &c, &u, &t.ProjectID, &t.FolderID); err != nil {
		return t, err
	}
	if err := json.Unmarshal([]byte(cols), &t.Columns); err != nil {
		return t, fmt.Errorf("table %s: %w", t.Name, err)
	}
	t.CreatedAt, _ = time.Parse(time.RFC3339Nano, c)
	t.UpdatedAt, _ = time.Parse(time.RFC3339Nano, u)
	return t, nil
}

// GetTable returns one table.
func (s *Store) GetTable(ctx context.Context, ws, name string) (Table, error) {
	db, _, err := s.open(ws)
	if err != nil {
		return Table{}, err
	}
	return getTable(ctx, db, name, true)
}

func getTable(ctx context.Context, db queryer, name string, count bool) (Table, error) {
	t, err := scanTable(db.QueryRowContext(ctx, `SELECT `+tableFields+` FROM _capivaraflow_tables WHERE name = ?`, name))
	if errors.Is(err, sql.ErrNoRows) {
		return t, fmt.Errorf("table %q: %w", name, ErrNotFound)
	}
	if err != nil {
		return t, err
	}
	if count {
		_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+physical(name)).Scan(&t.Rows)
	}
	return t, nil
}

type queryer interface {
	QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error)
}

// CheckColumns checks the columns of a new table, or those a table gets.
func CheckColumns(cols []Column) error {
	seen := map[string]bool{}
	for _, c := range cols {
		if err := ValidName(c.Name); err != nil {
			return err
		}
		if isSystem(c.Name) {
			return fmt.Errorf("column %q is added by capivaraflow to every table: leave it out, or give yours another name", c.Name)
		}
		if !validType(c.Type) {
			return fmt.Errorf("column %q: type must be text, number, boolean, date or json (got %q)", c.Name, c.Type)
		}
		if seen[c.Name] {
			return fmt.Errorf("column %q appears twice", c.Name)
		}
		seen[c.Name] = true
	}
	return nil
}

// CreateTable creates a table in no project.
func (s *Store) CreateTable(ctx context.Context, ws, name string, cols []Column) (Table, error) {
	return s.CreateTableAt(ctx, ws, name, cols, Place{})
}

// nullable stores "" as NULL.
func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// CreateTableAt creates a table in a project and folder.
func (s *Store) CreateTableAt(ctx context.Context, ws, name string, cols []Column, at Place) (Table, error) {
	if at.ProjectID == "" && at.FolderID != "" {
		return Table{}, errors.New("a folder needs its project")
	}
	if err := ValidName(name); err != nil {
		return Table{}, err
	}
	if err := CheckColumns(cols); err != nil {
		return Table{}, err
	}
	if cols == nil {
		cols = []Column{}
	}
	db, mu, err := s.open(ws)
	if err != nil {
		return Table{}, err
	}
	mu.Lock()
	defer mu.Unlock()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Table{}, err
	}
	defer tx.Rollback()
	if _, err := getTable(ctx, tx, name, false); err == nil {
		return Table{}, fmt.Errorf("table %q already exists", name)
	}
	defs := []string{`"id" INTEGER PRIMARY KEY AUTOINCREMENT`, `"created_at" TEXT NOT NULL`, `"updated_at" TEXT NOT NULL`}
	for _, c := range cols {
		defs = append(defs, quote(c.Name)+" "+sqlType(c.Type))
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE `+physical(name)+` (`+strings.Join(defs, ", ")+`)`); err != nil {
		return Table{}, err
	}
	b, _ := json.Marshal(cols)
	ts := now()
	if _, err := tx.ExecContext(ctx, `INSERT INTO _capivaraflow_tables (name, columns, created_at, updated_at, project_id, folder_id) VALUES (?, ?, ?, ?, ?, ?)`,
		name, string(b), ts, ts, nullable(at.ProjectID), nullable(at.FolderID)); err != nil {
		return Table{}, err
	}
	if err := tx.Commit(); err != nil {
		return Table{}, err
	}
	return s.GetTable(ctx, ws, name)
}

// Change alters a table's columns.
type Change struct {
	Add    []Column          `json:"add,omitempty"`
	Drop   []string          `json:"drop,omitempty"`
	Rename map[string]string `json:"rename,omitempty"` // old → new
}

// AlterTable adds, renames and drops columns.
func (s *Store) AlterTable(ctx context.Context, ws, name string, ch Change) (Table, error) {
	db, mu, err := s.open(ws)
	if err != nil {
		return Table{}, err
	}
	mu.Lock()
	defer mu.Unlock()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Table{}, err
	}
	defer tx.Rollback()
	t, err := getTable(ctx, tx, name, false)
	if err != nil {
		return Table{}, err
	}
	cols := t.Columns
	idx := func(n string) int {
		for i, c := range cols {
			if c.Name == n {
				return i
			}
		}
		return -1
	}
	for _, d := range ch.Drop {
		i := idx(d)
		if i < 0 {
			return Table{}, fmt.Errorf("table %s has no column %q", name, d)
		}
		if _, err := tx.ExecContext(ctx, `ALTER TABLE `+physical(name)+` DROP COLUMN `+quote(d)); err != nil {
			return Table{}, err
		}
		cols = append(cols[:i:i], cols[i+1:]...)
	}
	olds := make([]string, 0, len(ch.Rename))
	for o := range ch.Rename {
		olds = append(olds, o)
	}
	sort.Strings(olds)
	for _, o := range olds {
		n := ch.Rename[o]
		i := idx(o)
		if i < 0 {
			return Table{}, fmt.Errorf("table %s has no column %q", name, o)
		}
		if err := ValidName(n); err != nil {
			return Table{}, err
		}
		if isSystem(n) || idx(n) >= 0 {
			return Table{}, fmt.Errorf("column %q already exists", n)
		}
		if _, err := tx.ExecContext(ctx, `ALTER TABLE `+physical(name)+` RENAME COLUMN `+quote(o)+` TO `+quote(n)); err != nil {
			return Table{}, err
		}
		cols[i].Name = n
	}
	if err := CheckColumns(ch.Add); err != nil {
		return Table{}, err
	}
	for _, c := range ch.Add {
		if idx(c.Name) >= 0 {
			return Table{}, fmt.Errorf("column %q already exists", c.Name)
		}
		if _, err := tx.ExecContext(ctx, `ALTER TABLE `+physical(name)+` ADD COLUMN `+quote(c.Name)+" "+sqlType(c.Type)); err != nil {
			return Table{}, err
		}
		cols = append(cols, c)
	}
	b, _ := json.Marshal(cols)
	if _, err := tx.ExecContext(ctx, `UPDATE _capivaraflow_tables SET columns = ?, updated_at = ? WHERE name = ?`, string(b), now(), name); err != nil {
		return Table{}, err
	}
	if err := tx.Commit(); err != nil {
		return Table{}, err
	}
	return s.GetTable(ctx, ws, name)
}

// MoveTable places a table in another project and folder (the zero Place:
// no project). Its name, columns and rows stay as they are.
func (s *Store) MoveTable(ctx context.Context, ws, name string, to Place) (Table, error) {
	if to.ProjectID == "" && to.FolderID != "" {
		return Table{}, errors.New("a folder needs its project")
	}
	db, mu, err := s.open(ws)
	if err != nil {
		return Table{}, err
	}
	mu.Lock()
	res, err := db.ExecContext(ctx, `UPDATE _capivaraflow_tables SET project_id = ?, folder_id = ? WHERE name = ?`,
		nullable(to.ProjectID), nullable(to.FolderID), name)
	mu.Unlock()
	if err != nil {
		return Table{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Table{}, fmt.Errorf("table %q: %w", name, ErrNotFound)
	}
	return s.GetTable(ctx, ws, name)
}

// DropTable removes a table and its rows.
func (s *Store) DropTable(ctx context.Context, ws, name string) error {
	db, mu, err := s.open(ws)
	if err != nil {
		return err
	}
	mu.Lock()
	defer mu.Unlock()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := getTable(ctx, tx, name, false); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DROP TABLE IF EXISTS `+physical(name)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM _capivaraflow_tables WHERE name = ?`, name); err != nil {
		return err
	}
	return tx.Commit()
}

// InferColumns proposes columns for the fields of rows that table t lacks.
func InferColumns(t Table, rows []map[string]any) []Column {
	have := map[string]bool{}
	for _, c := range append(t.Columns, system...) {
		have[c.Name] = true
	}
	var out []Column
	seen := map[string]bool{}
	for _, r := range rows {
		keys := make([]string, 0, len(r))
		for k := range r {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if have[k] || seen[k] || ValidName(k) != nil {
				continue
			}
			v := r[k]
			if v == nil {
				continue
			}
			seen[k] = true
			kind := typeOf(v)
			if kind == Date && !onlyDates(rows, k) {
				kind = Text
			}
			out = append(out, Column{Name: k, Type: kind})
		}
	}
	return out
}

func typeOf(v any) ColumnType {
	switch x := v.(type) {
	case bool:
		return Boolean
	case float64, float32, int, int64, int32, json.Number:
		return Number
	case map[string]any, []any:
		return JSON
	case time.Time:
		return Date
	case string:
		if isDate(x) {
			return Date
		}
	}
	return Text
}

// isDate reports whether a text is a moment (RFC 3339) or a day, as the date
// of a form is (2006-01-02).
func isDate(s string) bool {
	for _, f := range []string{time.RFC3339, time.DateOnly} {
		if _, err := time.Parse(f, s); err == nil {
			return true
		}
	}
	return false
}

// onlyDates reports whether every row has a date, or nothing, in a field: one
// text among them ("to be agreed") would not fit in a date column.
func onlyDates(rows []map[string]any, field string) bool {
	for _, r := range rows {
		if s, ok := r[field].(string); ok && strings.TrimSpace(s) != "" && !isDate(s) {
			return false
		}
	}
	return true
}

// EnsureTable returns the table, creating it (in no project) or adding the
// columns rows need when allowed.
func (s *Store) EnsureTable(ctx context.Context, ws, name string, rows []map[string]any, create, addColumns bool) (Table, error) {
	return s.EnsureTableAt(ctx, ws, name, rows, create, addColumns, Place{})
}

// EnsureTableAt is EnsureTable for steps that write rows: a table it creates
// goes to at (the project of the workflow that writes them); an existing
// table stays where it is.
func (s *Store) EnsureTableAt(ctx context.Context, ws, name string, rows []map[string]any, create, addColumns bool, at Place) (Table, error) {
	t, err := s.GetTable(ctx, ws, name)
	if errors.Is(err, ErrNotFound) && create {
		return s.CreateTableAt(ctx, ws, name, InferColumns(Table{}, rows), at)
	}
	if err != nil {
		return t, err
	}
	if addColumns {
		if add := InferColumns(t, rows); len(add) > 0 {
			return s.AlterTable(ctx, ws, name, Change{Add: add})
		}
	}
	return t, nil
}

// readDate reads a date the ways people and programs write one.
func readDate(s string) (time.Time, bool) {
	for _, f := range []string{time.RFC3339Nano, "2006-01-02 15:04:05", "2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02", "02/01/2006 15:04", "02/01/2006"} {
		if t, err := time.Parse(f, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// encode converts a value for a column; it fails on values that cannot be one.
func encode(c Column, v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	switch c.Type {
	case Number:
		switch x := v.(type) {
		case float64:
			// 1/0 in an expression: nothing could read the row back.
			if math.IsInf(x, 0) || math.IsNaN(x) {
				return nil, fmt.Errorf("column %s: %v is not a number", c.Name, x)
			}
			return x, nil
		case float32:
			return encode(c, float64(x))
		case int:
			return float64(x), nil
		case int64:
			return float64(x), nil
		case json.Number:
			return x.Float64()
		case bool:
			if x {
				return 1.0, nil
			}
			return 0.0, nil
		case string:
			s := strings.TrimSpace(x)
			if s == "" {
				return nil, nil
			}
			f, ok := sheet.ParseNumber(s)
			if !ok {
				return nil, fmt.Errorf("column %s: %q is not a number", c.Name, x)
			}
			return f, nil
		}
		return nil, fmt.Errorf("column %s: %v is not a number", c.Name, v)
	case Boolean:
		switch x := v.(type) {
		case bool:
			if x {
				return 1, nil
			}
			return 0, nil
		case float64:
			if x != 0 {
				return 1, nil
			}
			return 0, nil
		case string:
			s := strings.ToLower(strings.TrimSpace(x))
			if yes, ok := sheet.ParseBool(s); ok {
				return encode(c, yes)
			}
			switch s {
			case "1", "y", "on":
				return 1, nil
			case "0", "n", "off":
				return 0, nil
			case "":
				return nil, nil
			}
		}
		return nil, fmt.Errorf("column %s: %v is not true or false", c.Name, v)
	case Date:
		switch x := v.(type) {
		case time.Time:
			return x.UTC().Format(time.RFC3339Nano), nil
		case float64: // unix seconds or milliseconds
			if x > 1e11 {
				return time.UnixMilli(int64(x)).UTC().Format(time.RFC3339Nano), nil
			}
			return time.Unix(int64(x), 0).UTC().Format(time.RFC3339Nano), nil
		case string:
			s := strings.TrimSpace(x)
			if s == "" {
				return nil, nil
			}
			if t, ok := readDate(s); ok {
				return t.UTC().Format(time.RFC3339Nano), nil
			}
			return nil, fmt.Errorf("column %s: %q is not a date (use 2006-01-02 or RFC 3339)", c.Name, x)
		}
		return nil, fmt.Errorf("column %s: %v is not a date", c.Name, v)
	case JSON:
		if s, ok := v.(string); ok && json.Valid([]byte(s)) {
			return s, nil
		}
		b, err := json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("column %s: %w", c.Name, err)
		}
		return string(b), nil
	}
	switch x := v.(type) {
	case string:
		return x, nil
	case map[string]any, []any:
		b, _ := json.Marshal(x)
		return string(b), nil
	}
	return fmt.Sprint(v), nil
}

func decode(t ColumnType, v any) any {
	if v == nil {
		return nil
	}
	switch t {
	case Number:
		switch x := v.(type) {
		case float64:
			if x == float64(int64(x)) && x < 1e15 && x > -1e15 {
				return int64(x)
			}
			return x
		case int64:
			return x
		}
	case Boolean:
		switch x := v.(type) {
		case int64:
			return x != 0
		case float64:
			return x != 0
		}
	case JSON:
		var out any
		var s string
		switch x := v.(type) {
		case string:
			s = x
		case []byte:
			s = string(x)
		}
		if json.Unmarshal([]byte(s), &out) == nil {
			return out
		}
	}
	if b, ok := v.([]byte); ok {
		return string(b)
	}
	return v
}

func (t Table) column(name string) (Column, bool) {
	for _, c := range system {
		if c.Name == name {
			return c, true
		}
	}
	for _, c := range t.Columns {
		if c.Name == name {
			return c, true
		}
	}
	return Column{}, false
}

func (t Table) all() []Column { return append(append([]Column{}, system...), t.Columns...) }

// values maps a row to its table's columns; unknown fields are an error so a
// typo does not vanish silently.
func (t Table) values(r map[string]any) ([]string, []any, error) {
	var cols []string
	var vals []any
	keys := make([]string, 0, len(r))
	for k := range r {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if isSystem(k) {
			continue
		}
		c, ok := t.column(k)
		if !ok {
			return nil, nil, fmt.Errorf("table %s has no column %q (columns: %s)", t.Name, k, strings.Join(t.names(), ", "))
		}
		v, err := encode(c, r[k])
		if err != nil {
			return nil, nil, err
		}
		cols = append(cols, k)
		vals = append(vals, v)
	}
	return cols, vals, nil
}

// known is a row to add without the empty fields the table has no column for:
// nothing of them would be kept, and nothing says what column they would be.
func (t Table) known(r map[string]any) map[string]any {
	out := make(map[string]any, len(r))
	for k, v := range r {
		if _, ok := t.column(k); ok || v != nil {
			out[k] = v
		}
	}
	return out
}

func (t Table) names() []string {
	out := make([]string, len(t.Columns))
	for i, c := range t.Columns {
		out[i] = c.Name
	}
	return out
}

// Insert adds rows and returns them as stored.
func (s *Store) Insert(ctx context.Context, ws, name string, rows []map[string]any) ([]Row, error) {
	db, mu, err := s.open(ws)
	if err != nil {
		return nil, err
	}
	mu.Lock()
	defer mu.Unlock()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	t, err := getTable(ctx, tx, name, false)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(rows))
	for i, r := range rows {
		id, err := insertRow(ctx, tx, t, r)
		if err != nil {
			if len(rows) > 1 {
				err = &RowError{Row: i + 1, Err: err}
			}
			return nil, err
		}
		ids = append(ids, id)
	}
	out, err := byIDs(ctx, tx, t, ids)
	if err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

func insertRow(ctx context.Context, tx queryer, t Table, r map[string]any) (int64, error) {
	cols, vals, err := t.values(t.known(r))
	if err != nil {
		return 0, err
	}
	ts := now()
	cols = append(cols, "created_at", "updated_at")
	vals = append(vals, ts, ts)
	q := make([]string, len(cols))
	for i := range q {
		q[i] = "?"
		cols[i] = quote(cols[i])
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO `+physical(t.Name)+` (`+strings.Join(cols, ", ")+`) VALUES (`+strings.Join(q, ", ")+`)`, vals...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// UpsertResult is a stored row and whether it was inserted or updated.
type UpsertResult struct {
	Row    Row    `json:"row"`
	Action string `json:"action"` // inserted | updated | unchanged
}

// CheckKey refuses rows that have no value for a key column, saying what they
// have instead: a row with nothing to be found by cannot be added or updated.
// Whoever creates the table for the rows asks first, so a mistake leaves no
// table with the wrong columns behind.
func CheckKey(key []string, rows []map[string]any) error {
	if len(key) == 0 {
		return errors.New("upsert needs at least one key column")
	}
	for i, r := range rows {
		for _, k := range key {
			if _, ok := r[k]; ok {
				continue
			}
			has := make([]string, 0, len(r))
			for f := range r {
				has = append(has, f)
			}
			sort.Strings(has)
			fields := "it has no columns"
			if len(has) > 0 {
				fields = "it has: " + strings.Join(has[:min(len(has), 30)], ", ")
			}
			return fmt.Errorf("row %d has no value for the key column %q (%s)", i+1, k, fields)
		}
	}
	return nil
}

// Upsert updates the row whose key columns match each input row, or inserts
// it when there is none.
func (s *Store) Upsert(ctx context.Context, ws, name string, key []string, rows []map[string]any) ([]UpsertResult, error) {
	if err := CheckKey(key, rows); err != nil {
		return nil, err
	}
	db, mu, err := s.open(ws)
	if err != nil {
		return nil, err
	}
	mu.Lock()
	defer mu.Unlock()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	t, err := getTable(ctx, tx, name, false)
	if err != nil {
		return nil, err
	}
	out := make([]UpsertResult, 0, len(rows))
	for _, r := range rows {
		var where []Filter
		for _, k := range key {
			where = append(where, Filter{Column: k, Op: "eq", Value: r[k]})
		}
		found, err := selectRows(ctx, tx, t, Query{Where: where, Limit: 2})
		if err != nil {
			return nil, err
		}
		switch len(found) {
		case 0:
			id, err := insertRow(ctx, tx, t, r)
			if err != nil {
				return nil, err
			}
			got, err := byIDs(ctx, tx, t, []int64{id})
			if err != nil {
				return nil, err
			}
			out = append(out, UpsertResult{Row: got[0], Action: "inserted"})
		case 1:
			id := found[0]["id"].(int64)
			changed, err := updateRow(ctx, tx, t, id, t.known(r), found[0])
			if err != nil {
				return nil, err
			}
			got, err := byIDs(ctx, tx, t, []int64{id})
			if err != nil {
				return nil, err
			}
			action := "unchanged"
			if changed {
				action = "updated"
			}
			out = append(out, UpsertResult{Row: got[0], Action: action})
		default:
			return nil, fmt.Errorf("more than one row of %s matches the key %v: use columns that identify one row", name, key)
		}
	}
	return out, tx.Commit()
}

func updateRow(ctx context.Context, tx queryer, t Table, id int64, r map[string]any, before Row) (bool, error) {
	cols, vals, err := t.values(r)
	if err != nil {
		return false, err
	}
	if before != nil {
		same := true
		for i, c := range cols {
			col, _ := t.column(c)
			if fmt.Sprint(decode(col.Type, vals[i])) != fmt.Sprint(normal(before[c])) {
				same = false
				break
			}
		}
		if same {
			return false, nil
		}
	}
	if len(cols) == 0 {
		return false, nil
	}
	set := make([]string, len(cols))
	for i, c := range cols {
		set[i] = quote(c) + " = ?"
	}
	set = append(set, `"updated_at" = ?`)
	vals = append(vals, now(), id)
	res, err := tx.ExecContext(ctx, `UPDATE `+physical(t.Name)+` SET `+strings.Join(set, ", ")+` WHERE "id" = ?`, vals...)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, fmt.Errorf("row %d of %s: %w", id, t.Name, ErrNotFound)
	}
	return true, nil
}

// normal makes decoded JSON values comparable with fmt.Sprint.
func normal(v any) any {
	switch v.(type) {
	case map[string]any, []any:
		b, _ := json.Marshal(v)
		var out any
		_ = json.Unmarshal(b, &out)
		return out
	}
	return v
}

// Update changes one row.
func (s *Store) Update(ctx context.Context, ws, name string, id int64, values map[string]any) (Row, error) {
	db, mu, err := s.open(ws)
	if err != nil {
		return nil, err
	}
	mu.Lock()
	defer mu.Unlock()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	t, err := getTable(ctx, tx, name, false)
	if err != nil {
		return nil, err
	}
	if _, err := updateRow(ctx, tx, t, id, values, nil); err != nil {
		return nil, err
	}
	got, err := byIDs(ctx, tx, t, []int64{id})
	if err != nil {
		return nil, err
	}
	if len(got) == 0 {
		return nil, fmt.Errorf("row %d of %s: %w", id, name, ErrNotFound)
	}
	return got[0], tx.Commit()
}

// UpdateWhere sets values on every row matching where and returns how many.
func (s *Store) UpdateWhere(ctx context.Context, ws, name string, where []Filter, values map[string]any) (int64, error) {
	db, mu, err := s.open(ws)
	if err != nil {
		return 0, err
	}
	mu.Lock()
	defer mu.Unlock()
	t, err := getTable(ctx, db, name, false)
	if err != nil {
		return 0, err
	}
	cols, vals, err := t.values(values)
	if err != nil {
		return 0, err
	}
	if len(cols) == 0 {
		return 0, nil
	}
	set := make([]string, len(cols))
	for i, c := range cols {
		set[i] = quote(c) + " = ?"
	}
	set = append(set, `"updated_at" = ?`)
	vals = append(vals, now())
	cond, args, err := t.where(where)
	if err != nil {
		return 0, err
	}
	res, err := db.ExecContext(ctx, `UPDATE `+physical(name)+` SET `+strings.Join(set, ", ")+cond, append(vals, args...)...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Delete removes the rows matching where (all rows need an explicit
// all=true) and returns how many.
func (s *Store) Delete(ctx context.Context, ws, name string, where []Filter, all bool) (int64, error) {
	if len(where) == 0 && !all {
		return 0, errors.New("say which rows to delete (a filter), or delete all rows explicitly")
	}
	db, mu, err := s.open(ws)
	if err != nil {
		return 0, err
	}
	mu.Lock()
	defer mu.Unlock()
	t, err := getTable(ctx, db, name, false)
	if err != nil {
		return 0, err
	}
	cond, args, err := t.where(where)
	if err != nil {
		return 0, err
	}
	res, err := db.ExecContext(ctx, `DELETE FROM `+physical(name)+cond, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Select returns the rows a query matches and how many match in total.
func (s *Store) Select(ctx context.Context, ws, name string, q Query) ([]Row, int64, error) {
	db, _, err := s.open(ws)
	if err != nil {
		return nil, 0, err
	}
	t, err := getTable(ctx, db, name, false)
	if err != nil {
		return nil, 0, err
	}
	rows, err := selectRows(ctx, db, t, q)
	if err != nil {
		return nil, 0, err
	}
	cond, args, err := t.matching(q)
	if err != nil {
		return nil, 0, err
	}
	var total int64
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+physical(name)+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// grouping is a column to group rows by: a yes/no nobody filled in goes with
// the others that are off.
func grouping(c Column) string {
	if c.Type == Boolean {
		return "COALESCE(" + quote(c.Name) + ", 0)"
	}
	return quote(c.Name)
}

// aggregate is what fn (count, sum, avg, min or max) computes of a column.
func (t Table) aggregate(fn, column string) (string, error) {
	switch fn {
	case "count":
		return "COUNT(*)", nil
	case "sum", "avg", "min", "max":
		if _, ok := t.column(column); !ok {
			return "", fmt.Errorf("table %s has no column %q", t.Name, column)
		}
		return strings.ToUpper(fn) + "(" + quote(column) + ")", nil
	}
	return "", fmt.Errorf("unknown aggregate %q (count, sum, avg, min, max)", fn)
}

// Aggregate computes count, sum, avg, min or max of a column (count needs no
// column) over the rows matching where, optionally per value of groupBy.
func (s *Store) Aggregate(ctx context.Context, ws, name, fn, column, groupBy string, where []Filter) ([]map[string]any, error) {
	db, _, err := s.open(ws)
	if err != nil {
		return nil, err
	}
	t, err := getTable(ctx, db, name, false)
	if err != nil {
		return nil, err
	}
	expr, err := t.aggregate(fn, column)
	if err != nil {
		return nil, err
	}
	cond, args, err := t.where(where)
	if err != nil {
		return nil, err
	}
	q := `SELECT ` + expr + ` FROM ` + physical(name) + cond
	var gcol Column
	if groupBy != "" {
		var ok bool
		if gcol, ok = t.column(groupBy); !ok {
			return nil, fmt.Errorf("table %s has no column %q", name, groupBy)
		}
		g := grouping(gcol)
		q = `SELECT ` + g + `, ` + expr + ` FROM ` + physical(name) + cond + ` GROUP BY ` + g + ` ORDER BY ` + g + ` LIMIT 500`
	}
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var g, v any
		if groupBy != "" {
			err = rows.Scan(&g, &v)
		} else {
			err = rows.Scan(&v)
		}
		if err != nil {
			return nil, err
		}
		m := map[string]any{"value": decode(Number, v)}
		if groupBy != "" {
			m["group"] = decode(gcol.Type, g)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// AggregateSeries is Aggregate grouped twice: by groupBy (a chart's
// horizontal axis) and by seriesBy (one line or bar colour per value). It
// answers rows of {group, series, value}, ordered by group.
func (s *Store) AggregateSeries(ctx context.Context, ws, name, fn, column, groupBy, seriesBy string, where []Filter) ([]map[string]any, error) {
	db, _, err := s.open(ws)
	if err != nil {
		return nil, err
	}
	t, err := getTable(ctx, db, name, false)
	if err != nil {
		return nil, err
	}
	expr, err := t.aggregate(fn, column)
	if err != nil {
		return nil, err
	}
	gcol, ok := t.column(groupBy)
	if !ok {
		return nil, fmt.Errorf("table %s has no column %q", name, groupBy)
	}
	scol, ok := t.column(seriesBy)
	if !ok {
		return nil, fmt.Errorf("table %s has no column %q", name, seriesBy)
	}
	cond, args, err := t.where(where)
	if err != nil {
		return nil, err
	}
	g, sr := grouping(gcol), grouping(scol)
	rows, err := db.QueryContext(ctx, `SELECT `+g+`, `+sr+`, `+expr+` FROM `+physical(name)+cond+` GROUP BY `+g+`, `+sr+` ORDER BY `+g+`, `+sr+` LIMIT 2000`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var gv, sv, v any
		if err := rows.Scan(&gv, &sv, &v); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"group": decode(gcol.Type, gv), "series": decode(scol.Type, sv), "value": decode(Number, v)})
	}
	return out, rows.Err()
}

func byIDs(ctx context.Context, db queryer, t Table, ids []int64) ([]Row, error) {
	if len(ids) == 0 {
		return []Row{}, nil
	}
	args := make([]any, len(ids))
	q := make([]string, len(ids))
	for i, id := range ids {
		args[i], q[i] = id, "?"
	}
	rows, err := scanRows(ctx, db, t, `SELECT * FROM `+physical(t.Name)+` WHERE "id" IN (`+strings.Join(q, ",")+`)`, args)
	if err != nil {
		return nil, err
	}
	pos := map[int64]int{}
	for i, id := range ids {
		pos[id] = i
	}
	sort.Slice(rows, func(i, j int) bool { return pos[rows[i]["id"].(int64)] < pos[rows[j]["id"].(int64)] })
	return rows, nil
}

func selectRows(ctx context.Context, db queryer, t Table, q Query) ([]Row, error) {
	cond, args, err := t.matching(q)
	if err != nil {
		return nil, err
	}
	order := ` ORDER BY "id"`
	if len(q.Sort) > 0 {
		var parts []string
		for _, s := range q.Sort {
			if _, ok := t.column(s.Column); !ok {
				return nil, fmt.Errorf("table %s has no column %q", t.Name, s.Column)
			}
			dir := " ASC"
			if s.Desc {
				dir = " DESC"
			}
			parts = append(parts, quote(s.Column)+dir)
		}
		order = " ORDER BY " + strings.Join(parts, ", ") + `, "id"`
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > MaxRows {
		limit = MaxRows
	}
	offset := q.Offset
	if offset < 0 {
		offset = 0
	}
	return scanRows(ctx, db, t, `SELECT * FROM `+physical(t.Name)+cond+order+fmt.Sprintf(" LIMIT %d OFFSET %d", limit, offset), args)
}

func scanRows(ctx context.Context, db queryer, t Table, q string, args []any) ([]Row, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	types := make([]ColumnType, len(names))
	for i, n := range names {
		c, _ := t.column(n)
		types[i] = c.Type
	}
	out := []Row{}
	for rows.Next() {
		vals := make([]any, len(names))
		ptrs := make([]any, len(names))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		r := Row{}
		for i, n := range names {
			if n == "id" {
				switch x := vals[i].(type) {
				case int64:
					r[n] = x
				case float64:
					r[n] = int64(x)
				}
				continue
			}
			r[n] = decode(types[i], vals[i])
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// dateBound compares a date column with a bound, stored form at, written as
// given. A row whose date is a day with no time ("2026-12-01", kept as that
// day's midnight in UTC) is that day in every time zone, so it is compared
// with what the clock of the bound's own zone says: a sale of the 1st belongs
// to the month that begins at 2026-12-01T00:00:00-03:00, which is 3 hours
// later than the midnight it is kept as.
func dateBound(col, sym string, at, given any) (string, []any) {
	// Without the Z at the end the text sorts as time does, fractions of a
	// second too ("…00.4" comes after "…00").
	bare := func(s string) string { return strings.TrimSuffix(s, "Z") }
	text, _ := at.(string)
	cmp := "rtrim(" + col + ", 'Z') " + sym + " ?"
	var clock string
	switch x := given.(type) {
	case time.Time:
		clock = x.Format("2006-01-02T15:04:05.999999999")
	case string:
		if t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(x)); err == nil {
			clock = t.Format("2006-01-02T15:04:05.999999999")
		}
	}
	if clock == "" || clock == bare(text) {
		return cmp, []any{bare(text)}
	}
	return "CASE WHEN substr(" + col + ", 11) = 'T00:00:00Z' THEN " + cmp + " ELSE " + cmp + " END", []any{clock, bare(text)}
}

// Impossible reports whether conditions ask one column to be above a value
// and below a smaller one, which no row is.
func Impossible(fs []Filter) bool {
	low, high := map[string]float64{}, map[string]float64{}
	for _, f := range fs {
		v, ok := order(f.Value)
		if !ok {
			continue
		}
		switch f.Op {
		case "gt", "gte":
			if was, set := low[f.Column]; !set || v > was {
				low[f.Column] = v
			}
		case "lt", "lte":
			if was, set := high[f.Column]; !set || v < was {
				high[f.Column] = v
			}
		}
	}
	for c, l := range low {
		if h, both := high[c]; both && l > h {
			return true
		}
	}
	return false
}

// order is a number that grows as a date or a number does.
func order(v any) (float64, bool) {
	if t, ok := v.(time.Time); ok {
		return float64(t.UnixMilli()), true
	}
	s := strings.TrimSpace(fmt.Sprint(v))
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return float64(t.UnixMilli()), true
		}
	}
	n, err := strconv.ParseFloat(s, 64)
	return n, err == nil
}

func (t Table) where(fs []Filter) (string, []any, error) {
	if len(fs) == 0 {
		return "", nil, nil
	}
	var parts []string
	var args []any
	for _, f := range fs {
		c, ok := t.column(f.Column)
		if !ok {
			return "", nil, fmt.Errorf("table %s has no column %q", t.Name, f.Column)
		}
		col := quote(c.Name)
		enc := func(v any) (any, error) {
			if v == nil {
				return nil, nil
			}
			if c.Name == "id" {
				return encode(Column{Name: "id", Type: Number}, v)
			}
			if c.Type == Text {
				return fmt.Sprint(v), nil
			}
			return encode(c, v)
		}
		op := f.Op
		if op == "" {
			op = "eq"
		}
		switch op {
		case "eq", "ne", "gt", "gte", "lt", "lte":
			v, err := enc(f.Value)
			if err != nil {
				return "", nil, err
			}
			sym := map[string]string{"eq": "=", "ne": "<>", "gt": ">", "gte": ">=", "lt": "<", "lte": "<="}[op]
			if v == nil {
				if op == "eq" {
					parts = append(parts, col+" IS NULL")
					continue
				}
				if op == "ne" {
					parts = append(parts, col+" IS NOT NULL")
					continue
				}
			}
			switch {
			case c.Type == Boolean && (op == "eq" || op == "ne"):
				// What nobody turned on is off, as its switch shows.
				parts = append(parts, "COALESCE("+col+", 0) "+sym+" ?")
			case op == "ne":
				parts = append(parts, "("+col+" <> ? OR "+col+" IS NULL)")
			case c.Type == Date && op != "eq":
				cond, bounds := dateBound(col, sym, v, f.Value)
				parts, args = append(parts, cond), append(args, bounds...)
				continue
			default:
				parts = append(parts, col+" "+sym+" ?")
			}
			args = append(args, v)
		case "contains", "startsWith":
			s := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(fmt.Sprint(f.Value))
			if op == "contains" {
				s = "%" + s + "%"
			} else {
				s += "%"
			}
			parts = append(parts, col+` LIKE ? ESCAPE '\'`)
			args = append(args, s)
		case "in":
			list, ok := f.Value.([]any)
			if !ok {
				return "", nil, fmt.Errorf("filter %s in: value must be a list", c.Name)
			}
			if len(list) == 0 {
				parts = append(parts, "0")
				continue
			}
			q := make([]string, len(list))
			for i, x := range list {
				v, err := enc(x)
				if err != nil {
					return "", nil, err
				}
				q[i] = "?"
				args = append(args, v)
			}
			if c.Type == Boolean {
				col = "COALESCE(" + col + ", 0)"
			}
			parts = append(parts, col+" IN ("+strings.Join(q, ",")+")")
		case "empty":
			parts = append(parts, "("+col+" IS NULL OR "+col+" = '')")
		case "notEmpty":
			parts = append(parts, "("+col+" IS NOT NULL AND "+col+" <> '')")
		default:
			return "", nil, fmt.Errorf("unknown filter %q (eq, ne, gt, gte, lt, lte, contains, startsWith, in, empty, notEmpty)", op)
		}
	}
	return " WHERE " + strings.Join(parts, " AND "), args, nil
}

// DeleteWorkspace removes a workspace's file.
func (s *Store) DeleteWorkspace(ws string) error {
	s.mu.Lock()
	if db, ok := s.dbs[ws]; ok {
		db.Close()
		delete(s.dbs, ws)
	}
	s.mu.Unlock()
	p, err := s.Path(ws)
	if err != nil {
		return err
	}
	for _, suf := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(p + suf); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// Workspaces lists the workspaces that have a data file.
func (s *Store) Workspaces() ([]string, error) {
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if name, ok := strings.CutSuffix(e.Name(), ".db"); ok && !e.IsDir() {
			out = append(out, name)
		}
	}
	return out, nil
}

// Snapshot writes a consistent copy of a workspace's data file to dst
// (SQLite's VACUUM INTO: readers and writers keep going meanwhile).
func (s *Store) Snapshot(ctx context.Context, ws, dst string) error {
	db, mu, err := s.open(ws)
	if err != nil {
		return err
	}
	mu.Lock()
	defer mu.Unlock()
	_, err = db.ExecContext(ctx, "VACUUM INTO ?", dst)
	return err
}
