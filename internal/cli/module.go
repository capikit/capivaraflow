package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"capivaraflow/internal/app"
	"capivaraflow/internal/ctl"
	"capivaraflow/internal/modules"
	official "capivaraflow/modules"
)

// moduleCmd is "capi module": for whoever writes a module. It works on files
// of this machine, without a server; the modules of a server are "capi admin
// module".
func moduleCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "module",
		GroupID: ctl.GroupFiles,
		Short:   "Write a module: start one from an example, check it (files here, no server needed)",
		Long: `A module adds steps to capivaraflow for one tool: a folder with a module.yaml,
and scripts when a request is not enough. These commands work on files of this
machine and need no server. To see the modules of a server: capi admin module.`,
		Example: `  capi module new tickets
  capi module check ./tickets`,
		Annotations:  map[string]string{noConfig: "1"},
		SilenceUsage: true,
	}
	cmd.AddCommand(moduleNewCmd(), moduleCheckCmd())
	return cmd
}

func moduleNewCmd() *cobra.Command {
	var name string
	var script bool
	cmd := &cobra.Command{
		Use:   "new MODULE",
		Short: "Create a folder with an example module that already works",
		Long: `Creates the folder MODULE here, with a module.yaml that already works: its step
reads a repository from GitHub, without an account. Change it into what you need.

To try it, copy the folder into the modules folder of a server's data folder: it is
loaded within seconds, and again each time you save.`,
		Example: `  capi module new tickets
  capi module new tickets --name "Tickets of the shop" --script`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := args[0]
			if !modules.ValidID(id) {
				return fmt.Errorf("%q: a module's name has 2 to 40 lowercase letters, digits or dashes, and starts with a letter", id)
			}
			if name == "" {
				name = strings.ToUpper(id[:1]) + strings.ReplaceAll(id[1:], "-", " ")
			}
			if err := os.Mkdir(id, 0o755); err != nil {
				if errors.Is(err, os.ErrExist) {
					return fmt.Errorf("there is already something called %s here; nothing was changed", id)
				}
				return err
			}
			for file, text := range newModule(id, name, script) {
				if err := os.WriteFile(filepath.Join(id, file), []byte(text), 0o644); err != nil {
					return err
				}
			}
			if _, err := checkModule(id); err != nil {
				// Only the name can be wrong in the example: leave nothing behind.
				_ = os.RemoveAll(id)
				return err
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "Created %s.\n", filepath.Join(id, "module.yaml"))
			if script {
				fmt.Fprintf(out, "Created %s.\n", filepath.Join(id, "summary.js"))
			}
			fmt.Fprintf(out, "Change it, then check it with: capi module check ./%s\n", id)
			return nil
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "the name people read (default: made from MODULE)")
	cmd.Flags().BoolVar(&script, "script", false, "also a step that runs a JavaScript file")
	return cmd
}

func checkModule(dir string) (modules.Report, error) {
	own := app.OwnNames()
	for _, id := range official.Older {
		own[id] = true
	}
	return modules.CheckDir(dir, func(id string) bool { return own[id] }, official.Versions)
}

func moduleCheckCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "check [FOLDER]",
		Short: "Check a module's folder and say what it reaches, without installing it",
		Long: `Checks the folder (this one, without FOLDER) as installing it would: module.yaml,
scripts, logo, translations and names already taken. Then it says what the module
reaches and adds. Nothing is run or sent. It exits with an error when something is
wrong, so it can be a step of a CI job.`,
		Example: `  capi module check ./tickets
  capi module check ./tickets -o json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			if output != "" && output != "json" {
				return errors.New("-o takes json")
			}
			r, err := checkModule(dir)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if output == "json" {
				enc := json.NewEncoder(out)
				enc.SetIndent("", "  ")
				return enc.Encode(r)
			}
			fmt.Fprintf(out, "%s %s (%s): no problems found.\n\n", r.Name, r.Version, r.Module)
			hosts := strings.Join(r.Hosts, ", ")
			if r.OwnServer {
				hosts = strings.TrimPrefix(hosts+", the server written in its connection", ", ")
			}
			fmt.Fprintf(out, "Reaches:      %s\n", hosts)
			conns := strings.Join(r.Credentials, ", ")
			if conns == "" {
				conns = "none"
			}
			fmt.Fprintf(out, "Connections:  %s\n\n", conns)
			w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
			fmt.Fprintln(w, "STEP\tNAME\tRISK\tCONNECTION\tSCRIPT")
			for _, s := range r.Steps {
				risk := string(s.Risk)
				if s.Trigger {
					risk = "trigger"
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", s.Type, s.Name, risk, orDash(s.Connection), orDash(s.Script))
			}
			if err := w.Flush(); err != nil {
				return err
			}
			if len(r.Untranslated) > 0 {
				fmt.Fprintln(out)
			}
			locales := make([]string, 0, len(r.Untranslated))
			for l := range r.Untranslated {
				locales = append(locales, l)
			}
			sort.Strings(locales)
			for _, l := range locales {
				fmt.Fprintf(out, "Not translated to %s: %d texts, shown in English (locales/%s.json).\n", l, r.Untranslated[l], l)
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "", "json, for a program to read")
	return cmd
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// newModule is the example a new module starts from.
func newModule(id, name string, script bool) map[string]string {
	quoted, _ := json.Marshal(name) // JSON text is YAML text
	y := `# A module of capivaraflow. Check it with: capi module check
module: ` + id + `          # the same name as this folder
version: 0.1.0
name: ` + string(quoted) + `
description: What this module is for, in one sentence.
icon: puzzle

# The only addresses its steps may call.
hosts: [api.github.com]

# A service that asks for a key: people save it once, as a connection. Take the #
# off, and give the step "credential: account" and the header below.
# credentials:
#   - name: account
#     displayName: ` + strings.Trim(string(quoted), `"`) + ` account
#     fields:
#       - {name: token, label: Token, type: string, secret: true, required: true}

nodes:
  - type: repository
    displayName: Get a repository
    description: The name, description and stars of a public GitHub repository.
    risk: read              # read, write or destructive
    # credential: account
    params:
      - {name: repo, label: Repository, type: string, required: true, placeholder: owner/name}
    request:
      method: GET
      url: "https://api.github.com/repos/{{ params.repo }}"
      # headers: {Authorization: "Bearer {{ credential.token }}"}
      output: "{{ { name: response.body.full_name, about: response.body.description, stars: response.body.stargazers_count } }}"
`
	files := map[string]string{}
	if script {
		y += `
  # A step that needs more than one request, or logic: a JavaScript file.
  - type: summary
    displayName: Summarize a repository
    description: A repository and its latest release.
    risk: read
    params:
      - {name: repo, label: Repository, type: string, required: true, placeholder: owner/name}
    script: summary.js
`
		files["summary.js"] = `// Runs once for each item. input.params holds the step's settings and
// input.credential its connection; what it returns goes to the next step.
function execute(input) {
  var api = 'https://api.github.com/repos/' + input.params.repo;
  var repo = http.request({ method: 'GET', url: api });
  if (repo.status >= 400) throw new Error('GitHub answered ' + repo.status);
  var release = http.request({ method: 'GET', url: api + '/releases/latest' });
  return { name: repo.body.full_name, release: release.status === 200 ? release.body.tag_name : null };
}
`
	}
	files["module.yaml"] = y
	return files
}
