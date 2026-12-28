package native

import (
	"archive/tar"
	"capivaraflow/internal/netguard"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/oci"
)

// Limits of one fetched repository.
const (
	fetchMaxBytes = 2 << 30
	fetchMaxFiles = 200000
)

// archiveRequest builds the request for a repository's files at ref, the
// way each git host serves them. repo is the repository's address (as in
// the browser or as cloned over HTTPS).
func archiveRequest(provider, repo, ref, token string) (*http.Request, error) {
	u, err := url.Parse(strings.TrimSpace(repo))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, errors.New("the repository is an https:// address, like https://github.com/owner/name")
	}
	name := strings.Trim(strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git"), "/")
	if name == "" || !strings.Contains(name, "/") {
		return nil, errors.New("the repository address needs the owner and the name, like https://github.com/owner/name")
	}
	if ref = strings.TrimSpace(ref); ref == "" {
		return nil, errors.New("set the commit, branch or tag to get")
	}
	host := strings.ToLower(u.Hostname())
	if provider == "" || provider == "auto" {
		switch {
		case host == "github.com":
			provider = "github"
		case strings.Contains(host, "gitlab"):
			provider = "gitlab"
		case strings.Contains(host, "gitea") || strings.Contains(host, "forgejo") || host == "codeberg.org":
			provider = "gitea"
		default:
			return nil, fmt.Errorf("choose the git host of %s (GitHub, GitLab, Gitea or Forgejo)", u.Host)
		}
	}
	base := u.Scheme + "://" + u.Host
	var target string
	h := http.Header{}
	switch provider {
	case "github":
		api := base + "/api/v3" // GitHub Enterprise Server
		if host == "github.com" {
			api = "https://api.github.com"
		}
		target = api + "/repos/" + name + "/tarball/" + url.PathEscape(ref)
		h.Set("Accept", "application/vnd.github+json")
		if token != "" {
			h.Set("Authorization", "Bearer "+token)
		}
	case "gitlab":
		target = base + "/api/v4/projects/" + url.PathEscape(name) + "/repository/archive.tar.gz?sha=" + url.QueryEscape(ref)
		if token != "" {
			h.Set("PRIVATE-TOKEN", token)
		}
	case "gitea":
		target = base + "/api/v1/repos/" + name + "/archive/" + url.PathEscape(ref) + ".tar.gz"
		if token != "" {
			h.Set("Authorization", "token "+token)
		}
	default:
		return nil, errors.New("unknown git host: " + provider)
	}
	req, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header = h
	return req, nil
}

// unpackRepo writes a repository archive (tar.gz with one top folder) into
// dir, which it empties first. Everything stays inside dir: names are
// written through an os.Root, and links that point out of it are left out.
func unpackRepo(r io.Reader, dir string) (files int, size int64, err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return 0, 0, err
	}
	defer root.Close()
	old, err := os.ReadDir(dir)
	if err != nil {
		return 0, 0, err
	}
	for _, e := range old {
		if err := root.RemoveAll(e.Name()); err != nil {
			return 0, 0, err
		}
	}
	gz, err := gzip.NewReader(r)
	if err != nil {
		return 0, 0, errors.New("the git host did not answer with the repository's files")
	}
	tr := tar.NewReader(gz)
	for {
		hd, err := tr.Next()
		if err == io.EOF {
			return files, size, nil
		}
		if err != nil {
			return files, size, err
		}
		// Drop the archive's own top folder (name-commit/).
		name := path.Clean("/" + hd.Name)[1:]
		i := strings.IndexByte(name, '/')
		if i < 0 {
			continue
		}
		if name = name[i+1:]; name == "" {
			continue
		}
		if files++; files > fetchMaxFiles {
			return files, size, fmt.Errorf("the repository has more than %d files", fetchMaxFiles)
		}
		switch hd.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(name, 0o755); err != nil {
				return files, size, err
			}
		case tar.TypeReg:
			if size += hd.Size; size > fetchMaxBytes {
				return files, size, errors.New("the repository is larger than 2 GB")
			}
			if d := path.Dir(name); d != "." {
				if err := root.MkdirAll(d, 0o755); err != nil {
					return files, size, err
				}
			}
			mode := os.FileMode(0o644)
			if hd.Mode&0o111 != 0 {
				mode = 0o755
			}
			f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
			if err != nil {
				return files, size, err
			}
			_, err = io.Copy(f, io.LimitReader(tr, hd.Size))
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return files, size, err
			}
		case tar.TypeSymlink:
			// Only links that stay inside the repository.
			if path.IsAbs(hd.Linkname) || strings.HasPrefix(path.Clean(path.Join(path.Dir(name), hd.Linkname)), "..") {
				continue
			}
			if d := path.Dir(name); d != "." {
				if err := root.MkdirAll(d, 0o755); err != nil {
					return files, size, err
				}
			}
			_ = root.Symlink(hd.Linkname, name)
		}
	}
}

// volumes is what the built-in engine offers for files of a volume.
type volumeDirs interface {
	EnsureVolume(name string) (string, error)
}

// The Get the code node puts a repository's files, at one commit, in a
// folder of a volume, where an image build or a job reads them.
func gitFetch() nodes.Node {
	return define(nodes.Descriptor{
		Type: "git.fetch", DisplayName: "Get the code", Category: "infra", Icon: "git-branch", Risk: nodes.RiskWrite, Check: true,
		Description: "Downloads a repository's files at a commit, branch or tag into a folder of a volume, for an image build or a job to use.",
		Credentials: []string{"httpBearer"}, CredentialOptional: true,
		Params: []nodes.ParamSpec{
			{Name: "repository", Label: "Repository", Type: nodes.TString, Required: true, Default: "{{ $json.url }}", Placeholder: "https://github.com/owner/name"},
			{Name: "ref", Label: "Commit, branch or tag", Type: nodes.TString, Required: true, Default: "{{ $json.commit }}", Placeholder: "main"},
			{Name: "provider", Label: "Git host", Type: nodes.TOptions, Default: "auto", Options: []nodes.Option{
				{Value: "auto", Label: "Tell from the address"}, {Value: "github", Label: "GitHub"}, {Value: "gitlab", Label: "GitLab"}, {Value: "gitea", Label: "Gitea or Forgejo"}}},
			{Name: "volume", Label: "Volume", Type: nodes.TString, Required: true, Placeholder: "shop-src", NoExpr: true,
				Description: "Created when it does not exist."},
			{Name: "folder", Advanced: true, Label: "Folder in the volume", Type: nodes.TString, Default: "src",
				Description: "Emptied before the files are written, so it holds exactly that commit."},
		},
		AgentHints: `After trigger.git the defaults already point at the pushed commit. A private repository needs a Bearer token connection (an access token of the git host that can read it). ` +
			`Output: {"repository","ref","volume","folder","files","bytes"}. Next: infra.apply (the YAML files the repository brings), image.build (an image definition whose context is this volume and folder) or job.run (a job that mounts the volume).`,
	}, func(c nodes.Context) (nodes.Result, error) {
		out, err := perItem(c, 1, func(i int, _ domain.Item) ([]domain.Item, error) {
			repo, _ := c.String("repository", i)
			ref, _ := c.String("ref", i)
			provider, _ := c.String("provider", i)
			volume, _ := c.String("volume", i)
			folder, _ := c.String("folder", i)
			if volume = strings.TrimSpace(volume); volume == "" {
				return nil, errors.New("set the volume to put the code in")
			}
			if folder = strings.Trim(strings.TrimSpace(folder), "/"); folder == "" {
				folder = "src"
			}
			token := ""
			if _, cred, err := c.Credential(); err == nil && cred != nil {
				token, _ = cred["token"].(string)
			}
			req, err := archiveRequest(provider, repo, ref, token)
			if err != nil {
				return nil, err
			}
			item := domain.Item{"repository": repo, "ref": ref, "volume": volume, "folder": folder}
			if c.Check() {
				item["changed"], item["action"] = true, "fetch"
				return []domain.Item{item}, nil
			}
			eng, err := c.Containers()
			if err != nil {
				return nil, err
			}
			vols, ok := eng.(volumeDirs)
			if !ok {
				return nil, errors.New("getting code into a volume needs capivaraflow's built-in container engine")
			}
			refs, err := c.Volumes([]string{volume})
			if err != nil {
				return nil, err
			}
			vol, err := vols.EnsureVolume(refs[volume])
			if err != nil {
				return nil, err
			}
			dir, err := oci.SecureJoin(vol, folder)
			if err != nil {
				return nil, err
			}
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, err
			}
			ctx, cancel := context.WithTimeout(c.Ctx(), 10*time.Minute)
			defer cancel()
			res, err := netguard.Client(0).Do(req.WithContext(ctx)) // the git host comes from the step: through the outbound guard
			if err != nil {
				return nil, fmt.Errorf("could not reach the git host: %w", err)
			}
			defer res.Body.Close()
			switch {
			case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
				return nil, fmt.Errorf("the git host refused access to %s (%d): choose a connection with a token that can read it", repo, res.StatusCode)
			case res.StatusCode == http.StatusNotFound:
				return nil, fmt.Errorf("%s at %s was not found; a private repository answers this way without a token", repo, ref)
			case res.StatusCode != http.StatusOK:
				return nil, fmt.Errorf("the git host answered %d for %s", res.StatusCode, repo)
			}
			files, size, err := unpackRepo(res.Body, dir)
			if err != nil {
				return nil, err
			}
			item["files"], item["bytes"] = files, size
			c.Audit("git.fetch", repo, map[string]any{"ref": ref, "volume": volume, "folder": folder})
			return []domain.Item{item}, nil
		})
		return nodes.Main(out), err
	})
}

// The Build image node builds one of the workspace's images and waits.
func imageBuild() nodes.Node {
	return define(nodes.Descriptor{
		Type: "image.build", DisplayName: "Build image", Category: "infra", Icon: "hammer", Risk: nodes.RiskWrite, Check: true,
		Description: "Builds one of this workspace's images (defined on the Infrastructure page) and waits for the result.",
		Params: []nodes.ParamSpec{
			{Name: "image", Label: "Image", Type: nodes.TString, Required: true, Placeholder: "shop",
				Description: "The image's name, as on the Infrastructure page."},
			{Name: "noCache", Advanced: true, Label: "Build every step again", Type: nodes.TBoolean, Default: false},
			{Name: "failOnError", Advanced: true, Label: "Stop the workflow when the build fails", Type: nodes.TBoolean, Default: true},
		},
		AgentHints: `Builds an image definition, once however many items ask for it (create it with the infra tools or capi apply, kind: build; its context is a volume folder, e.g. where git.fetch put the code; context: {volume, path, dockerfile: Dockerfile} builds from the repository's own Dockerfile). ` +
			`Output: {"image","tag" (use it as an application's or job's image),"status":"ready|failed","imageId","cached","steps","output" (end of the build log),"error"}. ` +
			`To deploy what was built, follow with infra.action (restart the container that runs the tag, or roll it back).`,
	}, func(c nodes.Context) (nodes.Result, error) {
		images, err := c.Images()
		if err != nil {
			return nil, err
		}
		seen := asked{}
		out, err := perItem(c, 1, func(i int, _ domain.Item) ([]domain.Item, error) {
			name, _ := c.String("image", i)
			if name = strings.ToLower(strings.TrimSpace(name)); name == "" {
				return nil, errors.New("set the image's name")
			}
			if !seen.first(i, name) {
				return nil, nil
			}
			def, err := images.Image(c.Ctx(), c.WorkspaceID(), name)
			if errors.Is(err, domain.ErrNotFound) {
				return nil, fmt.Errorf("no image named %s in this workspace; create it on the Infrastructure page", name)
			}
			if err != nil {
				return nil, err
			}
			if c.Check() {
				return []domain.Item{{"image": def.Name, "tag": def.Tag(), "changed": true, "action": "build"}}, nil
			}
			noCache, _ := c.Bool("noCache", i)
			if _, err := images.StartBuild(c.Ctx(), c.WorkspaceID(), def.Name, noCache); err != nil {
				return nil, err
			}
			c.Audit("infra.image.build", def.Name, nil)
			for {
				select {
				case <-c.Ctx().Done():
					_ = images.StopBuild(context.Background(), c.WorkspaceID(), def.Name)
					return nil, c.Ctx().Err()
				case <-time.After(time.Second):
				}
				if def, err = images.Image(c.Ctx(), c.WorkspaceID(), def.Name); err != nil {
					return nil, err
				}
				if def.Status != "building" {
					break
				}
			}
			if fail, _ := c.Bool("failOnError", i); fail && def.Status != "ready" {
				return nil, fmt.Errorf("building %s failed: %s\n%s", def.Name, def.Error, lastLines(def.Log, 20))
			}
			return []domain.Item{{"image": def.Name, "tag": def.Tag(), "status": def.Status, "imageId": def.ImageID,
				"cached": def.Cached, "steps": def.Steps, "output": lastLines(def.Log, 40), "error": def.Error}}, nil
		})
		return nodes.Main(out), err
	})
}
