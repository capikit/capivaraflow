package ctl

import (
	"archive/tar"
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/spf13/cobra"
	"golang.org/x/term"

	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/resource"
)

// The infrastructure commands: one group per kind, made from the kinds'
// catalog, with the same grammar for all of them:
//
//	capi <kind> list | show NAME | create NAME | edit NAME | delete NAME
//	capi <kind> <action> NAME ...      (logs, exec, restart, run…)
//
// Changing replicas, the image or anything else is changing that field
// (edit, or apply a file): there are no separate commands that would
// drift from the stored definition.

// outcome is what create, edit, delete and apply answer.
type outcome desk.Outcome

func (o outcome) line() string {
	verb := o.Action
	if o.DryRun && o.Action != "unchanged" {
		verb = "would be " + o.Action
	}
	return fmt.Sprintf("%s/%s %s", o.Kind, o.Name, verb)
}

func printOutcomes(list []outcome, output string) error {
	if output == "json" || output == "yaml" {
		return render(output, list, nil)
	}
	for _, o := range list {
		fmt.Println(o.line())
		if len(o.Domains) > 0 {
			fmt.Println("  " + desk.LeadNowhere(o.Domains))
		}
		if len(o.Filled) > 0 {
			fmt.Println("  written by the template:")
			for _, p := range o.Filled {
				fmt.Println("  " + p.String())
			}
		}
		if ch := resource.FormatChanges(o.Changes); ch != "" && o.Action != "created" && o.Action != "deleted" {
			for _, l := range strings.Split(strings.TrimRight(ch, "\n"), "\n") {
				fmt.Println("  " + l)
			}
		}
	}
	return nil
}

// resourcePath is the API path of a kind, a resource or below it.
func (c *Client) resourcePath(kind, name string, more ...string) string {
	p := "/infra/" + kind
	if name != "" {
		p += "/" + url.PathEscape(name)
	}
	for _, m := range more {
		p += "/" + m
	}
	return c.ws(p)
}

// KindCommands are the groups of every kind.
func KindCommands() []*cobra.Command {
	var out []*cobra.Command
	for _, k := range resource.Kinds() {
		out = append(out, kindCommand(k))
	}
	return out
}

func kindCommand(k resource.Kind) *cobra.Command {
	list := kindListCmd(k)
	verbs := "The same verbs as every kind: " + strings.Join(k.Verbs(), ", ")
	if !k.Edit {
		verbs = "Its verbs: " + strings.Join(k.Verbs(), ", ") + " (" + article(k.Name) + " is not edited: create another)"
	}
	root := &cobra.Command{
		Use:   k.Name,
		Short: strings.ToUpper(k.Help[:1]) + k.Help[1:],
		Long: fmt.Sprintf(`%s: %s. Alone, it lists them.

%s; files with
capi apply -f / capi diff -f / capi export --kind %s. Fields: capi explain %s`, k.Title, k.Help, verbs, k.Name, k.Name),
		Args: cobra.NoArgs,
		RunE: list.RunE,
	}
	root.Flags().AddFlagSet(list.Flags())
	root.AddCommand(list, kindShowCmd(k))
	if k.Create {
		root.AddCommand(kindWriteCmd(k, "create"))
	}
	if k.Edit {
		root.AddCommand(kindWriteCmd(k, "edit"))
	}
	if k.Delete {
		root.AddCommand(kindDeleteCmd(k))
	}
	for _, a := range k.Actions {
		if k.Name == "volume" && volumeFileVerbs[a.Name] != "" {
			continue // capi volume file
		}
		root.AddCommand(actionCmd(k, a))
	}
	switch k.Name {
	case "container":
		root.AddCommand(containerCpCmd(k))
	case "volume":
		root.AddCommand(volumeCpCmd(), volumeFileCmd(k))
	case "image":
		root.AddCommand(imageBuildCmd())
	}
	return root
}

func kindListCmd(k resource.Kind) *cobra.Command {
	var output, project string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the " + kindPlural(k.Name) + " of the workspace",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			var list []resource.Object
			if err := c.Do(cmd.Context(), "GET", c.resourcePath(k.Name, "")+projectQuery(project), nil, &list); err != nil {
				return err
			}
			if output == "yaml" {
				objs := make([]resource.Object, 0, len(list))
				for _, o := range list {
					objs = append(objs, o.Clean())
				}
				b, err := resource.EncodeYAML(objs...)
				if err != nil {
					return err
				}
				_, err = os.Stdout.Write(b)
				return err
			}
			return render(output, list, func(t *table) {
				t.head("NAME", "STATE", "SUMMARY", "PROJECT", "AGE")
				for _, o := range list {
					st := resource.Status{State: resource.StateUnknown}
					if o.Status != nil {
						st = *o.Status
					}
					state := st.State
					if st.Reason != "" {
						state += " (" + st.Reason + ")"
					}
					created := ""
					if o.Meta != nil && !o.Meta.CreatedAt.IsZero() {
						created = ago(o.Meta.CreatedAt)
					}
					t.row(o.Name, state, dash(st.Summary), dash(o.Project), dash(created))
				}
			})
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "", "table (default), yaml or json")
	projectFlag(cmd, &project, kindPlural(k.Name))
	return cmd
}

func kindShowCmd(k resource.Kind) *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "show NAME",
		Short: "Show " + article(k.Name) + ": its fields and how it is",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			var o resource.Object
			if err := c.Do(cmd.Context(), "GET", c.resourcePath(k.Name, args[0]), nil, &o); err != nil {
				return err
			}
			switch output {
			case "yaml":
				b, err := resource.EncodeYAML(o.Clean())
				if err != nil {
					return err
				}
				_, err = os.Stdout.Write(b)
				return err
			case "json":
				return render("json", o, nil)
			}
			if follows(k.Name) {
				w, err := whyOf(cmd.Context(), c, k.Name, args[0])
				if err != nil {
					return err
				}
				fmt.Print(w.text())
				if !w.Works {
					return nil
				}
				o.Status = nil // said above
				fmt.Println()
			}
			describe(o)
			return nil
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "", "a description (default), yaml (the file) or json")
	return cmd
}

// describe prints a resource for people: how it is, then its file.
func describe(o resource.Object) {
	fmt.Printf("%s/%s\n", o.Kind, o.Name)
	if st := o.Status; st != nil {
		line := "State:    " + st.State
		if st.Summary != "" && st.Summary != st.State {
			line += ", " + st.Summary
		}
		fmt.Println(line)
		if why := strings.Trim(st.Reason+": "+st.Message, ": "); why != "" {
			fmt.Printf("Reason:   %s\n", why)
		}
	}
	if m := o.Meta; m != nil {
		if m.ManagedBy != nil {
			fmt.Printf("Managed:  by the workflow %q (edit it there, or detach it)\n", m.ManagedBy.WorkflowName)
		}
		if m.Owner != "" {
			fmt.Printf("Owner:    %s\n", m.Owner)
		}
		if !m.UpdatedAt.IsZero() {
			fmt.Printf("Changed:  %s\n", ago(m.UpdatedAt))
		}
	}
	if b, err := resource.EncodeYAML(o.Clean()); err == nil {
		fmt.Println("\n" + strings.TrimRight(string(b), "\n"))
	}
	if st := o.Status; st != nil && st.Details != nil {
		if b, err := json.Marshal(st.Details); err == nil {
			var generic any
			_ = json.Unmarshal(b, &generic)
			fmt.Println()
			_ = render("yaml", map[string]any{"status": generic}, nil)
		}
	}
}

// typedValues keeps what was typed for a field, each time its flag was
// given: FieldValue reads it, the same as a form's. Its type is only for the
// help, which says what to write.
type typedValues struct {
	list *[]string
	what string
}

func (v typedValues) String() string { return "" }
func (v typedValues) Type() string   { return v.what }
func (v typedValues) Set(s string) error {
	*v.list = append(*v.list, s)
	return nil
}

// typedFlag adds the flag of a field or of an action's argument.
func typedFlag(cmd *cobra.Command, f resource.Field, help string) *[]string {
	list := new([]string)
	cmd.Flags().Var(typedValues{list, f.Typed()}, f.FlagName(), help)
	if f.Type == "bool" {
		cmd.Flags().Lookup(f.FlagName()).NoOptDefVal = "true"
	}
	return list
}

// fieldFlags adds a flag per field of the kind; read gives what was
// typed, as an object to create or merge.
func fieldFlags(cmd *cobra.Command, k resource.Kind) func() (resource.Object, error) {
	// A field of the kind itself, one with a path when it has any.
	setExamples := map[string]string{
		"container": "health.readiness.path=/ready", "job": "env.REGION=south", "service": "match.app=web",
		"domain": "to=shop", "volume": "sizeMb=2048", "secret": "data.PASSWORD=...", "config": "data.LANG=en",
		"addresses": "refreshMin=30", "firewall": "mode=observe", "image": "registry=harbor", "build": "args.VERSION=2",
	}
	typed := map[string]*[]string{}
	for _, f := range k.Fields {
		help := f.Help
		if f.Type == "map" {
			help += " (repeat)"
		} else if f.Type == "strings" {
			help += " (repeat, or a,b)"
		}
		typed[f.Name] = typedFlag(cmd, f, help)
	}
	sets := cmd.Flags().StringArray("set", nil, "set any field by its path, `PATH=value`: "+cmp.Or(setExamples[k.Name], "field.sub=value")+" (repeat)")
	labels := cmd.Flags().StringArray("label", nil, "a label, `KEY=value` (KEY- removes it; repeat)")
	project := cmd.Flags().String("project", "", "the project it is in")
	return func() (resource.Object, error) {
		o := resource.Object{Kind: k.Name, Spec: map[string]any{}}
		for _, f := range k.Fields {
			vals := *typed[f.Name]
			if !cmd.Flags().Changed(f.FlagName()) {
				continue
			}
			v, err := resource.FieldValue(f, vals)
			if err != nil {
				return o, err
			}
			o.Spec[f.Name] = v
		}
		for _, s := range *sets {
			if err := resource.SetPath(o.Spec, s); err != nil {
				return o, err
			}
		}
		if len(*labels) > 0 {
			o.Labels = map[string]string{}
			for _, l := range *labels {
				if key, ok := strings.CutSuffix(l, "-"); ok && !strings.Contains(l, "=") {
					o.Labels[key] = ""
					continue
				}
				key, v, ok := strings.Cut(l, "=")
				if !ok {
					return o, fmt.Errorf("--label %q: write KEY=value", l)
				}
				o.Labels[key] = v
			}
		}
		o.Project = *project
		return o, nil
	}
}

// kindWriteCmd is create or edit.
func kindWriteCmd(k resource.Kind, verb string) *cobra.Command {
	var file, output string
	var dryRun bool
	cmd := &cobra.Command{Args: cobra.ExactArgs(1)}
	if k.ImageNames {
		cmd.Use = verb + " IMAGE"
	} else {
		cmd.Use = verb + " NAME"
	}
	detach := true
	if verb == "create" && k.Name == "container" {
		cmd.Use, cmd.Aliases = "run NAME", []string{"create"}
		cmd.Short = "Start a container and keep it running, from flags or a file"
		cmd.Long = `Creates the container and waits until it works, or says why it does not
(--detach leaves at once). It is kept running from then on: started again when
it stops, and changed with capi container edit.`
		cmd.Example = createExample(k)
		cmd.Flags().BoolVarP(&detach, "detach", "d", false, "do not wait until it works")
	} else if verb == "create" {
		cmd.Short = "Create " + article(k.Name) + " from flags or a file"
		cmd.Example = createExample(k)
	} else {
		cmd.Short = "Change fields of " + article(k.Name) + "; the others keep their values"
		cmd.Long = `Changes only the fields given (flags, --set or a file with just those fields);
the others keep their values. With no change given, in a terminal, it opens
the resource in your editor ($EDITOR) and saves what you change.`
		cmd.Example = fmt.Sprintf("  %s edit NAME --%s ...\n  %s edit NAME --set some.field=value\n  %s edit NAME", resource.Command(k.Name), k.Fields[0].FlagName(), resource.Command(k.Name), resource.Command(k.Name))
		if k.Name == "container" {
			cmd.Example = "  capi container edit api --copies 5\n  capi container edit api --image ghcr.io/me/api:1.3\n  capi container edit api --env LOG_LEVEL=debug\n  capi container edit api"
		}
	}
	read := fieldFlags(cmd, k)
	cmd.Flags().StringVarP(&file, "file", "f", "", "read the fields from a YAML file (- for standard input)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "only show what would change")
	cmd.Flags().StringVarP(&output, "output", "o", "", "what changed as yaml or json")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		o, err := read()
		if err != nil {
			return err
		}
		if file != "" {
			data, err := readInput(file)
			if err != nil {
				return err
			}
			objs, err := resource.Decode(data)
			if err != nil {
				return err
			}
			if len(objs) != 1 {
				return errors.New("the file holds one resource")
			}
			fromFile := objs[0]
			for key, v := range o.Spec {
				fromFile.Spec[key] = v
			}
			if o.Project != "" {
				fromFile.Project = o.Project
			}
			if o.Labels != nil {
				fromFile.Labels = o.Labels
			}
			o = fromFile
		}
		o.Kind, o.Name = k.Name, args[0]
		c, err := connect()
		if err != nil {
			return err
		}
		if verb == "edit" && file == "" && len(o.Spec) == 0 && o.Labels == nil && o.Project == "" {
			if o, err = editInEditor(cmd.Context(), c, k, args[0]); err != nil {
				return err
			}
		}
		q := ""
		if dryRun {
			q = "?dryRun=1"
		}
		var out outcome
		if verb == "create" {
			err = c.Do(cmd.Context(), "POST", c.resourcePath(k.Name, "")+q, o, &out)
		} else {
			err = c.Do(cmd.Context(), "PATCH", c.resourcePath(k.Name, args[0])+q, o, &out)
		}
		if err != nil {
			return err
		}
		if err := printOutcomes([]outcome{out}, output); err != nil || detach || dryRun || output != "" {
			return err
		}
		return waitWorks(cmd.Context(), c, k.Name, args[0])
	}
	return cmd
}

// Waiting for a container that was just made: how often to look, for how
// long, and how long a failure stands before it is told (an image being
// fetched again, a program that needs a second try).
var (
	waitEvery  = time.Second
	waitMost   = 3 * time.Minute
	waitFailed = 5 * time.Second
)

// waitWorks follows a container until it works, and says how it is reached,
// or why it does not work and how to look further.
func waitWorks(ctx context.Context, c *Client, kind, name string) error {
	start, failing, last := time.Now(), time.Time{}, ""
	undone := "" // an update undone before this one is old news
	for look := 0; ; look++ {
		var o resource.Object
		if err := c.Do(ctx, "GET", c.resourcePath(kind, name), nil, &o); err != nil {
			return err
		}
		st := resource.Status{State: resource.StateUnknown}
		if o.Status != nil {
			st = *o.Status
		}
		more := "\nLook further: capi container show " + name + ", capi container logs " + name
		if look == 0 && st.Reason == "RolledBack" {
			undone = st.Message
		}
		switch state := st.State; {
		case state == resource.StateReady && st.Reason == "RolledBack" && st.Message != undone:
			if w, err := whyOf(ctx, c, kind, name); err == nil && w.Refused != nil {
				return w.notWorking()
			}
			return errors.New(st.Message + more)
		case state == resource.StateReady:
			fmt.Printf("it works: %s\n", st.Summary)
			if o.Spec["login"] != nil {
				fmt.Printf("a workflow step opens it with connection: container/%s\n", name)
			} else if port := o.Spec["port"]; port != nil {
				fmt.Printf("give it an address: capi domain create shop.example.com --to %s\n", name)
			}
			return nil
		case state == resource.StateStopped, state == resource.StateIdle:
			fmt.Println(dash(st.Summary))
			return nil
		case state == resource.StateFailed, state == resource.StateProgressing && st.Reason == "Updating" && st.Message != "":
			// It does not work, or its new version does not while the one
			// before goes on answering.
			if failing.IsZero() {
				failing = time.Now()
			}
			if time.Since(failing) >= waitFailed {
				if w, err := whyOf(ctx, c, kind, name); err == nil && (!w.Works || w.Reason != nil) {
					return w.notWorking()
				}
				return fmt.Errorf("it was made, and does not work yet: %s%s", st.Message, more)
			}
		default:
			failing = time.Time{}
			if line := strings.TrimSpace(st.Summary + " " + st.Message); line != last {
				fmt.Println("waiting:", line)
				last = line
			}
		}
		if time.Since(start) > waitMost {
			return fmt.Errorf("it was made, and is still starting after %s: %s%s", waitMost, st.Message, more)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(waitEvery):
		}
	}
}

func createExample(k resource.Kind) string {
	switch k.Name {
	case "container":
		return "  capi container run site --image nginx:1.27-alpine --port 80\n  capi container run api --image ghcr.io/me/api:1.2 --port 8080 --copies 3\n  capi container run db --image postgres:17 --port 5432 --env POSTGRES_PASSWORD=secret:db/password --volumes /var/lib/postgresql/data\n  capi container run shop-db --template postgres\n  capi container run api -f api.yaml"
	case "job":
		return "  capi job create backup --image alpine:3 --command sh,-c,'tar czf /backup/x.tgz /data' --schedule '0 3 * * *'"
	case "volume":
		return "  capi volume create pgdata --size-mb 2048"
	case "secret":
		return "  capi secret create db --data password=s3cret --data user=app"
	case "config":
		return "  capi infra config create nginx --data nginx.conf=\"$(cat nginx.conf)\""
	case "network":
		return "  capi infra network create backend"
	case "addresses":
		return "  capi infra addresses create office --cidrs 203.0.113.7 --hostnames home.example.org"
	case "firewall":
		return "  capi infra firewall create staff --domains admin.example.com --allow office --mode observe"
	case "service":
		return "  capi infra service create web --match app=web --ports 80"
	case "domain":
		return "  capi domain create shop.example.com --to site\n  capi domain create example.com --to /=site --to /api=api\n  capi domain create api.example.com --to '{\"api\": 90, \"api-next\": 10}'\n  capi domain create admin.example.com --to admin --allow office\n  capi domain create www.example.com --redirect example.com"
	case "image":
		return "  capi infra image create nginx:1.27-alpine\n  capi infra image create ghcr.io/me/api:1.2 --registry ghcr"
	case "build":
		return "  capi infra build create api --dockerfile \"$(cat Dockerfile)\""
	}
	return ""
}

// editInEditor opens the resource's file in $EDITOR and returns what the
// person changed.
func editInEditor(ctx context.Context, c *Client, k resource.Kind, name string) (resource.Object, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return resource.Object{}, errors.New("say what to change (flags, --set or -f FILE)")
	}
	var cur resource.Object
	if err := c.Do(ctx, "GET", c.resourcePath(k.Name, name), nil, &cur); err != nil {
		return cur, err
	}
	b, err := resource.EncodeYAML(cur.Clean())
	if err != nil {
		return cur, err
	}
	f, err := os.CreateTemp("", "capi-"+k.Name+"-*.yaml")
	if err != nil {
		return cur, err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(b); err != nil {
		return cur, err
	}
	f.Close()
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		editor = "vi"
	}
	parts := strings.Fields(editor)
	run := exec.CommandContext(ctx, parts[0], append(parts[1:], f.Name())...)
	run.Stdin, run.Stdout, run.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := run.Run(); err != nil {
		return cur, fmt.Errorf("the editor ended with an error: %w", err)
	}
	after, err := os.ReadFile(f.Name())
	if err != nil {
		return cur, err
	}
	objs, err := resource.Decode(after)
	if err != nil {
		return cur, err
	}
	if len(objs) != 1 {
		return cur, errors.New("the file holds one resource")
	}
	o := objs[0]
	// A field taken out of the file is removed.
	for key := range cur.Spec {
		if _, ok := o.Spec[key]; !ok {
			o.Spec[key] = nil
		}
	}
	// So is a label (an empty value removes it).
	for key := range cur.Labels {
		if _, ok := o.Labels[key]; !ok {
			if o.Labels == nil {
				o.Labels = map[string]string{}
			}
			o.Labels[key] = ""
		}
	}
	return o, nil
}

func kindDeleteCmd(k resource.Kind) *cobra.Command {
	var yes, dryRun bool
	var output string
	cmd := &cobra.Command{
		Use:   "delete NAME",
		Short: "Delete " + article(k.Name),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			if !dryRun {
				if !yes && k.Name == "container" {
					// The domains it would leave leading nowhere, before asking.
					var plan outcome
					if err := c.Do(cmd.Context(), "DELETE", c.resourcePath(k.Name, args[0])+"?dryRun=1", nil, &plan); err != nil {
						return err
					}
					if len(plan.Domains) > 0 {
						fmt.Fprintln(os.Stderr, desk.LeadNowhere(plan.Domains))
					}
				}
				if err := confirmDelete(yes, k.Name, args[0]); err != nil {
					return err
				}
			}
			q := ""
			if dryRun {
				q = "?dryRun=1"
			}
			var out outcome
			if err := c.Do(cmd.Context(), "DELETE", c.resourcePath(k.Name, args[0])+q, nil, &out); err != nil {
				return err
			}
			return printOutcomes([]outcome{out}, output)
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask first")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "only check it could be deleted")
	cmd.Flags().StringVarP(&output, "output", "o", "", "the answer as yaml or json")
	return cmd
}

// takeSeveral are the actions done to as many as are named: capi container
// stop web worker.
var takeSeveral = map[string]bool{"start": true, "stop": true, "restart": true}

// actionCmd is one action of a kind: capi container restart api.
func actionCmd(k resource.Kind, a resource.Action) *cobra.Command {
	cmd := &cobra.Command{Use: a.Name + " NAME", Short: strings.ToUpper(a.Help[:1]) + a.Help[1:], Args: cobra.ExactArgs(1)}
	if a.Scope == resource.ScopeKind {
		cmd.Use, cmd.Args = a.Name, cobra.NoArgs
	} else if takeSeveral[a.Name] {
		cmd.Use, cmd.Args = a.Name+" NAME...", cobra.MinimumNArgs(1)
	}
	switch a.Mode {
	case resource.ModeStream:
		return logsCmd2(k, cmd)
	case resource.ModeTerminal:
		return shellCmd(k, cmd)
	case resource.ModeTunnel:
		return portForwardCmd(k, cmd)
	}
	if a.Name == "exec" {
		return execCmd2(k, cmd)
	}
	typed := map[string]*[]string{}
	for _, f := range a.Args {
		typed[f.Name] = typedFlag(cmd, f, f.Help)
	}
	var output string
	var dryRun, wait bool
	var timeout time.Duration
	cmd.Flags().StringVarP(&output, "output", "o", "", "the answer as yaml (default) or json")
	if a.Write {
		cmd.Flags().BoolVar(&dryRun, "dry-run", false, "only say what it would do")
	}
	if k.Name == "build" && a.Name == "run" {
		buildWaitFlags(cmd, &wait, &timeout)
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if cmd.Flags().Changed("timeout") && !wait {
			return errors.New("--timeout says how long --wait waits: give both")
		}
		c, err := connect()
		if err != nil {
			return err
		}
		in := map[string]any{}
		for _, f := range a.Args {
			if !cmd.Flags().Changed(f.FlagName()) {
				continue
			}
			v, err := resource.FieldValue(f, *typed[f.Name])
			if err != nil {
				return err
			}
			if len(args) > 1 {
				return fmt.Errorf("--%s goes with one %s, not with several", f.FlagName(), k.Name)
			}
			in[f.Name] = v
		}
		name := ""
		if len(args) == 1 {
			name = args[0]
		}
		act := func(name string) (out any, err error) {
			err = c.Do(cmd.Context(), "POST", c.resourcePath(k.Name, name, "actions", a.Name), map[string]any{"args": in, "dryRun": dryRun}, &out)
			return out, err
		}
		if len(args) > 1 {
			return actOnEach(k.Name, a.Name, args, output, act)
		}
		out, err := act(name)
		if err != nil {
			return err
		}
		if wait && !dryRun {
			return waitBuilt(cmd.Context(), c, name, out, timeout, output)
		}
		return printAction(a.Name, out, output)
	}
	return cmd
}

// actOnEach does an action to each one named. One that fails does not keep
// the others from being done: what failed is told at the end, as the
// command's error.
func actOnEach(kind, action string, names []string, output string, act func(name string) (any, error)) error {
	var bad []error
	answers := []any{}
	for i, name := range names {
		if slices.Contains(names[:i], name) {
			continue
		}
		who := kind + "/" + name
		named := func(text string) bool {
			return strings.Contains(text, who) || strings.Contains(text, strconv.Quote(name))
		}
		out, err := act(name)
		if err != nil {
			if !named(err.Error()) {
				err = fmt.Errorf("%s: %w", who, err)
			}
			bad = append(bad, err)
			continue
		}
		line := actionLine(action, out)
		if output != "" || line == "" {
			answers = append(answers, out)
			continue
		}
		if !named(line) {
			line = who + ": " + line
		}
		fmt.Println(line)
	}
	if output != "" || len(answers) > 0 {
		bad = append(bad, render(output, answers, nil))
	}
	return errors.Join(bad...)
}

// actionLine is an action's answer in one line, "" when it has more to say.
func actionLine(action string, out any) string {
	m, _ := out.(map[string]any)
	if what := map[string]string{"start": "turned on", "stop": "turned off"}[action]; what != "" && m["dryRun"] != true && m["name"] != nil {
		if m["action"] == "unchanged" {
			what = "already " + what
		}
		return fmt.Sprintf("%v/%v %s", m["kind"], m["name"], what)
	}
	if msg, ok := m["message"].(string); ok && len(m) == 1 {
		return msg
	}
	return ""
}

// printAction shows an action's answer: plain text for output and
// messages, YAML for the rest.
func printAction(action string, out any, output string) error {
	if output == "" {
		if action == "why" {
			var w whyAnswer
			b, err := json.Marshal(out)
			if err == nil {
				err = json.Unmarshal(b, &w)
			}
			fmt.Print(w.text())
			return err
		}
		if m, ok := out.(map[string]any); ok {
			if text, ok := m["output"].(string); ok && len(m) <= 3 {
				fmt.Print(text)
				if text != "" && !strings.HasSuffix(text, "\n") {
					fmt.Println()
				}
				return nil
			}
			if line := actionLine(action, out); line != "" {
				fmt.Println(line)
				return nil
			}
			if body, ok := m["body"].(string); ok && (action == "request" || action == "check") {
				if u, ok := m["url"].(string); ok {
					fmt.Printf("GET %s\n", u)
				}
				if n, ok := m["note"].(string); ok && n != "" {
					fmt.Println(n)
				}
				fmt.Printf("HTTP %v\n", m["status"])
				fmt.Println(body)
				return nil
			}
			if content, ok := m["content"].(string); ok && action == "read" {
				fmt.Print(content)
				return nil
			}
		}
		if list, ok := out.([]any); ok && (action == "logs" || action == "visits" || action == "usage") && accessShaped(list) {
			printAccess(action, list)
			return nil
		}
		if list, ok := out.([]any); ok && action == "templates" {
			printTemplates(list)
			return nil
		}
		output = "yaml"
	}
	return render(output, out, nil)
}

// printTemplates shows the ready structures: what each is, and what it asks
// for.
func printTemplates(list []any) {
	if len(list) == 0 {
		fmt.Println("this server has no templates: they come with the list of official modules, which was not downloaded yet or is turned off")
		return
	}
	t := newTable()
	t.head("TEMPLATE", "WHAT IT IS", "ASKS FOR")
	for _, x := range list {
		m, _ := x.(map[string]any)
		with, _ := m["with"].(map[string]any)
		var asks []string
		for _, name := range slices.Sorted(maps.Keys(with)) {
			ask, _ := with[name].(map[string]any)
			asks = append(asks, fmt.Sprintf("--with %s=NAME: %v", name, ask["help"]))
		}
		t.row(fmt.Sprint(m["template"]), fmt.Sprint(m["help"]), dash(strings.Join(asks, "; ")))
	}
	t.flush()
	fmt.Println("\ncapi container run NAME --template TEMPLATE (--dry-run shows what it would write)")
}

// accessShaped reports whether a list is an access log or the usage of the domains.
func accessShaped(list []any) bool {
	if len(list) == 0 {
		return true
	}
	m, ok := list[0].(map[string]any)
	if !ok {
		return false
	}
	_, req := m["requests"]
	_, status := m["status"]
	_, path := m["path"]
	return req || (status && path)
}

// printAccess shows the requests that came in one per line, the way a web server
// logs them, or each domain's usage as a table.
func printAccess(action string, list []any) {
	if len(list) == 0 {
		if action == "usage" {
			fmt.Println("no requests in that time")
		} else {
			fmt.Println("nobody yet")
		}
		return
	}
	num := func(v any) int64 {
		f, _ := v.(float64)
		return int64(f)
	}
	str := func(v any) string { s, _ := v.(string); return s }
	if action == "usage" {
		t := newTable()
		t.head("DOMAIN", "REQUESTS", "5XX", "4XX", "SENT", "AVG", "MAX", "LAST")
		for _, x := range list {
			m, _ := x.(map[string]any)
			t.row(str(m["route"]), fmt.Sprint(num(m["requests"])), fmt.Sprint(num(m["errors"])), fmt.Sprint(num(m["clientErrors"])),
				humanBytes(num(m["bytes"])), fmt.Sprintf("%dms", num(m["avgMs"])), fmt.Sprintf("%dms", num(m["maxMs"])), shortTime(str(m["last"])))
		}
		t.flush()
		return
	}
	for _, x := range list {
		m, _ := x.(map[string]any)
		line := fmt.Sprintf("%s %s %s %s%s %d %s %dms", shortTime(str(m["at"])), str(m["ip"]), str(m["method"]), str(m["host"]), str(m["path"]),
			num(m["status"]), humanBytes(num(m["bytes"])), num(m["durationMs"]))
		if s := str(m["service"]); s != "" {
			line += " → " + s
		}
		fmt.Println(line)
	}
}

// shortTime is an RFC 3339 time in this machine's zone, to the second.
func shortTime(s string) string {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return s
	}
	return t.Local().Format("2006-01-02 15:04:05")
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1fGB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1fMB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1fKB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%dB", n)
}

// logsCmd2 prints what a container's copies wrote, each line marked with the
// name of its copy, or a run of a job; -f goes on with the new lines.
func logsCmd2(k resource.Kind, cmd *cobra.Command) *cobra.Command {
	var follow bool
	var tail int
	var which, output string
	of := "copy"
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "keep printing new lines")
	cmd.Flags().IntVar(&tail, "tail", 200, "how many of the last lines")
	if k.Name == "job" {
		of = "run"
		cmd.Example = "  capi job logs backup\n  capi job logs backup -f\n  capi job logs backup --run 01h2x --tail 50"
		cmd.Flags().StringVar(&which, "run", "", "this run, by its id or the start of it (default: the last)")
		cmd.Flags().StringVarP(&output, "output", "o", "", "the run, its status and output, as yaml or json")
	} else {
		cmd.Example = fmt.Sprintf("  %s logs api\n  %s logs api -f\n  %s logs api --tail 50 --copy api-1a2b", resource.Command(k.Name), resource.Command(k.Name), resource.Command(k.Name))
		cmd.Flags().StringVar(&which, "copy", "", "only this copy")
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		c, err := connect()
		if err != nil {
			return err
		}
		if output != "" {
			var out any
			err := c.Do(cmd.Context(), "POST", c.resourcePath(k.Name, args[0], "actions", "logs"), map[string]any{"args": map[string]any{of: which, "tail": tail}}, &out)
			if err != nil {
				return err
			}
			return render(output, out, nil)
		}
		q := url.Values{"tail": {strconv.Itoa(tail)}}
		if follow {
			q.Set("follow", "1")
		}
		if which != "" {
			q.Set(of, which)
		}
		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
		defer stop()
		resp, err := c.Stream(ctx, "GET", c.resourcePath(k.Name, args[0], "logs")+"?"+q.Encode(), nil, "")
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		_, err = io.Copy(os.Stdout, resp.Body)
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	return cmd
}

func execCmd2(k resource.Kind, cmd *cobra.Command) *cobra.Command {
	var which, user, workDir string
	var env []string
	var tty, interactive bool
	cmd.Use = "exec NAME -- COMMAND [ARGS...]"
	cmd.Args = cobra.MinimumNArgs(2)
	cmd.Long = `Runs a command in the container (its first ready copy, or --copy) and
prints what it writes; capi ends with the command's exit code. What is piped in
goes to the command as it comes, and both ways byte by byte, whatever the size:
a database's dump goes out with "> file" and back in with "< file". With -it the
command gets a terminal joined to this one (the same as
capi ` + k.Name + ` shell NAME -- COMMAND).`
	cmd.Example = fmt.Sprintf("  %s exec api -- ls -la /app\n  echo 'select 1' | %s exec db -- psql -U postgres\n  %s exec db -- pg_dump -U postgres -Fc shop > shop.dump\n  %s exec -it api -- sh", resource.Command(k.Name), resource.Command(k.Name), resource.Command(k.Name), resource.Command(k.Name))
	cmd.Flags().StringVar(&which, "copy", "", "in this copy")
	cmd.Flags().StringVarP(&user, "user", "u", "", "user to run as")
	cmd.Flags().StringVarP(&workDir, "workdir", "w", "", "folder to run in")
	cmd.Flags().StringArrayVarP(&env, "env", "e", nil, "variable, `KEY=value` (repeat)")
	cmd.Flags().BoolVarP(&tty, "tty", "t", false, "give the command a terminal")
	cmd.Flags().BoolVarP(&interactive, "interactive", "i", false, "send what is typed here to the command too (piped input always goes; implied by -t)")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		c, err := connect()
		if err != nil {
			return err
		}
		q := ""
		if which != "" {
			q = "?copy=" + url.QueryEscape(which)
		}
		if tty {
			code, err := c.terminal(cmd.Context(), strings.TrimPrefix(c.resourcePath(k.Name, args[0], "shell"), c.ws(""))+q, args[1:], user)
			return exitWith(code, err)
		}
		body := map[string]any{"cmd": args[1:], "workDir": workDir, "user": user}
		if len(env) > 0 {
			m := map[string]string{}
			for _, kv := range env {
				key, v, _ := strings.Cut(kv, "=")
				m[key] = v
			}
			body["env"] = m
		}
		code, err := c.command(cmd.Context(), strings.TrimPrefix(c.resourcePath(k.Name, args[0], "exec"), c.ws(""))+q, body, pipedInput(interactive), os.Stdout, os.Stderr)
		return exitWith(code, err)
	}
	return cmd
}

func exitWith(code int, err error) error {
	if err != nil {
		return err
	}
	if code != 0 {
		os.Exit(code)
	}
	return nil
}

func shellCmd(k resource.Kind, cmd *cobra.Command) *cobra.Command {
	var which, user string
	cmd.Use = "shell NAME [-- COMMAND [ARGS...]]"
	cmd.Args = cobra.MinimumNArgs(1)
	cmd.Long = `Opens a terminal in the container: bash where the image has it, else sh, or the
command after "--". It needs a role that may change the workspace, is
recorded in the activity log, and closes after 30 minutes with nothing typed.`
	cmd.Example = fmt.Sprintf("  %s shell api\n  %s shell db -u postgres -- psql", resource.Command(k.Name), resource.Command(k.Name))
	cmd.Flags().StringVar(&which, "copy", "", "in this copy (default: the first ready one)")
	cmd.Flags().StringVarP(&user, "user", "u", "", "user to run as")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		c, err := connect()
		if err != nil {
			return err
		}
		q := ""
		if which != "" {
			q = "?copy=" + url.QueryEscape(which)
		}
		code, err := c.terminal(cmd.Context(), strings.TrimPrefix(c.resourcePath(k.Name, args[0], "shell"), c.ws(""))+q, args[1:], user)
		return exitWith(code, err)
	}
	return cmd
}

// portForwardCmd listens on this machine and carries each connection to a
// port of the container or service, through the server.
func portForwardCmd(k resource.Kind, cmd *cobra.Command) *cobra.Command {
	var address string
	cmd.Use = "port-forward NAME [LOCAL:]PORT"
	cmd.Args = cobra.ExactArgs(2)
	cmd.Long = `Opens a port on this machine that reaches a port of the ` + k.Name + ` on the server,
through an authenticated tunnel (the same rights as editing it). Each
connection goes to a ready copy; if copies are replaced, new connections reach
the new ones. Stop it with Ctrl+C.`
	cmd.Example = fmt.Sprintf("  %s port-forward api 8080          # localhost:8080 -> api:8080\n  %s port-forward api 9000:8080     # localhost:9000 -> api:8080", resource.Command(k.Name), resource.Command(k.Name))
	cmd.Flags().StringVar(&address, "address", "127.0.0.1", "the local address to listen on")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		local, remote, ok := strings.Cut(args[1], ":")
		if !ok {
			remote = local
		}
		port, err := strconv.Atoi(remote)
		if err != nil || port < 1 || port > 65535 {
			return fmt.Errorf("%q: write PORT or LOCAL:PORT", args[1])
		}
		c, err := connect()
		if err != nil {
			return err
		}
		// A name that is not there is said now, not at the first connection.
		if err := c.Do(cmd.Context(), "GET", c.resourcePath(k.Name, args[0]), nil, nil); err != nil {
			return err
		}
		ln, err := net.Listen("tcp", net.JoinHostPort(address, local))
		if err != nil {
			return err
		}
		defer ln.Close()
		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
		defer stop()
		go func() { <-ctx.Done(); ln.Close() }()
		fmt.Fprintf(os.Stderr, "Forwarding %s -> %s/%s:%d (Ctrl+C to stop)\n", ln.Addr(), k.Name, args[0], port)
		path := c.resourcePath(k.Name, args[0], "port-forward") + "?port=" + strconv.Itoa(port)
		var wg sync.WaitGroup
		for {
			conn, err := ln.Accept()
			if err != nil {
				wg.Wait()
				if ctx.Err() != nil {
					return nil
				}
				return err
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer conn.Close()
				if err := c.tunnel(ctx, path, conn); err != nil {
					fmt.Fprintf(os.Stderr, "connection from %s: %v\n", conn.RemoteAddr(), err)
				}
			}()
		}
	}
	return cmd
}

// tunnel carries one local connection over a WebSocket to path.
func (c *Client) tunnel(ctx context.Context, path string, conn net.Conn) error {
	ws, err := c.dial(ctx, path)
	if err != nil {
		return err
	}
	defer ws.CloseNow()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		defer cancel()
		buf := make([]byte, 32<<10)
		for {
			n, err := conn.Read(buf)
			if n > 0 {
				if werr := ws.Write(ctx, websocket.MessageBinary, buf[:n]); werr != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	for {
		_, data, err := ws.Read(ctx)
		if err != nil {
			return nil
		}
		if _, err := conn.Write(data); err != nil {
			return nil
		}
	}
}

// containerCpCmd copies files between this machine and a container (with the
// tar of its image, as most have).
func containerCpCmd(k resource.Kind) *cobra.Command {
	var which string
	cmd := &cobra.Command{
		Use:   "cp SRC DST",
		Short: "Copy files between this machine and a container (NAME:PATH on its side)",
		Long: `Copies a file or folder into a container or out of it. Its side is
NAME:PATH. It uses tar inside the container (most images have it). Files outside
its volumes are lost when it is replaced: keep data in a volume (capi volume cp).`,
		Example: fmt.Sprintf("  %s cp api:/app/config.json .\n  %s cp ./fixtures api:/tmp/fixtures", resource.Command(k.Name), resource.Command(k.Name)),
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			q := ""
			if which != "" {
				q = "?copy=" + url.QueryEscape(which)
			}
			src, dst := args[0], args[1]
			sName, sPath, sRemote := remoteRef(src)
			dName, dPath, dRemote := remoteRef(dst)
			switch {
			case sRemote && !dRemote:
				execPath := strings.TrimPrefix(c.resourcePath(k.Name, sName, "exec"), c.ws("")) + q
				dir, base := path.Split(path.Clean(sPath))
				if dir == "" {
					dir = "."
				}
				pr, pw := io.Pipe()
				unpacked := make(chan error, 1)
				go func() {
					err := untar(pr, dst)
					if err == nil {
						_, err = io.Copy(io.Discard, pr) // what pads an archive
					}
					pr.CloseWithError(err)
					unpacked <- err
				}()
				var errOut bytes.Buffer
				code, err := c.command(cmd.Context(), execPath, map[string]any{"cmd": []string{"tar", "cf", "-", "-C", dir, base}}, nil, pw, &errOut)
				pw.Close()
				uerr := <-unpacked
				if err == nil && code != 0 {
					err = fmt.Errorf("copy failed: %s", strings.TrimSpace(errOut.String()))
				}
				return cmp.Or(err, uerr)
			case dRemote && !sRemote:
				if _, err := os.Lstat(src); err != nil {
					return err
				}
				execPath := strings.TrimPrefix(c.resourcePath(k.Name, dName, "exec"), c.ws("")) + q
				pr, pw := io.Pipe()
				go func() { pw.CloseWithError(tarPath(src, pw)) }()
				defer pr.Close()
				var errOut bytes.Buffer
				code, err := c.command(cmd.Context(), execPath, map[string]any{"cmd": []string{"sh", "-c", `mkdir -p "$1" && tar xf - -C "$1"`, "sh", dPath}}, pr, io.Discard, &errOut)
				if err != nil {
					return err
				}
				if code != 0 {
					return fmt.Errorf("copy failed: %s", strings.TrimSpace(errOut.String()))
				}
				return nil
			}
			return errors.New("one side is NAME:PATH in the container, the other a path here")
		},
	}
	cmd.Flags().StringVar(&which, "copy", "", "this copy (default: the first ready one)")
	return cmd
}

// remoteRef splits NAME:PATH (a local path has no colon before a slash).
func remoteRef(s string) (name, p string, ok bool) {
	name, p, ok = strings.Cut(s, ":")
	if !ok || name == "" || strings.ContainsAny(name, `/\`) || p == "" {
		return "", "", false
	}
	return name, p, true
}

// tarPath writes a file or a folder (by its own name) as a tar archive.
func tarPath(src string, w io.Writer) error {
	if _, err := os.Lstat(src); err != nil {
		return err
	}
	tw := tar.NewWriter(w)
	base := filepath.Dir(filepath.Clean(src))
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		link := ""
		if fi.Mode()&fs.ModeSymlink != 0 {
			if link, err = os.Readlink(p); err != nil {
				return err
			}
		}
		hdr, err := tar.FileInfoHeader(fi, link)
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(base, p)
		hdr.Name = filepath.ToSlash(rel)
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if fi.Mode().IsRegular() {
			f, err := os.Open(p)
			if err != nil {
				return err
			}
			defer f.Close()
			if _, err := io.Copy(tw, f); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return tw.Close()
}

// untar writes an archive from a copy into dst: a folder that exists gets
// the entries inside it; otherwise a single file is written as dst.
func untar(r io.Reader, dst string) error {
	tr := tar.NewReader(r)
	into := false
	if fi, err := os.Stat(dst); err == nil && fi.IsDir() {
		into = true
	}
	first := true
	root := ""
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := path.Clean(hdr.Name)
		if name == ".." || strings.HasPrefix(name, "../") || path.IsAbs(name) {
			return fmt.Errorf("the archive has an unsafe path %q", hdr.Name)
		}
		if first {
			root = strings.SplitN(name, "/", 2)[0]
			first = false
		}
		target := filepath.Join(dst, filepath.FromSlash(name))
		if !into {
			// dst is the new name of the copied file or folder.
			rest := strings.TrimPrefix(strings.TrimPrefix(name, root), "/")
			target = filepath.Join(dst, filepath.FromSlash(rest))
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(hdr.Mode).Perm())
			if err != nil {
				return err
			}
			_, err = io.Copy(f, tr)
			if err = errors.Join(err, f.Close()); err != nil {
				return err
			}
		}
	}
}

// --- files of any kind --------------------------------------------------------

// isResourceFile tells whether a YAML document is an infrastructure
// resource (it starts with kind:).
func isResourceFile(data []byte) bool {
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if l == "" || strings.HasPrefix(l, "#") || l == "---" {
			continue
		}
		if v, ok := strings.CutPrefix(l, "kind:"); ok {
			kind := strings.Trim(strings.TrimSpace(v), `"'`)
			// One of a kind of before too: it is told how to write it now.
			return resource.KindOf(kind) != nil || resource.Gone(kind) != ""
		}
		if strings.HasPrefix(l, "apiVersion:") {
			continue
		}
		return false
	}
	return false
}
