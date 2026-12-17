package ctl

// The infrastructure resources of a workspace from the terminal:
// applications, routes and jobs (and image definitions), with the same
// REST calls the Infrastructure page makes, plus apply and export of their
// YAML files. Nothing here changes state except through /api/v1.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/manifest"
)

// labelJob marks a job's containers (jobs.LabelJob, not imported so the
// client does not pull in the job runner).
const labelJob = "io.capivaraflow.job"

// infraKinds are the kinds of file /infra/apply takes.
var infraKinds = []string{"application", "route", "job", "image"}

// resourceCommands are the subcommands of `capi infra` for applications,
// routes, jobs, apply and export.
func resourceCommands() []*cobra.Command {
	return eventCommands([]*cobra.Command{appsCmd(), routesCmd(), jobsCmd(), infraApplyCmd(""), infraExportCmd()})
}

// --- apply and export -------------------------------------------------------

// splitDocs cuts a YAML stream at its "---" lines, dropping empty documents,
// so one file can hold several resources (as `infra export` writes them).
func splitDocs(data []byte) [][]byte {
	var docs [][]byte
	var cur []string
	flush := func() {
		doc := strings.Join(cur, "\n")
		if strings.TrimSpace(doc) != "" {
			docs = append(docs, []byte(strings.TrimRight(doc, "\n")+"\n"))
		}
		cur = nil
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimRight(line, " \t\r") == "---" {
			flush()
			continue
		}
		cur = append(cur, line)
	}
	flush()
	return docs
}

// infraApplyCmd applies infrastructure files; only names the one kind a
// noun's `apply` takes ("" takes every infrastructure kind).
func infraApplyCmd(only string) *cobra.Command {
	var files []string
	var dryRun bool
	var projectName string
	what := "applications, routes, jobs and image definitions"
	example := `  capi infra apply -f web.yaml
  capi infra apply -f web.yaml -f web-route.yaml --dry-run
  capi infra export > all.yaml && capi infra apply -f all.yaml
  cat job.yaml | capi infra apply -f -`
	if only != "" {
		what = only + "s"
		example = fmt.Sprintf("  capi infra %s apply -f %s.yaml", nounOf(only), only)
	}
	cmd := &cobra.Command{
		Use:   "apply -f FILE",
		Short: "Create or update " + what + " from YAML files",
		Long: `Creates the resource named in each file, or updates it in place when it
exists (by name). Applying the same file again changes nothing. A file may
hold several resources separated by "---" lines, as "capi infra export"
writes them. A file's project: puts the resource in that project; --project
does the same for the files that name none. The formats: capi explain application`,
		Example: example,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if len(files) == 0 {
				return errors.New("name a file with -f (or -f - for standard input)")
			}
			c, err := connect()
			if err != nil {
				return err
			}
			bad := 0
			for _, f := range files {
				data, err := readInput(f)
				if err != nil {
					return err
				}
				for _, doc := range splitDocs(data) {
					kind, err := manifest.Kind(doc)
					switch {
					case err != nil:
					case only != "" && kind != only:
						err = fmt.Errorf("not a %s file (it starts with %s:); use capi infra apply -f", only, kind)
					case !isInfraKind(kind):
						err = fmt.Errorf("%s files are not infrastructure; use capi apply -f", kind)
					}
					if err != nil {
						fmt.Fprintf(os.Stderr, "%s: error: %v\n", f, err)
						bad++
						continue
					}
					if projectName != "" && manifest.FileProject(doc) == "" {
						doc = manifest.WithProject(doc, projectName)
					}
					msg, err := applyResource(cmd.Context(), c, kind, doc, dryRun)
					if err != nil {
						fmt.Fprintf(os.Stderr, "%s: error: %v\n", f, err)
						bad++
						continue
					}
					fmt.Printf("%s: %s\n", f, msg)
				}
			}
			if bad > 0 {
				return fmt.Errorf("%d resource(s) not applied", bad)
			}
			return nil
		},
	}
	cmd.Flags().StringSliceVarP(&files, "file", "f", nil, "YAML file (repeat for several; - for standard input)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "only check the files; change nothing")
	cmd.Flags().StringVar(&projectName, "project", "", "put the resources of files that name no project in this one (by name)")
	return cmd
}

func isInfraKind(kind string) bool {
	for _, k := range infraKinds {
		if k == kind {
			return true
		}
	}
	return false
}

// nounOf is the CLI noun of a kind.
func nounOf(kind string) string {
	if kind == "application" {
		return "apps"
	}
	return kind + "s"
}

// kindOf accepts a kind or a CLI noun (apps, routes, ...).
func kindOf(s string) (string, error) {
	switch strings.TrimSuffix(strings.ToLower(s), "s") {
	case "application", "app", "service":
		return "application", nil
	case "route":
		return "route", nil
	case "job":
		return "job", nil
	case "image":
		return "image", nil
	}
	return "", fmt.Errorf("unknown kind %q: use application, route, job or image", s)
}

// names lists the names of a kind's resources in the workspace.
func (c *Client) names(ctx context.Context, kind string) ([]string, error) {
	path := map[string]string{"application": "/services", "route": "/routes", "job": "/jobs", "image": "/image-builds"}[kind]
	var list []struct {
		Name string `json:"name"`
	}
	if err := c.Do(ctx, "GET", c.ws(path), nil, &list); err != nil {
		return nil, err
	}
	out := make([]string, len(list))
	for i, x := range list {
		out[i] = x.Name
	}
	return out, nil
}

func infraExportCmd() *cobra.Command {
	var out, kind string
	cmd := &cobra.Command{
		Use:   "export [--kind KIND] [NAME]",
		Short: "Print applications, routes, jobs and image definitions as YAML",
		Long: `Prints a resource as its YAML file, the format "capi infra apply" takes.
Without NAME it prints every resource of --kind (or of every kind), separated
by "---" lines, so a workspace's infrastructure can be kept in git and applied
again elsewhere. Kinds: application, route, job, image.`,
		Example: `  capi infra export --kind application web
  capi infra export --kind job -o jobs.yaml
  capi infra export > infra.yaml`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			kinds := infraKinds
			if kind != "" {
				k, err := kindOf(kind)
				if err != nil {
					return err
				}
				kinds = []string{k}
			}
			if len(args) == 1 && len(kinds) != 1 {
				return errors.New("name the kind with --kind (application, route, job or image)")
			}
			c, err := connect()
			if err != nil {
				return err
			}
			var docs []string
			for _, k := range kinds {
				names := args
				if len(names) == 0 {
					if names, err = c.names(cmd.Context(), k); err != nil {
						return err
					}
				}
				for _, n := range names {
					data, err := exportInfra(cmd.Context(), c, k, n)
					if err != nil {
						return fmt.Errorf("%s %s: %w", k, n, err)
					}
					docs = append(docs, string(data))
				}
			}
			data := []byte(strings.Join(docs, "---\n"))
			if out == "" || out == "-" {
				_, err = os.Stdout.Write(data)
				return err
			}
			if err := os.WriteFile(out, data, 0o644); err != nil {
				return err
			}
			fmt.Fprintf(os.Stderr, "Wrote %s (%d resource(s))\n", out, len(docs))
			return nil
		},
	}
	cmd.Flags().StringVar(&kind, "kind", "", "application, route, job or image (default: every kind)")
	cmd.Flags().StringVarP(&out, "output", "o", "", "file to write (default: standard output)")
	return cmd
}

// getCmd prints one resource as its file (the export), or with -o json the
// record the API returns, for the `get` commands.
func getCmd(kind, short string, view func(context.Context, *Client, string) (any, error)) *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "get NAME",
		Short: short,
		Long: `Prints the ` + kind + ` as its YAML file (the format apply takes), or with
-o json the full record the API returns, with its live state.`,
		Example: fmt.Sprintf("  capi infra %s get NAME > NAME.yaml\n  capi infra %s get NAME -o json", nounOf(kind), nounOf(kind)),
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			if output == "json" {
				v, err := view(cmd.Context(), c, args[0])
				if err != nil {
					return err
				}
				return render("json", v, nil)
			}
			if output != "yaml" && output != "" {
				return fmt.Errorf("unknown output %q: use yaml or json", output)
			}
			data, err := exportInfra(cmd.Context(), c, kind, args[0])
			if err != nil {
				return err
			}
			_, err = os.Stdout.Write(data)
			return err
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "yaml", "yaml (the file) or json (the API record)")
	return cmd
}

// removeCmd removes a resource with DELETE path/NAME.
func removeCmd(kind, path, short string) *cobra.Command {
	return &cobra.Command{
		Use:     "rm NAME",
		Aliases: []string{"remove", "delete"},
		Short:   short,
		Example: fmt.Sprintf("  capi infra %s rm NAME", nounOf(kind)),
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			if err := c.Do(cmd.Context(), "DELETE", c.ws(path+"/"+url.PathEscape(args[0])), nil, nil); err != nil {
				return err
			}
			fmt.Println(kind, args[0], "removed")
			return nil
		},
	}
}

// --- applications ------------------------------------------------------------

type serviceView struct {
	domain.Service
	Status domain.ServiceStatus `json:"status"`
}

func (c *Client) service(ctx context.Context, name string) (serviceView, error) {
	var s serviceView
	err := c.Do(ctx, "GET", c.ws("/services/"+url.PathEscape(name)), nil, &s)
	return s, err
}

func readiness(s serviceView) string {
	if s.Stopped {
		return "stopped"
	}
	r := fmt.Sprintf("%d/%d", s.Status.Ready, s.Status.Desired)
	if s.Status.Updating {
		r += " updating"
	}
	return r
}

func appsCmd() *cobra.Command {
	var output, projectName string
	cmd := &cobra.Command{
		Use:     "apps",
		Aliases: []string{"app", "applications", "application"},
		Short:   "List applications (kept running); inspect, scale, restart and remove them",
		Long: `Applications are images capivaraflow keeps running: N copies, restarted when they
fail, replaced one by one when they change, on stable ports. In YAML files
they are "application:" (see: capi explain application). An application can
belong to a project; its name stays unique in the workspace.`,
		Example: `  capi infra apps
  capi infra apps --project "Web shop"
  capi infra apps move web --project "Web shop"
  capi infra apps status web --wait
  capi infra apps scale web 3
  capi infra apps top
  capi infra apps logs web --tail 50
  capi infra apps show web > web.yaml`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			var list []serviceView
			if err := c.Do(cmd.Context(), "GET", c.ws("/services"+projectQuery(projectName)), nil, &list); err != nil {
				return err
			}
			projectOf, err := c.projectNamer(cmd.Context())
			if err != nil {
				return err
			}
			return render(output, list, func(t *table) {
				t.head("NAME", "PROJECT", "IMAGE", "READY", "RESTARTS", "PORTS", "UPDATED")
				for _, s := range list {
					ports := make([]string, 0, len(s.Ports))
					for _, p := range s.Ports {
						ports = append(ports, fmt.Sprintf("%d->%d", p.Port, p.Target))
					}
					t.row(s.Name, projectOf(s.ProjectID), s.Image, readiness(s), fmt.Sprint(s.Status.Restarts), dash(strings.Join(ports, ",")), ago(s.UpdatedAt))
				}
			})
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "table", "table, json or yaml")
	projectFlag(cmd, &projectName, "applications")
	cmd.AddCommand(appShellCmd(), infraMoveCmd("application", "/services"))
	cmd.AddCommand(
		getCmd("application", "Print an application as YAML (or JSON with its state)", func(ctx context.Context, c *Client, n string) (any, error) {
			return c.service(ctx, n)
		}),
		infraApplyCmd("application"),
		removeCmd("application", "/services", "Remove an application and its containers"),
		appStatusCmd(),
		appLogsCmd(),
		appActionCmd("restart", "Replace every copy of an application, one at a time", "restarting"),
		appActionCmd("stop", "Stop an application (its containers go; the definition stays)", "stopping"),
		appActionCmd("start", "Start a stopped application", "starting"),
		appScaleCmd(),
		appHistoryCmd(),
		appRollbackCmd(),
		topCmd(true),
	)
	return cmd
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// waitReady polls an application until every copy it wants runs the
// latest definition and is ready (none when it is stopped).
func waitReady(ctx context.Context, c *Client, name string, timeout time.Duration) (serviceView, error) {
	deadline := time.Now().Add(timeout)
	started := 0
	for {
		s, err := c.service(ctx, name)
		if err != nil {
			return s, err
		}
		if started == 0 {
			started = s.Revision
		}
		if msg := rolloutProblem(s, started); msg != "" { // infra_revisions.go
			return s, fmt.Errorf("%s: %s", name, msg)
		}
		running := 0
		for _, r := range s.Status.Replicas {
			if r.State == "running" {
				running++
			}
		}
		if !s.Status.Updating && s.Status.Ready >= s.Status.Desired && (s.Status.Desired > 0 || running == 0) {
			return s, nil
		}
		if time.Now().After(deadline) {
			msg := fmt.Sprintf("%s is not ready after %s: %s", name, timeout, readiness(s))
			if s.Status.LastError != "" {
				msg += " (" + s.Status.LastError + ")"
			}
			return s, errors.New(msg)
		}
		select {
		case <-ctx.Done():
			return s, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func printStatus(s serviceView) {
	fmt.Printf("%s: %s, image %s, restarts %d\n", s.Name, readiness(s), s.Image, s.Status.Restarts)
	if ro := s.Status.Rollout; ro != nil {
		fmt.Printf("revision %d: %s", ro.Revision, ro.State)
		if ro.Reason != "" {
			fmt.Printf(" (%s)", ro.Reason)
		}
		fmt.Println()
	}
	if s.Status.LastError != "" {
		fmt.Println("error:", s.Status.LastError)
	}
	if len(s.Status.Replicas) > 0 {
		fmt.Println()
		t := newTable()
		t.head("CONTAINER", "STATE", "READY", "CURRENT", "STARTED")
		for _, r := range s.Status.Replicas {
			started := time.Time{}
			if r.StartedAt != nil {
				started = *r.StartedAt
			}
			t.row(r.Name, r.State, yesNo(r.Ready), yesNo(r.Current), ago(started))
		}
		t.flush()
	}
	if len(s.Status.Endpoints) > 0 {
		fmt.Println()
		t := newTable()
		t.head("ADDRESS", "TO PORT", "ERROR")
		for _, e := range s.Status.Endpoints {
			t.row(dash(e.Address), fmt.Sprint(e.Target), dash(e.Error))
		}
		t.flush()
	}
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func appStatusCmd() *cobra.Command {
	var output string
	var wait bool
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "status NAME",
		Short: "Show an application's copies, ports and last error; --wait until it is ready",
		Long: `Shows how many copies of the application are ready, each container, the
addresses its ports listen on and the last error. With --wait it waits until
every copy runs the latest definition and passes its health check, and fails
after --timeout (useful after apply in CI).`,
		Example: `  capi infra apps status web
  capi infra apply -f web.yaml && capi infra apps status web --wait --timeout 5m`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			var s serviceView
			if wait {
				s, err = waitReady(cmd.Context(), c, args[0], timeout)
				if err != nil && s.Name == "" {
					return err
				}
			} else if s, err = c.service(cmd.Context(), args[0]); err != nil {
				return err
			}
			if output != "table" {
				if rerr := render(output, s, nil); rerr != nil {
					return rerr
				}
			} else {
				printStatus(s)
			}
			return err
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "table", "table, json or yaml")
	cmd.Flags().BoolVar(&wait, "wait", false, "wait until every copy is ready")
	cmd.Flags().DurationVar(&timeout, "timeout", 2*time.Minute, "how long --wait waits")
	return cmd
}

func appLogsCmd() *cobra.Command {
	var tail int
	cmd := &cobra.Command{
		Use:   "logs NAME",
		Short: "Show what every copy of an application wrote, oldest first",
		Long: `Shows the output of every container of the application, merged by time,
each line prefixed with its container's name. Standard error goes to
standard error.`,
		Example: `  capi infra apps logs web
  capi infra apps logs web --tail 50 2>&1 | grep -i error`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			return c.printLogs(cmd.Context(), fmt.Sprintf("/services/%s/logs?tail=%d", url.PathEscape(args[0]), tail))
		},
	}
	cmd.Flags().IntVar(&tail, "tail", 300, "how many of the last lines (at most 5000)")
	return cmd
}

// printLogs prints the log lines a /logs endpoint returns.
func (c *Client) printLogs(ctx context.Context, path string) error {
	var lines []struct {
		Stream string `json:"stream"`
		Text   string `json:"text"`
	}
	if err := c.Do(ctx, "GET", c.ws(path), nil, &lines); err != nil {
		return err
	}
	for _, l := range lines {
		out := os.Stdout
		if l.Stream == "stderr" {
			out = os.Stderr
		}
		fmt.Fprintln(out, l.Text)
	}
	return nil
}

func appActionCmd(action, short, doing string) *cobra.Command {
	var wait bool
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:     action + " NAME",
		Short:   short,
		Example: fmt.Sprintf("  capi infra apps %s web\n  capi infra apps %s web --wait", action, action),
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			if err := c.Do(cmd.Context(), "POST", c.ws("/services/"+url.PathEscape(args[0])+"/"+action), nil, nil); err != nil {
				return err
			}
			if !wait {
				fmt.Println(args[0], doing)
				return nil
			}
			s, err := waitReady(cmd.Context(), c, args[0], timeout)
			if err != nil {
				return err
			}
			fmt.Printf("%s: %s\n", args[0], readiness(s))
			return nil
		},
	}
	cmd.Flags().BoolVar(&wait, "wait", false, "wait until the application is ready (or gone, for stop)")
	cmd.Flags().DurationVar(&timeout, "timeout", 2*time.Minute, "how long --wait waits")
	return cmd
}

// putChanged reads a record as JSON, lets change edit it and sends it back
// with PUT. Working on the raw JSON keeps every field the server knows, even
// ones this client does not.
func (c *Client) putChanged(ctx context.Context, path string, rec map[string]any, change func(map[string]any)) error {
	for _, k := range []string{"status", "running", "nextRun", "lastRun"} {
		delete(rec, k) // live state, not part of the definition
	}
	change(rec)
	return c.Do(ctx, "PUT", c.ws(path), rec, nil)
}

func appScaleCmd() *cobra.Command {
	var wait bool
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "scale NAME COPIES",
		Short: "Set how many copies of an application run",
		Long: `Sets the number of copies (replicas) of the application; capivaraflow starts or
stops containers to match. The YAML file's "replicas:" is the same setting.`,
		Example: `  capi infra apps scale web 3
  capi infra apps scale web 1 --wait`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			n, err := strconv.Atoi(args[1])
			if err != nil || n < 0 {
				return fmt.Errorf("COPIES must be a number, 0 or more; got %q", args[1])
			}
			c, err := connect()
			if err != nil {
				return err
			}
			path := "/services/" + url.PathEscape(args[0])
			var rec map[string]any
			if err := c.Do(cmd.Context(), "GET", c.ws(path), nil, &rec); err != nil {
				return err
			}
			if err := c.putChanged(cmd.Context(), path, rec, func(m map[string]any) { m["replicas"] = n }); err != nil {
				return err
			}
			if !wait {
				fmt.Printf("%s scaled to %d\n", args[0], n)
				return nil
			}
			s, err := waitReady(cmd.Context(), c, args[0], timeout)
			if err != nil {
				return err
			}
			fmt.Printf("%s: %s\n", args[0], readiness(s))
			return nil
		},
	}
	cmd.Flags().BoolVar(&wait, "wait", false, "wait until the copies are ready")
	cmd.Flags().DurationVar(&timeout, "timeout", 2*time.Minute, "how long --wait waits")
	return cmd
}

// --- routes ------------------------------------------------------------------

func (c *Client) route(ctx context.Context, name string) (domain.Route, error) {
	var r domain.Route
	err := c.Do(ctx, "GET", c.ws("/routes/"+url.PathEscape(name)), nil, &r)
	return r, err
}

func routesCmd() *cobra.Command {
	var output, projectName string
	var all bool
	cmd := &cobra.Command{
		Use:     "routes",
		Aliases: []string{"route"},
		Short:   "List routes (a domain or path to an application or app); inspect, check and remove them",
		Long: `Routes send requests for a domain and path prefix to an application's port,
or to an app. In YAML files they are "route:" (see: capi explain route).`,
		Example: `  capi infra routes
  capi infra routes --project "Web shop"
  capi infra routes move shop --project "Web shop"
  capi infra routes -A                  # every workspace and capivaraflow's own (administrators)
  capi infra routes check shop /health
  capi infra routes show shop > shop-route.yaml`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			var list []domain.RouteView
			path := c.ws("/routes" + projectQuery(projectName))
			if all {
				path = "/routes"
			}
			if err := c.Do(cmd.Context(), "GET", path, nil, &list); err != nil {
				return err
			}
			projectOf := func(string) string { return "-" }
			if !all {
				if projectOf, err = c.projectNamer(cmd.Context()); err != nil {
					return err
				}
			}
			return render(output, list, func(t *table) {
				if all {
					t.head("WORKSPACE", "NAME", "ADDRESS", "TO", "HTTPS", "UPDATED")
				} else {
					t.head("NAME", "PROJECT", "ADDRESS", "TO", "HTTPS", "UPDATED")
				}
				for _, r := range list {
					to := fmt.Sprintf("application %s:%d", r.Service, r.Port)
					if r.App != "" {
						to = "app " + r.App
					}
					if r.Panel {
						to = "capivaraflow's panel"
					}
					host := r.Host
					if host == "" {
						host = "*"
					}
					if all {
						t.row(r.Workspace, r.Name, host+r.Path, to, httpsState(r.TLSStatus), ago(r.UpdatedAt))
						continue
					}
					t.row(r.Name, projectOf(r.ProjectID), host+r.Path, to, httpsState(r.TLSStatus), ago(r.UpdatedAt))
				}
			})
		},
	}
	cmd.Flags().BoolVarP(&all, "all-workspaces", "A", false, "routes of every workspace, the system one included (instance administrators)")
	cmd.Flags().StringVarP(&output, "output", "o", "table", "table, json or yaml")
	projectFlag(cmd, &projectName, "routes")
	cmd.AddCommand(
		getCmd("route", "Print a route as YAML (or JSON)", func(ctx context.Context, c *Client, n string) (any, error) {
			return c.route(ctx, n)
		}),
		infraApplyCmd("route"),
		removeCmd("route", "/routes", "Remove a route"),
		routeCheckCmd(),
		infraMoveCmd("route", "/routes"),
	)
	return cmd
}

func routeCheckCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "check NAME [PATH]",
		Short: "Send a test request through a route, as a visitor would, and show the answer",
		Long: `Sends a GET for PATH (below the route's prefix; default "/") through the
server's router, with the route's domain, and prints the status and the start
of the body. It exits with an error when the answer is 400 or more.`,
		Example: `  capi infra routes check shop
  capi infra routes check shop /health`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			path := "/"
			if len(args) == 2 {
				path = args[1]
			}
			var res struct {
				URL    string `json:"url"`
				Status int    `json:"status"`
				Body   string `json:"body"`
				Note   string `json:"note"`
			}
			if err := c.Do(cmd.Context(), "GET", c.ws("/routes/"+url.PathEscape(args[0])+"/check?path="+url.QueryEscape(path)), nil, &res); err != nil {
				return err
			}
			fmt.Printf("GET %s -> %d\n", res.URL, res.Status)
			if res.Note != "" {
				fmt.Println(res.Note)
			}
			if res.Body != "" {
				fmt.Println()
				fmt.Println(strings.TrimRight(res.Body, "\n"))
			}
			if res.Status >= 400 {
				return fmt.Errorf("the route answered %d", res.Status)
			}
			return nil
		},
	}
	return cmd
}

// --- jobs --------------------------------------------------------------------

type jobView struct {
	domain.Job
	Running int            `json:"running"`
	NextRun *time.Time     `json:"nextRun,omitempty"`
	LastRun *domain.JobRun `json:"lastRun,omitempty"`
}

// job gets a job by name or id; raw is its JSON record, for
// read-modify-write.
func (c *Client) job(ctx context.Context, name string) (jobView, map[string]any, error) {
	var raw map[string]any
	if err := c.Do(ctx, "GET", c.ws("/jobs/"+url.PathEscape(name)), nil, &raw); err != nil {
		return jobView{}, nil, err
	}
	var j jobView
	b, err := json.Marshal(raw)
	if err == nil {
		err = json.Unmarshal(b, &j)
	}
	return j, raw, err
}

func (c *Client) jobRuns(ctx context.Context, job string) ([]domain.JobRun, error) {
	var runs []domain.JobRun
	err := c.Do(ctx, "GET", c.ws("/jobs/"+url.PathEscape(job)+"/runs"), nil, &runs)
	return runs, err
}

func jobsCmd() *cobra.Command {
	var output, projectName string
	cmd := &cobra.Command{
		Use:     "jobs",
		Aliases: []string{"job"},
		Short:   "List jobs (run to completion); run them, see their runs and output",
		Long: `Jobs are containers that run until they finish: on demand, on a cron
schedule or from a workflow. In YAML files they are "job:" (see: capi
explain job).`,
		Example: `  capi infra jobs
  capi infra jobs --project none
  capi infra jobs move backup --project Operations
  capi infra jobs run backup --wait
  capi infra jobs runs backup
  capi infra jobs logs backup`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			var list []jobView
			if err := c.Do(cmd.Context(), "GET", c.ws("/jobs"+projectQuery(projectName)), nil, &list); err != nil {
				return err
			}
			projectOf, err := c.projectNamer(cmd.Context())
			if err != nil {
				return err
			}
			return render(output, list, func(t *table) {
				t.head("NAME", "PROJECT", "IMAGE", "SCHEDULE", "NEXT", "LAST RUN", "WHEN")
				for _, j := range list {
					last, when := "-", "-"
					if j.LastRun != nil {
						last, when = runStatus(*j.LastRun, pendingRetry(*j.LastRun)), ago(j.LastRun.StartedAt)
						if a := attemptLabel(*j.LastRun); a != "" {
							last += " (" + a + ")"
						}
					}
					if j.Running > 0 && (j.LastRun == nil || j.LastRun.Status != "running" && !pendingRetry(*j.LastRun)) {
						last = "running"
					}
					sched, next := dash(j.Schedule), "-"
					if j.Paused && j.Schedule != "" {
						sched += " (paused)"
					}
					if j.NextRun != nil && !j.Paused {
						next = j.NextRun.Local().Format("2006-01-02 15:04")
					}
					t.row(j.Name, projectOf(j.ProjectID), j.Image, sched, next, last, when)
				}
			})
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "table", "table, json or yaml")
	cmd.AddCommand(
		getCmd("job", "Print a job as YAML (or JSON with its last run)", func(ctx context.Context, c *Client, n string) (any, error) {
			j, _, err := c.job(ctx, n)
			return j, err
		}),
		infraApplyCmd("job"),
		removeCmd("job", "/jobs", "Remove a job and its run history"),
		jobRunCmd(),
		jobRunsCmd(),
		jobLogsCmd(),
		jobStopCmd(),
		jobPauseCmd(true),
		jobPauseCmd(false),
		infraMoveCmd("job", "/jobs"),
	)
	projectFlag(cmd, &projectName, "jobs")
	return cmd
}

func jobRunCmd() *cobra.Command {
	var wait bool
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "run NAME",
		Short: "Start a run of a job now",
		Long: `Starts a run of the job in the background and prints its id. With --wait it
waits for the run to finish, prints its output and exits with an error when
the run failed. A job with retries is followed through its attempts, and the
last attempt decides. A run by hand always starts, even while another run of
the job is in progress (the concurrency policy applies to scheduled runs).`,
		Example: `  capi infra jobs run backup
  capi infra jobs run backup --wait --timeout 30m`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			var run domain.JobRun
			if err := c.Do(cmd.Context(), "POST", c.ws("/jobs/"+url.PathEscape(args[0])+"/run"), nil, &run); err != nil {
				return err
			}
			if !wait {
				fmt.Printf("%s: run %s started; see it with: capi infra jobs logs %s %s\n", args[0], run.ID, args[0], run.ID)
				return nil
			}
			deadline := time.Now().Add(timeout)
			first, told := run.ID, ""
			// A failed attempt waiting for a retry is followed to the next
			// attempt, until the last one ends.
			for run.Status == "running" || run.Status == "" || pendingRetry(run) {
				if time.Now().After(deadline) {
					return fmt.Errorf("run %s still running after %s", run.ID, timeout)
				}
				if pendingRetry(run) && told != run.ID {
					told = run.ID
					fmt.Fprintf(os.Stderr, "run %s: %s failed (%s); trying again in %s\n", run.ID, attemptLabel(run), dash(run.Error),
						time.Until(*run.RetryAt).Round(time.Second))
				}
				select {
				case <-cmd.Context().Done():
					return cmd.Context().Err()
				case <-time.After(500 * time.Millisecond):
				}
				runs, err := c.jobRuns(cmd.Context(), args[0])
				if err != nil {
					return err
				}
				next := run
				for _, r := range runs {
					if r.ID == run.ID {
						next = r
					}
				}
				for _, r := range runs { // the next attempt, once it started
					if r.RetryOf == first && r.Attempt == run.Attempt+1 {
						next = r
					}
				}
				run = next
			}
			if run.Output != "" {
				fmt.Print(run.Output)
				if !strings.HasSuffix(run.Output, "\n") {
					fmt.Println()
				}
			}
			attempt := ""
			if a := attemptLabel(run); a != "" {
				attempt = ", " + a
			}
			if run.Status != "success" {
				msg := fmt.Sprintf("run %s: %s (exit code %d%s)", run.ID, run.Status, run.ExitCode, attempt)
				if run.Error != "" {
					msg += ": " + run.Error
				}
				return errors.New(msg)
			}
			fmt.Fprintf(os.Stderr, "run %s: success%s\n", run.ID, strings.Replace(attempt, ",", " at", 1))
			return nil
		},
	}
	cmd.Flags().BoolVar(&wait, "wait", false, "wait for the run to finish and print its output")
	cmd.Flags().DurationVar(&timeout, "timeout", 10*time.Minute, "how long --wait waits")
	return cmd
}

func jobRunsCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:     "runs NAME",
		Short:   "List a job's runs (as many as it keeps: history_limit, 50 by default)",
		Example: `  capi infra jobs runs backup`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			runs, err := c.jobRuns(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return render(output, runs, func(t *table) {
				t.head("RUN", "STATUS", "ATTEMPT", "EXIT", "TRIGGER", "STARTED", "TOOK", "ERROR")
				waiting := waitingRetries(runs)
				for _, r := range runs {
					start := r.StartedAt
					t.row(r.ID, runStatus(r, waiting[r.ID]), dash(attemptLabel(r)), fmt.Sprint(r.ExitCode), r.Trigger, ago(r.StartedAt), took(&start, r.FinishedAt), dash(r.Error))
				}
			})
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "table", "table, json or yaml")
	return cmd
}

// attemptLabel is "attempt 2/4" for a run of a job with retries, else "".
func attemptLabel(r domain.JobRun) string {
	if r.Attempts <= 1 {
		return ""
	}
	return fmt.Sprintf("attempt %d/%d", r.Attempt, r.Attempts)
}

// pendingRetry tells whether a failed attempt is (or was) to be tried
// again: the server clears the retry time when the retry is dropped (a
// stop, a restart), and a newer run is the next attempt once it started.
// On the newest run of a job it means the run waits for its next attempt.
func pendingRetry(r domain.JobRun) bool {
	return r.Status == "error" && r.RetryAt != nil
}

// waitingRetries finds the failed attempts that wait for their next one:
// a retry time and no later attempt of the same run yet.
func waitingRetries(runs []domain.JobRun) map[string]bool {
	root := func(r domain.JobRun) string {
		if r.RetryOf != "" {
			return r.RetryOf
		}
		return r.ID
	}
	seen := map[string]bool{}
	for _, r := range runs {
		seen[fmt.Sprintf("%s/%d", root(r), r.Attempt)] = true
	}
	out := map[string]bool{}
	for _, r := range runs {
		if pendingRetry(r) && !seen[fmt.Sprintf("%s/%d", root(r), r.Attempt+1)] {
			out[r.ID] = true
		}
	}
	return out
}

// runStatus is a run's status, "retrying" for a failed attempt that
// waits for its next one (see waitingRetries).
func runStatus(r domain.JobRun, waiting bool) string {
	if waiting {
		return "retrying"
	}
	return r.Status
}

// pickRun returns the run with this id, or the latest one.
func pickRun(runs []domain.JobRun, id string) (domain.JobRun, error) {
	if len(runs) == 0 {
		return domain.JobRun{}, errors.New("the job has not run yet")
	}
	if id == "" {
		return runs[0], nil
	}
	for _, r := range runs {
		if r.ID == id || strings.HasPrefix(r.ID, id) {
			return r, nil
		}
	}
	return domain.JobRun{}, fmt.Errorf("no run %q (see: capi infra jobs runs)", id)
}

func jobLogsCmd() *cobra.Command {
	var tail int
	cmd := &cobra.Command{
		Use:   "logs NAME [RUN]",
		Short: "Show the output of a job's run (default: the latest)",
		Long: `Shows what a run of the job wrote. A finished run shows the end of its
output (the last 64 KiB are kept); a run in progress shows its container's
output so far.`,
		Example: `  capi infra jobs logs backup
  capi infra jobs logs backup 01J9...`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			j, _, err := c.job(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			runs, err := c.jobRuns(cmd.Context(), j.ID)
			if err != nil {
				return err
			}
			id := ""
			if len(args) == 2 {
				id = args[1]
			}
			run, err := pickRun(runs, id)
			if err != nil {
				return err
			}
			if run.Status == "running" {
				if ct, ok := c.jobContainer(cmd.Context(), j.ID); ok {
					return c.printLogs(cmd.Context(), fmt.Sprintf("/containers/%s/logs?tail=%d", url.PathEscape(ct), tail))
				}
			}
			fmt.Fprintf(os.Stderr, "run %s: %s", run.ID, run.Status)
			if run.FinishedAt != nil {
				fmt.Fprintf(os.Stderr, " (exit code %d)", run.ExitCode)
			}
			fmt.Fprintln(os.Stderr)
			if run.Error != "" {
				fmt.Fprintln(os.Stderr, "error:", run.Error)
			}
			fmt.Print(run.Output)
			if run.Output != "" && !strings.HasSuffix(run.Output, "\n") {
				fmt.Println()
			}
			return nil
		},
	}
	cmd.Flags().IntVar(&tail, "tail", 300, "for a run in progress, how many of the last lines")
	return cmd
}

// jobContainer finds the running container of a job.
func (c *Client) jobContainer(ctx context.Context, jobID string) (string, bool) {
	var list []containerInfo
	if err := c.Do(ctx, "GET", c.ws("/containers"), nil, &list); err != nil {
		return "", false
	}
	for _, ct := range list {
		if ct.Labels[labelJob] == jobID && ct.State == "running" {
			return ct.ID, true
		}
	}
	return "", false
}

func jobStopCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "stop NAME [RUN]",
		Short: "Stop a job's run in progress (default: every one)",
		Example: `  capi infra jobs stop backup
  capi infra jobs stop backup 01J9...`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			runs, err := c.jobRuns(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			stopped := 0
			waiting := waitingRetries(runs)
			for _, r := range runs {
				if r.Status != "running" && !waiting[r.ID] || (len(args) == 2 && r.ID != args[1] && !strings.HasPrefix(r.ID, args[1])) {
					continue
				}
				if err := c.Do(cmd.Context(), "POST", c.ws("/jobs/"+url.PathEscape(args[0])+"/runs/"+url.PathEscape(r.ID)+"/stop"), nil, nil); err != nil {
					return err
				}
				if waiting[r.ID] {
					fmt.Printf("%s: run %s will not be tried again\n", args[0], r.ID)
				} else {
					fmt.Printf("%s: run %s stopped\n", args[0], r.ID)
				}
				stopped++
			}
			if stopped == 0 {
				return errors.New("no run in progress")
			}
			return nil
		},
	}
}

func jobPauseCmd(pause bool) *cobra.Command {
	use, short, done := "resume", "Let a job's schedule start runs again", "resumed"
	if pause {
		use, short, done = "pause", "Keep a job's schedule from starting runs (it can still be run by hand)", "paused"
	}
	return &cobra.Command{
		Use:     use + " NAME",
		Short:   short,
		Example: fmt.Sprintf("  capi infra jobs %s backup", use),
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			j, raw, err := c.job(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if err := c.putChanged(cmd.Context(), "/jobs/"+url.PathEscape(j.ID), raw, func(m map[string]any) { m["paused"] = pause }); err != nil {
				return err
			}
			fmt.Println(j.Name, done)
			return nil
		},
	}
}

// --- image definitions ---------------------------------------------------------

func imageStopBuildCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "stop-build NAME",
		Short:   "Stop an image definition's build in progress",
		Example: `  capi infra images stop-build video-tools`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			name := strings.TrimPrefix(args[0], "local/")
			if err := c.Do(cmd.Context(), "POST", c.ws("/image-builds/"+url.PathEscape(name)+"/stop"), nil, nil); err != nil {
				return err
			}
			fmt.Printf("build of local/%s stopped\n", name)
			return nil
		},
	}
}

func imageRemoveBuildCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "rm-build NAME",
		Short: "Delete an image definition (the image itself stays until removed with images rm)",
		Example: `  capi infra images delete-build video-tools
  capi infra images delete local/video-tools   # then the image too`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			name := strings.TrimPrefix(args[0], "local/")
			if err := c.Do(cmd.Context(), "DELETE", c.ws("/image-builds/"+url.PathEscape(name)), nil, nil); err != nil {
				return err
			}
			fmt.Printf("image definition %s removed\n", name)
			return nil
		},
	}
}
