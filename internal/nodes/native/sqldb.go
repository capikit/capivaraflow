package native

import (
	"capivaraflow/internal/netguard"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/uptrace/bun/driver/pgdriver"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// External databases are the user's own (PostgreSQL, MySQL/MariaDB), reached
// through a connection. They have nothing to do with capivaraflow's database.

func sqlQueryNode(typ, product, brand, credType, placeholder string) nodes.Node {
	return define(nodes.Descriptor{
		Type: typ, DisplayName: product + ": run SQL", Category: "data", Layer: "data", Product: product, Brand: brand, Icon: "database",
		Risk: nodes.RiskWrite, Credentials: []string{credType},
		RiskBy:      &nodes.RiskBy{Param: "kind", Values: map[string]nodes.Risk{"read": nodes.RiskRead, "write": nodes.RiskWrite}},
		Description: "Runs SQL on your " + product + " database and returns the rows.",
		Params: []nodes.ParamSpec{
			{Name: "kind", Label: "The SQL", Type: nodes.TOptions, Default: "read", NoExpr: true, Options: []nodes.Option{
				{Value: "read", Label: "Only reads (SELECT)"}, {Value: "write", Label: "Changes data"}}},
			{Name: "sql", Label: "SQL", Type: nodes.TCode, Language: "sql", Required: true, NoExpr: true,
				Description: "Values go in parameters (" + placeholder + "), never pasted into the SQL."},
			{Name: "params", Label: "Parameters", Type: nodes.TCollection, Fields: []nodes.ParamSpec{
				{Name: "value", Label: "Value", Type: nodes.TString}},
				Description: "In order: the first is " + strings.SplitN(placeholder, ",", 2)[0] + "."},
			{Name: "timeout", Advanced: true, Label: "Timeout (seconds)", Type: nodes.TNumber, Default: 30, NoExpr: true},
		},
		AgentHints: `Runs once per input item. A query that returns rows outputs one item per row (at most 5000); other statements output {"affected": n}. Use parameters (` + placeholder + `) with expressions for values. Set kind "write" for INSERT/UPDATE/DELETE/DDL. For data that only capivaraflow uses, prefer the built-in tables (table.*). A database running in this workspace needs no connection: write container/NAME in its place (connection: container/db). A connection's host may also be the name of a container.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		_, cred, err := c.Credential()
		if err != nil {
			return nil, err
		}
		if cred == nil {
			return nil, fmt.Errorf("choose a %s connection, or a container of this workspace that runs one", product)
		}
		db, err := openSQL(credType, cred)
		dial := c.Dial
		if err != nil {
			return nil, err
		}
		defer db.Close()
		query := str(c.Raw("sql"))
		readOnly := str(c.Raw("kind")) != "write"
		timeout := time.Duration(intParam(c, "timeout", 30)) * time.Second
		out, err := perItem(c, 1, func(i int, _ domain.Item) ([]domain.Item, error) {
			list, err := collection(c, "params", i)
			if err != nil {
				return nil, err
			}
			args := make([]any, len(list))
			for k, p := range list {
				args[k] = p["value"]
			}
			ctx, cancel := context.WithTimeout(context.WithValue(c.Ctx(), sqlDialKey{}, dial), timeout)
			defer cancel()
			return runSQL(ctx, db, query, args, readOnly)
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}

// The step's own dialler (nodes.Context.Dial) travels in the query's
// context: both drivers dial through it, so a connection whose host is the
// name of an application of the workspace reaches that container.
type sqlDialKey struct{}

func sqlDial(ctx context.Context, addr string) (net.Conn, error) {
	if dial, ok := ctx.Value(sqlDialKey{}).(func(context.Context, string) (net.Conn, error)); ok && dial != nil {
		return dial(ctx, addr)
	}
	return netguard.DialTimeout(15*time.Second)(ctx, "tcp", addr)
}

const mysqlNet = "capivaraflow"

func init() { mysql.RegisterDialContext(mysqlNet, sqlDial) }

func openSQL(credType string, cred map[string]any) (*sql.DB, error) {
	host := strings.TrimSpace(str(cred["host"]))
	if host == "" {
		return nil, errors.New("the connection has no host")
	}
	port := strings.TrimSpace(str(cred["port"]))
	switch credType {
	case "postgres":
		if port == "" {
			port = "5432"
		}
		opts := []pgdriver.Option{
			pgdriver.WithAddr(net.JoinHostPort(host, port)), pgdriver.WithUser(str(cred["user"])),
			pgdriver.WithPassword(str(cred["password"])), pgdriver.WithDatabase(str(cred["database"])),
			pgdriver.WithApplicationName("capivaraflow"), pgdriver.WithTimeout(15 * time.Second),
			func(c *pgdriver.Config) {
				c.Dialer = func(ctx context.Context, _, addr string) (net.Conn, error) { return sqlDial(ctx, addr) }
			},
		}
		if b, _ := strconv.ParseBool(fmt.Sprint(cred["insecure"])); b {
			opts = append(opts, pgdriver.WithInsecure(true))
		}
		db := sql.OpenDB(pgdriver.NewConnector(opts...))
		db.SetMaxOpenConns(2)
		return db, nil
	case "mysql":
		if port == "" {
			port = "3306"
		}
		cfg := mysql.NewConfig()
		cfg.Net, cfg.Addr = mysqlNet, net.JoinHostPort(host, port)
		cfg.User, cfg.Passwd, cfg.DBName = str(cred["user"]), str(cred["password"]), str(cred["database"])
		cfg.ParseTime, cfg.Timeout = true, 15*time.Second
		if b, _ := strconv.ParseBool(fmt.Sprint(cred["tls"])); b {
			cfg.TLSConfig = "true"
		}
		db, err := sql.Open("mysql", cfg.FormatDSN())
		if err != nil {
			return nil, err
		}
		db.SetMaxOpenConns(2)
		return db, nil
	}
	return nil, fmt.Errorf("unknown database connection %q", credType)
}

const maxSQLRows = 5000

func runSQL(ctx context.Context, db *sql.DB, query string, args []any, readOnly bool) ([]domain.Item, error) {
	if readOnly {
		tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		return scanSQL(rows)
	}
	trimmed := strings.ToLower(strings.TrimSpace(query))
	if strings.HasPrefix(trimmed, "select") || strings.HasPrefix(trimmed, "with") || strings.Contains(trimmed, " returning ") {
		rows, err := db.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		return scanSQL(rows)
	}
	res, err := db.ExecContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	return []domain.Item{{"affected": n}}, nil
}

func scanSQL(rows *sql.Rows) ([]domain.Item, error) {
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := []domain.Item{}
	for rows.Next() {
		if len(out) >= maxSQLRows {
			return nil, fmt.Errorf("the query returned more than %d rows: add LIMIT or a WHERE condition", maxSQLRows)
		}
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		it := domain.Item{}
		for i, c := range cols {
			switch v := vals[i].(type) {
			case []byte:
				it[c] = string(v)
			case time.Time:
				it[c] = v.UTC().Format(time.RFC3339Nano)
			default:
				it[c] = v
			}
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func sqlNodes() []nodes.Node {
	return []nodes.Node{
		sqlQueryNode("postgres.query", "PostgreSQL", "postgresql", "postgres", "$1, $2…"),
		sqlQueryNode("mysql.query", "MySQL", "mysql", "mysql", "?, ?…"),
	}
}
