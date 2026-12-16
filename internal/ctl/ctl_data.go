package ctl

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
)

// --- data tables ----------------------------------------------------------------------

type tableInfo struct {
	Name    string `json:"name"`
	Columns []struct {
		Name string `json:"name"`
		Type string `json:"type"`
	} `json:"columns"`
	Rows int64 `json:"rows"`
}

func tablePath(name string) string { return "/tables/" + url.PathEscape(name) }

func tablesCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:     "tables",
		Aliases: []string{"table"},
		Short:   "List data tables; change columns, rows, import and export CSV, drop tables",
		Long: `Data tables keep the workspace's own data (apart from capivaraflow's database).
Create a table, or add columns, with a "table:" file and capi ctl apply
(see: capi ctl explain table).`,
		Example: `  capi ctl tables
  capi ctl tables rows ls quotes --where '[{"column":"coin","op":"eq","value":"USD"}]' --sort -id
  capi ctl tables rows insert quotes --set coin=USD --set price=5.42
  capi ctl tables import quotes quotes.csv --create
  capi ctl tables export quotes -o quotes.csv
  capi ctl tables alter quotes --rename price=bid --drop note`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return delegate(cmd, listCmd(), []string{"tables"}, map[string]string{"output": output})
		},
	}
	outputFlag(cmd, &output)
	cmd.AddCommand(tableGetCmd(), tableAlterCmd(), tableDropCmd(), tableRowsCmd(), tableImportCmd(), tableExportCmd())
	return cmd
}

func tableGetCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:     "get NAME",
		Short:   "Show a table's columns and row count",
		Example: `  capi ctl tables get quotes -o json`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			var t tableInfo
			if err := c.Do(cmd.Context(), "GET", c.ws(tablePath(args[0])), nil, &t); err != nil {
				return err
			}
			return render(output, t, func(tb *table) {
				tb.head("COLUMN", "TYPE")
				for _, col := range t.Columns {
					tb.row(col.Name, col.Type)
				}
			})
		},
	}
	outputFlag(cmd, &output)
	return cmd
}

func tableAlterCmd() *cobra.Command {
	var add, drop, rename []string
	cmd := &cobra.Command{
		Use:   "alter NAME",
		Short: "Add, rename or drop columns",
		Long: `Changes a table's columns. Types: text, number, boolean, date, json (see:
capi ctl explain table). Dropping a column deletes its values.`,
		Example: `  capi ctl tables alter quotes --add source:text --add when:date
  capi ctl tables alter quotes --rename price=bid --drop note`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ch := map[string]any{}
			var cols []map[string]string
			for _, a := range add {
				n, t, ok := strings.Cut(a, ":")
				if !ok {
					t = "text"
				}
				cols = append(cols, map[string]string{"name": n, "type": t})
			}
			if len(cols) > 0 {
				ch["add"] = cols
			}
			if len(drop) > 0 {
				ch["drop"] = drop
			}
			if len(rename) > 0 {
				m, err := keyValues(rename, true)
				if err != nil {
					return err
				}
				ch["rename"] = m
			}
			if len(ch) == 0 {
				return errors.New("nothing to change: use --add, --rename or --drop")
			}
			c, err := connect()
			if err != nil {
				return err
			}
			if err := c.Do(cmd.Context(), "PATCH", c.ws(tablePath(args[0])), ch, nil); err != nil {
				return err
			}
			fmt.Printf("Changed table %q.\n", args[0])
			return nil
		},
	}
	cmd.Flags().StringArrayVar(&add, "add", nil, "NAME[:TYPE] column to add (repeat)")
	cmd.Flags().StringArrayVar(&rename, "rename", nil, "OLD=NEW column to rename (repeat)")
	cmd.Flags().StringArrayVar(&drop, "drop", nil, "column to drop (repeat)")
	return cmd
}

func tableDropCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:     "rm NAME",
		Aliases: []string{"drop", "remove", "delete"},
		Short:   "Drop a table and all its rows",
		Example: `  capi ctl tables rm old_quotes --yes`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			if err := confirmDelete(yes, "table", args[0]); err != nil {
				return err
			}
			if err := c.Do(cmd.Context(), "DELETE", c.ws(tablePath(args[0])), nil, nil); err != nil {
				return err
			}
			fmt.Printf("Dropped table %q.\n", args[0])
			return nil
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "do not ask")
	return cmd
}

func tableRowsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "rows",
		Short: "List, insert, update and delete a table's rows",
		Long: `Values given with --set KEY=VALUE are read as JSON when they are valid JSON
(numbers, true/false, null, objects, lists, "quoted text"); anything else is
text. Quote to keep digits as text: --set code='"007"'.`,
		Example: `  capi ctl tables rows ls quotes --limit 10 --sort -id
  capi ctl tables rows insert quotes --set coin=USD --set price=5.42
  capi ctl tables rows insert quotes -f rows.json
  capi ctl tables rows update quotes 12 --set price=5.5
  capi ctl tables rows rm quotes 12 13`,
	}
	cmd.AddCommand(tableRowsListCmd(), tableRowsInsertCmd(), tableRowsUpdateCmd(), tableRowsDeleteCmd())
	return cmd
}

func tableRowsListCmd() *cobra.Command {
	var output, where, sortBy string
	var limit, offset int
	cmd := &cobra.Command{
		Use:     "ls TABLE",
		Aliases: []string{"list"},
		Short:   "List rows (filter with --where, order with --sort)",
		Example: `  capi ctl tables rows ls quotes --sort -id --limit 5
  capi ctl tables rows ls quotes --where '[{"column":"price","op":"gt","value":5}]' -o json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			q := url.Values{}
			q.Set("limit", strconv.Itoa(limit))
			if offset > 0 {
				q.Set("offset", strconv.Itoa(offset))
			}
			if sortBy != "" {
				q.Set("sort", sortBy)
			}
			if where != "" {
				q.Set("where", where)
			}
			var page struct {
				Rows  []map[string]any `json:"rows"`
				Total int64            `json:"total"`
			}
			if err := c.Do(cmd.Context(), "GET", c.ws(tablePath(args[0])+"/rows?"+q.Encode()), nil, &page); err != nil {
				return err
			}
			var t tableInfo
			if err := c.Do(cmd.Context(), "GET", c.ws(tablePath(args[0])), nil, &t); err != nil {
				return err
			}
			err = render(output, page.Rows, func(tb *table) {
				head := []string{"ID"}
				for _, col := range t.Columns {
					head = append(head, strings.ToUpper(col.Name))
				}
				tb.head(head...)
				for _, r := range page.Rows {
					row := []string{fmt.Sprint(r["id"])}
					for _, col := range t.Columns {
						row = append(row, cellText(r[col.Name]))
					}
					tb.row(row...)
				}
			})
			if err == nil && (output == "table" || output == "") && int64(len(page.Rows)) < page.Total {
				fmt.Fprintf(os.Stderr, "%d of %d rows (see --limit and --offset)\n", len(page.Rows), page.Total)
			}
			return err
		},
	}
	outputFlag(cmd, &output)
	cmd.Flags().StringVar(&where, "where", "", `filters as JSON: [{"column":"c","op":"eq|ne|gt|gte|lt|lte|contains|in","value":...}]`)
	cmd.Flags().StringVar(&sortBy, "sort", "", "columns to order by, -col for descending (comma-separated)")
	cmd.Flags().IntVar(&limit, "limit", 100, "most rows")
	cmd.Flags().IntVar(&offset, "offset", 0, "rows to skip")
	return cmd
}

func cellText(v any) string {
	switch x := v.(type) {
	case nil:
		return "-"
	case map[string]any, []any:
		b, _ := json.Marshal(x)
		return string(b)
	}
	return fmt.Sprint(v)
}

func tableRowsInsertCmd() *cobra.Command {
	var sets []string
	var data, file string
	cmd := &cobra.Command{
		Use:   "insert TABLE",
		Short: "Insert a row (--set) or rows (a JSON/YAML object or list, --data or -f)",
		Example: `  capi ctl tables rows insert quotes --set coin=USD --set price=5.42
  echo '[{"coin":"EUR","price":6.1},{"coin":"GBP","price":7}]' | capi ctl tables rows insert quotes -f -`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			body, err := readDoc(data, file)
			if err != nil {
				return err
			}
			if len(sets) > 0 {
				if body != nil {
					return errors.New("use --set or --data/--file, not both")
				}
				if body, err = keyValues(sets, false); err != nil {
					return err
				}
			}
			if body == nil {
				return errors.New("give the row with --set KEY=VALUE, --data or -f FILE")
			}
			c, err := connect()
			if err != nil {
				return err
			}
			var rows []map[string]any
			if err := c.Do(cmd.Context(), "POST", c.ws(tablePath(args[0])+"/rows"), body, &rows); err != nil {
				return err
			}
			ids := make([]string, len(rows))
			for i, r := range rows {
				ids[i] = fmt.Sprint(r["id"])
			}
			fmt.Printf("Inserted %d row(s) into %q: id %s\n", len(rows), args[0], strings.Join(ids, ", "))
			return nil
		},
	}
	cmd.Flags().StringArrayVar(&sets, "set", nil, "COLUMN=VALUE (repeat)")
	cmd.Flags().StringVar(&data, "data", "", "a row (object) or rows (list) as JSON or YAML")
	cmd.Flags().StringVarP(&file, "file", "f", "", "file with the row(s) as JSON or YAML; - for standard input")
	return cmd
}

func tableRowsUpdateCmd() *cobra.Command {
	var sets []string
	var data, file string
	cmd := &cobra.Command{
		Use:     "update TABLE ID",
		Short:   "Change columns of a row",
		Example: `  capi ctl tables rows update quotes 12 --set price=5.5 --set note=null`,
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			body, err := readDoc(data, file)
			if err != nil {
				return err
			}
			if len(sets) > 0 {
				if body != nil {
					return errors.New("use --set or --data/--file, not both")
				}
				if body, err = keyValues(sets, false); err != nil {
					return err
				}
			}
			if body == nil {
				return errors.New("give the changes with --set COLUMN=VALUE, --data or -f FILE")
			}
			c, err := connect()
			if err != nil {
				return err
			}
			if err := c.Do(cmd.Context(), "PATCH", c.ws(tablePath(args[0])+"/rows/"+url.PathEscape(args[1])), body, nil); err != nil {
				return err
			}
			fmt.Printf("Updated row %s of %q.\n", args[1], args[0])
			return nil
		},
	}
	cmd.Flags().StringArrayVar(&sets, "set", nil, "COLUMN=VALUE (repeat)")
	cmd.Flags().StringVar(&data, "data", "", "the changes as a JSON or YAML object")
	cmd.Flags().StringVarP(&file, "file", "f", "", "file with the changes; - for standard input")
	return cmd
}

func tableRowsDeleteCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "rm TABLE ID...",
		Aliases: []string{"delete", "remove"},
		Short:   "Delete rows by id",
		Example: `  capi ctl tables rows rm quotes 12 13`,
		Args:    cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			for _, id := range args[1:] {
				if err := c.Do(cmd.Context(), "DELETE", c.ws(tablePath(args[0])+"/rows/"+url.PathEscape(id)), nil, nil); err != nil {
					return fmt.Errorf("row %s: %w", id, err)
				}
			}
			fmt.Printf("Deleted %d row(s) from %q.\n", len(args)-1, args[0])
			return nil
		},
	}
}

func tableImportCmd() *cobra.Command {
	var create bool
	cmd := &cobra.Command{
		Use:   "import TABLE FILE.csv",
		Short: "Add the rows of a CSV file (first line: column names)",
		Long: `Adds every line of a CSV file as a row. The first line names the columns;
columns the table lacks are added as text. With --create a missing table is
made. FILE "-" reads standard input. Up to 20 MiB.`,
		Example: `  capi ctl tables import quotes quotes.csv --create
  cat export.csv | capi ctl tables import quotes -`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			var in io.Reader = os.Stdin
			if args[1] != "-" {
				f, err := os.Open(args[1])
				if err != nil {
					return err
				}
				defer f.Close()
				in = f
			}
			c, err := connect()
			if err != nil {
				return err
			}
			path := c.ws(tablePath(args[0]) + "/import")
			if create {
				path += "?create=1"
			}
			resp, err := c.Stream(cmd.Context(), "POST", path, in, "text/csv")
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			var out struct {
				Imported int `json:"imported"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
				return fmt.Errorf("unexpected answer from the server: %w", err)
			}
			fmt.Printf("Imported %d row(s) into %q.\n", out.Imported, args[0])
			return nil
		},
	}
	cmd.Flags().BoolVar(&create, "create", false, "create the table when it does not exist")
	return cmd
}

func tableExportCmd() *cobra.Command {
	var out string
	cmd := &cobra.Command{
		Use:     "export TABLE",
		Short:   "Write every row as CSV (up to 100 000)",
		Example: `  capi ctl tables export quotes -o quotes.csv`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			resp, err := c.Stream(cmd.Context(), "GET", c.ws(tablePath(args[0])+"/export.csv"), nil, "")
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			if out == "" || out == "-" {
				_, err = io.Copy(os.Stdout, resp.Body)
				return err
			}
			f, err := os.Create(out)
			if err != nil {
				return err
			}
			if _, err := io.Copy(f, resp.Body); err != nil {
				f.Close()
				return err
			}
			if err := f.Close(); err != nil {
				return err
			}
			fmt.Fprintf(os.Stderr, "Wrote %s\n", out)
			return nil
		},
	}
	cmd.Flags().StringVarP(&out, "output", "o", "", "file to write (default: standard output)")
	return cmd
}

// --- low-code apps ----------------------------------------------------------------------

func lowCodeAppsCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:     "apps",
		Aliases: []string{"app"},
		Short:   "List low-code apps; print one as YAML, change who can open it or delete it",
		Long: `Apps are pages of blocks bound to the workspace's tables and workflows,
served at /apps/ID (a route gives one a public address). Create or change one with an "app:" file and
capi ctl apply (see: capi ctl explain app). Infrastructure applications
(containers) are under capi infra apps.`,
		Example: `  capi ctl apps
  capi ctl apps get prices > prices.yaml
  capi ctl apply -f prices.yaml
  capi ctl apps rm prices --yes`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return delegate(cmd, listCmd(), []string{"apps"}, map[string]string{"output": output})
		},
	}
	outputFlag(cmd, &output)
	var yes bool
	rm := &cobra.Command{
		Use:     "rm SLUG",
		Aliases: []string{"remove", "delete"},
		Short:   "Delete an app (its tables and workflows stay)",
		Example: `  capi ctl apps rm prices --yes`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			if err := confirmDelete(yes, "app", args[0]); err != nil {
				return err
			}
			if err := c.Do(cmd.Context(), "DELETE", c.ws("/apps/"+url.PathEscape(args[0])), nil, nil); err != nil {
				return err
			}
			fmt.Printf("Deleted app %q.\n", args[0])
			return nil
		},
	}
	rm.Flags().BoolVar(&yes, "yes", false, "do not ask")
	access := &cobra.Command{
		Use:   "access SLUG internal|restricted|public",
		Short: "Change who can open an app",
		Long: `internal: members of the workspace, signed in. restricted: whoever holds a
personal link (capi ctl apps links). public: anyone with the address.`,
		Example: `  capi ctl apps access prices public`,
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			path := c.ws("/apps/" + url.PathEscape(args[0]))
			var a map[string]any
			if err := c.Do(cmd.Context(), "GET", path, nil, &a); err != nil {
				return err
			}
			a["access"] = args[1]
			if err := c.Do(cmd.Context(), "PUT", path, a, nil); err != nil {
				return err
			}
			fmt.Printf("App %q is now %s.\n", args[0], args[1])
			return nil
		},
	}
	cmd.AddCommand(appLinksCmd(), access)
	cmd.AddCommand(&cobra.Command{
		Use:     "get SLUG",
		Short:   "Print an app as a YAML file (the format apply takes)",
		Example: `  capi ctl apps get prices > prices.yaml`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return delegate(cmd, exportCmd(), args, map[string]string{"app": "true"})
		},
	}, rm)
	return cmd
}
