package ctl

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// InfraCommand builds `capi infra`: the containers, images and volumes
// of the server, from the terminal. It uses the login of `capi`.
func InfraCommand(annotations map[string]string) *cobra.Command {
	root := &cobra.Command{
		Use:   "infra",
		Short: "Manage the server's applications, routes, jobs, containers, images, volumes and networks",
		Long: `Manage the infrastructure of an capivaraflow workspace (applications, routes,
jobs) and the server's containers, images and volumes, like a container tool
would, through the server's API. It uses the login of "capi login"
(or CAPIVARAFLOW_SERVER and CAPIVARAFLOW_TOKEN).

Applications, routes, jobs and images can also be kept as YAML files:
"capi infra apply -f FILE", "capi infra export" and
"capi explain application".`,
		Example: `  capi infra apps
  capi infra apps status web --wait
  capi infra apps top
  capi infra jobs run backup --wait
  capi infra apply -f web.yaml
  capi infra containers
  capi infra containers logs web-1a2b
  capi infra images build -t video-tools ./video
  capi infra images pull python:3.12-slim
  capi infra images prune
  capi infra volumes
  capi infra networks`,
		Annotations:  annotations,
		SilenceUsage: true,
	}
	root.AddCommand(containersCmd(), imagesCmd(), volumesCmd(), networksCmd())
	root.AddCommand(resourceCommands()...)
	return root
}

// --- containers ---------------------------------------------------------------

type containerInfo struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Image      string            `json:"image"`
	State      string            `json:"state"`
	ExitCode   int               `json:"exitCode"`
	CreatedAt  time.Time         `json:"createdAt"`
	StartedAt  *time.Time        `json:"startedAt"`
	Labels     map[string]string `json:"labels"`
	Network    string            `json:"network"`
	Note       string            `json:"note"`
	FinishedAt *time.Time        `json:"finishedAt"`
}

func containersCmd() *cobra.Command {
	var output string
	var all bool
	cmd := &cobra.Command{
		Use:     "containers",
		Aliases: []string{"container", "ps"},
		Short:   "List containers (applications, jobs, code steps)",
		Example: `  capi infra containers
  capi infra containers --all -o json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			var list []containerInfo
			if err := c.Do(cmd.Context(), "GET", c.ws("/containers"), nil, &list); err != nil {
				return err
			}
			if !all {
				kept := list[:0]
				for _, ct := range list {
					if ct.State == "running" {
						kept = append(kept, ct)
					}
				}
				list = kept
			}
			return render(output, list, func(t *table) {
				t.head("NAME", "IMAGE", "STATE", "FOR", "STARTED")
				for _, ct := range list {
					state := ct.State
					if state == "exited" {
						state = fmt.Sprintf("exited (%d)", ct.ExitCode)
					}
					started := time.Time{}
					if ct.StartedAt != nil {
						started = *ct.StartedAt
					}
					t.row(ct.Name, ct.Image, state, ownerOf(ct), ago(started))
				}
			})
		},
	}
	cmd.Flags().BoolVarP(&all, "all", "a", false, "also stopped containers")
	cmd.Flags().StringVarP(&output, "output", "o", "table", "table, json or yaml")
	cmd.AddCommand(containerLogsCmd(), containerExecCmd(), containerActionCmd("stop"), containerActionCmd("start"), containerRemoveCmd(), topCmd(false))
	return cmd
}

// ownerOf says what a container belongs to, from its labels. Application
// and job containers are named NAME-SUFFIX after their owner.
func ownerOf(ct containerInfo) string {
	owner := ct.Name
	if i := strings.LastIndex(owner, "-"); i > 0 {
		owner = owner[:i]
	}
	switch {
	case ct.Labels["io.capivaraflow.service"] != "":
		return "application " + owner
	case ct.Labels[labelJob] != "":
		return "job " + owner
	case ct.Labels["io.capivaraflow.workflow"] != "":
		return "workflow"
	}
	return "-"
}

func containerLogsCmd() *cobra.Command {
	var tail int
	cmd := &cobra.Command{
		Use:     "logs CONTAINER",
		Short:   "Show what a container wrote",
		Example: `  capi infra containers logs web-1a2b --tail 50`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			var lines []struct {
				Stream string `json:"stream"`
				Text   string `json:"text"`
			}
			if err := c.Do(cmd.Context(), "GET", c.ws(fmt.Sprintf("/containers/%s/logs?tail=%d", url.PathEscape(args[0]), tail)), nil, &lines); err != nil {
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
		},
	}
	cmd.Flags().IntVar(&tail, "tail", 300, "how many of the last lines")
	return cmd
}

func containerExecCmd() *cobra.Command {
	var env []string
	var workDir, user string
	var tty, interactive bool
	cmd := &cobra.Command{
		Use:   "exec CONTAINER -- COMMAND [ARGS...]",
		Short: "Run a command inside a running container",
		Long: `Run a command inside a running container, in its files and network, and
print what it writes. The command exits with the command's exit code. Input
piped to capivaraflow is passed to the command. With -it the command gets a
terminal joined to this one, as a shell or an editor needs (keys go as they
are typed; closed after 30 minutes with nothing typed).`,
		Example: `  capi infra containers exec web-1a2b -- ls -la /app
  capi infra containers exec db-9f3c -u postgres -- psql -c 'select 1'
  echo 'print(1+1)' | capi infra containers exec tools-1 -- python3 -
  capi infra containers exec -it web-1a2b -- sh`,
		Args: cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			if tty {
				if workDir != "" || len(env) > 0 {
					return errors.New("-t does not take --workdir or --env; set them in the shell")
				}
				code, err := c.terminal(cmd.Context(), args[0], args[1:], user)
				if err != nil {
					return err
				}
				if code != 0 {
					os.Exit(code)
				}
				return nil
			}
			body := map[string]any{"cmd": args[1:], "workDir": workDir, "user": user}
			if len(env) > 0 {
				m := map[string]string{}
				for _, kv := range env {
					k, v, _ := strings.Cut(kv, "=")
					m[k] = v
				}
				body["env"] = m
			}
			if fi, err := os.Stdin.Stat(); err == nil && fi.Mode()&os.ModeCharDevice == 0 {
				data, err := io.ReadAll(io.LimitReader(os.Stdin, 16<<20))
				if err != nil {
					return err
				}
				body["stdin"] = string(data)
			}
			raw, _ := json.Marshal(body)
			resp, err := c.Stream(cmd.Context(), "POST", c.ws("/containers/"+url.PathEscape(args[0])+"/exec"), strings.NewReader(string(raw)), "application/json")
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			dec := json.NewDecoder(resp.Body)
			for {
				var ev struct {
					Stream   string `json:"stream"`
					Text     string `json:"text"`
					ExitCode *int   `json:"exitCode"`
					Error    string `json:"error"`
				}
				if err := dec.Decode(&ev); err != nil {
					return errors.New("the connection ended before the command did")
				}
				switch {
				case ev.Error != "":
					return errors.New(ev.Error)
				case ev.ExitCode != nil:
					if *ev.ExitCode != 0 {
						os.Exit(*ev.ExitCode)
					}
					return nil
				case ev.Stream == "stderr":
					fmt.Fprint(os.Stderr, ev.Text)
				default:
					fmt.Fprint(os.Stdout, ev.Text)
				}
			}
		},
	}
	cmd.Flags().StringArrayVarP(&env, "env", "e", nil, "environment variable, KEY=VALUE (repeatable)")
	cmd.Flags().StringVarP(&workDir, "workdir", "w", "", "folder to run in (default: the container's)")
	cmd.Flags().StringVarP(&user, "user", "u", "", "user to run as (default: the container's; root, a name or uid[:gid])")
	cmd.Flags().BoolVarP(&tty, "tty", "t", false, "give the command a terminal joined to this one")
	cmd.Flags().BoolVarP(&interactive, "interactive", "i", false, "keep input open (implied by -t; here so that -it works)")
	return cmd
}

func containerActionCmd(action string) *cobra.Command {
	return &cobra.Command{
		Use:   action + " CONTAINER",
		Short: map[string]string{"stop": "Stop a container", "start": "Start a stopped container"}[action],
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			if err := c.Do(cmd.Context(), "POST", c.ws("/containers/"+url.PathEscape(args[0])+"/"+action), nil, nil); err != nil {
				return err
			}
			fmt.Println(args[0], map[string]string{"stop": "stopped", "start": "started"}[action])
			return nil
		},
	}
}

func containerRemoveCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "rm CONTAINER",
		Aliases: []string{"remove"},
		Short:   "Remove a container (applications start a new one)",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			if err := c.Do(cmd.Context(), "DELETE", c.ws("/containers/"+url.PathEscape(args[0])), nil, nil); err != nil {
				return err
			}
			fmt.Println(args[0], "removed")
			return nil
		},
	}
}

// --- images ---------------------------------------------------------------

type imageInfo struct {
	ID      string    `json:"id"`
	Tags    []string  `json:"tags"`
	SizeMB  float64   `json:"sizeMb"`
	Created time.Time `json:"created"`
}

type imageBuild struct {
	Name    string     `json:"name"`
	Status  string     `json:"status"`
	ImageID string     `json:"imageId"`
	BuiltAt *time.Time `json:"builtAt"`
	Error   string     `json:"error"`
	Log     string     `json:"log"`
	Steps   int        `json:"steps"`
	Cached  int        `json:"cached"`
}

func imagesCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:     "images",
		Aliases: []string{"image"},
		Short:   "List the server's images; pull, build and remove them",
		Long: `List the images this workspace may use. The server keeps one store, but an
image pulled with a registry login or built by another workspace is theirs
(instance administrators see every image).

Images capivaraflow builds are named local/NAME and can be kept as definitions
(see "capi explain image"); "images builds" lists those.`,
		Example: `  capi infra images
  capi infra images build -t video-tools ./video
  capi infra images builds`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			var list []imageInfo
			if err := c.Do(cmd.Context(), "GET", c.ws("/images"), nil, &list); err != nil {
				return err
			}
			return render(output, list, func(t *table) {
				t.head("IMAGE", "ID", "SIZE", "CREATED")
				for _, im := range list {
					tag := "<none>"
					if len(im.Tags) > 0 {
						tag = strings.Join(im.Tags, ", ")
					}
					t.row(tag, shortID(im.ID), fmt.Sprintf("%.0f MB", im.SizeMB), ago(im.Created))
				}
			})
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "table", "table, json or yaml")
	cmd.AddCommand(imagePullCmd(), imageRemoveCmd(), imagePruneCmd(), imageBuildCmd(), imageBuildsCmd(), imageRebuildCmd(),
		imageStopBuildCmd(), imageRemoveBuildCmd())
	return cmd
}

func shortID(id string) string {
	id = strings.TrimPrefix(id, "sha256:")
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

func imagePullCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "pull IMAGE",
		Short:   "Download an image from its registry",
		Example: `  capi infra images pull python:3.12-slim`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			resp, err := c.Stream(cmd.Context(), "POST", c.ws("/images/pull"), strings.NewReader(fmt.Sprintf(`{"image":%q}`, args[0])), "application/json")
			if err != nil {
				return err
			}
			resp.Body.Close()
			fmt.Println(args[0], "pulled")
			return nil
		},
	}
}

func imageRemoveCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "rm IMAGE",
		Aliases: []string{"remove"},
		Short:   "Remove an image from the server (instance administrators)",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			if err := c.Do(cmd.Context(), "DELETE", c.ws("/images?image="+url.QueryEscape(args[0])), nil, nil); err != nil {
				return err
			}
			fmt.Println(args[0], "removed")
			return nil
		},
	}
}

func imageBuildCmd() *cobra.Command {
	var tag, file, recipe string
	var buildArgs []string
	var noCache bool
	cmd := &cobra.Command{
		Use:   "build -t NAME [FOLDER]",
		Short: "Build an image from a folder with a Dockerfile or a recipe",
		Long: `Build an image on the server from a folder of this machine (the build
context, sent as an archive). The folder needs a Dockerfile, or pass one with
-f; --recipe takes capivaraflow's YAML recipe instead (see "capi explain
image"). The image is named local/NAME; applications and jobs use it so.

A .dockerignore in the folder leaves out the files it lists.`,
		Example: `  capi infra images build -t video-tools ./video
  capi infra images build -t api -f deploy/Dockerfile --build-arg VERSION=1.2 .
  capi infra images build -t tools --recipe tools.yaml`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if tag == "" {
				return errors.New("name the image with -t NAME")
			}
			tag = strings.TrimSuffix(strings.TrimPrefix(tag, "local/"), ":latest")
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			fields := map[string]string{"name": tag}
			switch {
			case recipe != "":
				data, err := os.ReadFile(recipe)
				if err != nil {
					return err
				}
				fields["recipe"] = string(data)
			default:
				if file == "" {
					file = filepath.Join(dir, "Dockerfile")
				}
				data, err := os.ReadFile(file)
				if err != nil {
					return fmt.Errorf("no Dockerfile: %w (pass -f FILE or --recipe FILE)", err)
				}
				fields["dockerfile"] = string(data)
			}
			if len(buildArgs) > 0 {
				m := map[string]string{}
				for _, a := range buildArgs {
					k, v, ok := strings.Cut(a, "=")
					if !ok {
						v = os.Getenv(k)
					}
					m[k] = v
				}
				raw, _ := json.Marshal(m)
				fields["args"] = string(raw)
			}
			if noCache {
				fields["nocache"] = "1"
			}
			c, err := connect()
			if err != nil {
				return err
			}
			return c.Build(cmd.Context(), dir, recipe == "" || len(args) == 1, fields, os.Stdout)
		},
	}
	cmd.Flags().StringVarP(&tag, "tag", "t", "", "image name (becomes local/NAME)")
	cmd.Flags().StringVarP(&file, "file", "f", "", "Dockerfile (default: FOLDER/Dockerfile)")
	cmd.Flags().StringVar(&recipe, "recipe", "", "capivaraflow YAML recipe instead of a Dockerfile")
	cmd.Flags().StringArrayVar(&buildArgs, "build-arg", nil, "ARG value, KEY=VALUE (repeatable)")
	cmd.Flags().BoolVar(&noCache, "no-cache", false, "run every step again")
	return cmd
}

// Build sends a folder as build context with the form fields of
// POST /images/build (name, dockerfile or recipe, args, nocache) and writes
// the build's output to out as it goes.
func (c *Client) Build(ctx context.Context, dir string, withContext bool, fields map[string]string, out io.Writer) error {
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		err := func() error {
			for k, v := range fields {
				if err := mw.WriteField(k, v); err != nil {
					return err
				}
			}
			if withContext {
				part, err := mw.CreateFormFile("context", "context.tar.gz")
				if err != nil {
					return err
				}
				if err := tarDir(dir, part); err != nil {
					return err
				}
			}
			return mw.Close()
		}()
		pw.CloseWithError(err)
	}()
	resp, err := c.Stream(ctx, "POST", c.ws("/images/build"), pr, mw.FormDataContentType())
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if rest, ok := strings.CutPrefix(line, "result: "); ok {
			if msg, failed := strings.CutPrefix(rest, "error "); failed {
				return errors.New(msg)
			}
			return nil // the build's last line already said what was built
		}
		fmt.Fprintln(out, line)
	}
	if err := sc.Err(); err != nil {
		return err
	}
	return errors.New("the build ended without a result (see the server log)")
}

// tarDir writes a folder as a gzip tar, leaving out what .dockerignore lists
// and .git.
func tarDir(dir string, w io.Writer) error {
	ignore := readIgnore(filepath.Join(dir, ".dockerignore"))
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil || rel == "." {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == ".git" || ignored(ignore, rel) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		link := ""
		if info.Mode()&fs.ModeSymlink != 0 {
			if link, err = os.Readlink(p); err != nil {
				return err
			}
		}
		hdr, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return nil // sockets and the like are left out
		}
		hdr.Name, hdr.Uid, hdr.Gid, hdr.Uname, hdr.Gname = rel, 0, 0, "", ""
		if d.IsDir() {
			hdr.Name += "/"
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			f, err := os.Open(p)
			if err != nil {
				return err
			}
			_, err = io.Copy(tw, f)
			f.Close()
			return err
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

func readIgnore(file string) []string {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var out []string
	for _, l := range strings.Split(string(data), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") || strings.HasPrefix(l, "!") {
			continue
		}
		out = append(out, strings.Trim(filepath.ToSlash(l), "/"))
	}
	return out
}

// ignored matches a path, or any folder above it, against the patterns.
func ignored(patterns []string, rel string) bool {
	for _, pat := range patterns {
		for p := rel; p != "." && p != ""; p = filepath.ToSlash(filepath.Dir(p)) {
			if ok, _ := filepath.Match(pat, p); ok {
				return true
			}
			if pat == "**" || strings.HasPrefix(pat, "**/") && func() bool { ok, _ := filepath.Match(strings.TrimPrefix(pat, "**/"), filepath.Base(p)); return ok }() {
				return true
			}
		}
	}
	return false
}

func imageBuildsCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "builds [NAME]",
		Short: "Show the image definitions of this workspace, or one with its last build log",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			if len(args) == 1 {
				var b imageBuild
				if err := c.Do(cmd.Context(), "GET", c.ws("/image-builds/"+url.PathEscape(args[0])), nil, &b); err != nil {
					return err
				}
				if output != "table" {
					return render(output, b, nil)
				}
				fmt.Printf("local/%s: %s", b.Name, b.Status)
				if b.Steps > 0 {
					fmt.Printf(" (%d steps, %d from cache)", b.Steps, b.Cached)
				}
				fmt.Println()
				if b.Error != "" {
					fmt.Println("error:", b.Error)
				}
				if b.Log != "" {
					fmt.Println()
					fmt.Print(b.Log)
				}
				return nil
			}
			var list []imageBuild
			if err := c.Do(cmd.Context(), "GET", c.ws("/image-builds"), nil, &list); err != nil {
				return err
			}
			return render(output, list, func(t *table) {
				t.head("IMAGE", "STATUS", "BUILT", "ID")
				for _, b := range list {
					built := time.Time{}
					if b.BuiltAt != nil {
						built = *b.BuiltAt
					}
					t.row("local/"+b.Name, b.Status, ago(built), shortID(b.ImageID))
				}
			})
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "table", "table, json or yaml")
	return cmd
}

func imageRebuildCmd() *cobra.Command {
	var noCache bool
	cmd := &cobra.Command{
		Use:   "rebuild NAME",
		Short: "Build an image definition again, in the background",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			q := ""
			if noCache {
				q = "?nocache=1"
			}
			if err := c.Do(cmd.Context(), "POST", c.ws("/image-builds/"+url.PathEscape(args[0])+"/build"+q), nil, nil); err != nil {
				return err
			}
			fmt.Printf("building local/%s; follow it with: capi infra images builds %s\n", args[0], args[0])
			return nil
		},
	}
	cmd.Flags().BoolVar(&noCache, "no-cache", false, "run every step again")
	return cmd
}

// --- volumes ---------------------------------------------------------------

func volumesCmd() *cobra.Command {
	var output, projectName string
	cmd := &cobra.Command{
		Use:     "volumes",
		Aliases: []string{"volume"},
		Short:   "List this workspace's volumes and what uses them; copy files in and out",
		Long: `List this workspace's volumes, their size and the applications and jobs that
mount them. With the built-in container engine, files go in and out of a
volume from here too: "files" lists them, "cp" copies them either way (folders
included) and "rm" deletes them. A path in a volume is written VOLUME:PATH.`,
		Example: `  capi infra volumes
  capi infra volumes --project "Web shop"
  capi infra volumes move assets --project "Web shop"
  capi infra volumes files assets chars
  capi infra volumes cp ./hero.yaml assets:chars/hero.yaml
  capi infra volumes cp ./backgrounds assets:
  capi infra volumes cp renders:out ./out
  capi infra volumes rm assets:chars/old.yaml
  capi infra volumes rm renders:tmp -r
  capi infra volumes rm renders`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			var list []struct {
				Name      string   `json:"name"`
				SizeMB    float64  `json:"sizeMb"`
				UsedBy    []string `json:"usedBy"`
				ProjectID string   `json:"projectId"`
			}
			if err := c.Do(cmd.Context(), "GET", c.ws("/volumes"+projectQuery(projectName)), nil, &list); err != nil {
				return err
			}
			projectOf, err := c.projectNamer(cmd.Context())
			if err != nil {
				return err
			}
			return render(output, list, func(t *table) {
				t.head("VOLUME", "PROJECT", "SIZE", "USED BY")
				for _, v := range list {
					size := "-"
					if v.SizeMB >= 0 {
						size = fmt.Sprintf("%.1f MB", v.SizeMB)
					}
					used := strings.Join(v.UsedBy, ", ")
					if used == "" {
						used = "-"
					}
					t.row(v.Name, projectOf(v.ProjectID), size, used)
				}
			})
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "table", "table, json or yaml")
	projectFlag(cmd, &projectName, "volumes")
	cmd.AddCommand(volumeFilesCmd(), volumeCpCmd(), volumeRmCmd(), infraMoveCmd("volume", "/volumes"))
	return cmd
}

// --- networks ---------------------------------------------------------------

func networksCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:     "networks",
		Aliases: []string{"network"},
		Short:   "Show this workspace's networks and the addresses of its containers",
		Long: `Show the networks of this workspace. Applications and jobs on the
"private" network share the workspace's network: they reach the internet, and
each other by name (an application by its name, any copy of it).`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			var list []struct {
				Name       string `json:"name"`
				Subnet     string `json:"subnet"`
				Containers []struct {
					Name  string `json:"name"`
					IP    string `json:"ip"`
					State string `json:"state"`
				} `json:"containers"`
			}
			if err := c.Do(cmd.Context(), "GET", c.ws("/networks"), nil, &list); err != nil {
				return err
			}
			return render(output, list, func(t *table) {
				t.head("NETWORK", "SUBNET", "CONTAINER", "ADDRESS", "STATE")
				for _, nw := range list {
					sub := nw.Subnet
					if sub == "" {
						sub = "-"
					}
					if len(nw.Containers) == 0 {
						t.row(nw.Name, sub, "-", "-", "-")
					}
					for _, ct := range nw.Containers {
						ip := ct.IP
						if ip == "" || ct.State != "running" {
							ip = "-"
						}
						t.row(nw.Name, sub, ct.Name, ip, ct.State)
					}
				}
			})
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "table", "table, json or yaml")
	return cmd
}
