package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Image is the summary of a local image.
type Image struct {
	ID      string    `json:"id"`
	Tags    []string  `json:"tags"`
	SizeMB  float64   `json:"sizeMb"`
	Created time.Time `json:"created"`
}

// ListImages lists local images.
func (c *Client) ListImages(ctx context.Context) ([]Image, error) {
	var raw []struct {
		ID       string   `json:"Id"`
		RepoTags []string `json:"RepoTags"`
		Size     int64    `json:"Size"`
		Created  int64    `json:"Created"`
	}
	if err := c.json(ctx, http.MethodGet, "/images/json", nil, nil, &raw); err != nil {
		return nil, err
	}
	out := make([]Image, 0, len(raw))
	for _, r := range raw {
		tags := r.RepoTags
		if tags == nil {
			tags = []string{}
		}
		out = append(out, Image{ID: r.ID, Tags: tags, SizeMB: float64(r.Size*10/(1<<20)) / 10, Created: time.Unix(r.Created, 0).UTC()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.After(out[j].Created) })
	return out, nil
}

// ImageExists reports whether ref is present locally.
func (c *Client) ImageExists(ctx context.Context, ref string) (bool, error) {
	err := c.json(ctx, http.MethodGet, "/images/"+ref+"/json", nil, nil, nil)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// PullImage downloads ref ("nginx:1.27"; no tag means latest). auth is an
// optional registry credential (username/password/serveraddress).
func (c *Client) PullImage(ctx context.Context, ref string, auth map[string]string) error {
	name, tag := splitRef(ref)
	q := url.Values{"fromImage": {name}, "tag": {tag}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/images/create?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	if len(auth) > 0 {
		b, _ := json.Marshal(auth)
		req.Header.Set("X-Registry-Auth", base64URL(b))
	}
	res, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("docker daemon at %s: %w", c.host, err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		var e struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(raw, &e) != nil || e.Message == "" {
			e.Message = strings.TrimSpace(string(raw))
		}
		return &APIError{Status: res.StatusCode, Message: e.Message}
	}
	// The body is a stream of progress messages; errors arrive in-band.
	dec := json.NewDecoder(res.Body)
	for {
		var m struct {
			Error string `json:"error"`
		}
		if err := dec.Decode(&m); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if m.Error != "" {
			return fmt.Errorf("pull %s: %s", ref, m.Error)
		}
	}
}

// RemoveImage deletes a local image.
func (c *Client) RemoveImage(ctx context.Context, ref string, force bool) error {
	q := url.Values{}
	if force {
		q.Set("force", "1")
	}
	return c.json(ctx, http.MethodDelete, "/images/"+ref, q, nil, nil)
}

func splitRef(ref string) (string, string) {
	if i := strings.Index(ref, "@"); i >= 0 { // digest
		return ref, ""
	}
	slash := strings.LastIndex(ref, "/")
	if i := strings.LastIndex(ref, ":"); i > slash {
		return ref[:i], ref[i+1:]
	}
	return ref, "latest"
}

// Network is the summary of a network.
type Network struct {
	ID     string            `json:"id"`
	Name   string            `json:"name"`
	Driver string            `json:"driver"`
	Labels map[string]string `json:"labels"`
}

// ListNetworks lists networks, optionally filtered by labels.
func (c *Client) ListNetworks(ctx context.Context, labels map[string]string) ([]Network, error) {
	var raw []struct {
		ID     string            `json:"Id"`
		Name   string            `json:"Name"`
		Driver string            `json:"Driver"`
		Labels map[string]string `json:"Labels"`
	}
	if err := c.json(ctx, http.MethodGet, "/networks", filters(labels, nil), nil, &raw); err != nil {
		return nil, err
	}
	out := make([]Network, 0, len(raw))
	for _, r := range raw {
		if r.Labels == nil {
			r.Labels = map[string]string{}
		}
		out = append(out, Network{ID: r.ID, Name: r.Name, Driver: r.Driver, Labels: r.Labels})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// EnsureNetwork creates a bridge network unless one with that name exists.
// It reports whether it created one.
func (c *Client) EnsureNetwork(ctx context.Context, name string, labels map[string]string, internal bool) (bool, error) {
	err := c.json(ctx, http.MethodGet, "/networks/"+url.PathEscape(name), nil, nil, nil)
	if err == nil {
		return false, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return false, err
	}
	body := map[string]any{"Name": name, "Driver": "bridge", "Labels": labels, "Internal": internal, "CheckDuplicate": true}
	return true, c.json(ctx, http.MethodPost, "/networks/create", nil, body, nil)
}

// RemoveNetwork deletes a network.
func (c *Client) RemoveNetwork(ctx context.Context, name string) error {
	return c.json(ctx, http.MethodDelete, "/networks/"+url.PathEscape(name), nil, nil, nil)
}

// ConnectNetwork attaches a container to a network.
func (c *Client) ConnectNetwork(ctx context.Context, network, container string, aliases []string) error {
	body := map[string]any{"Container": container, "EndpointConfig": map[string]any{"Aliases": aliases}}
	return c.json(ctx, http.MethodPost, "/networks/"+url.PathEscape(network)+"/connect", nil, body, nil)
}

// DisconnectNetwork detaches a container from a network.
func (c *Client) DisconnectNetwork(ctx context.Context, network, container string) error {
	body := map[string]any{"Container": container, "Force": true}
	return c.json(ctx, http.MethodPost, "/networks/"+url.PathEscape(network)+"/disconnect", nil, body, nil)
}

// Volume is the summary of a volume.
type Volume struct {
	Name       string            `json:"name"`
	Driver     string            `json:"driver"`
	Mountpoint string            `json:"mountpoint"`
	Labels     map[string]string `json:"labels"`
}

// ListVolumes lists volumes, optionally filtered by labels.
func (c *Client) ListVolumes(ctx context.Context, labels map[string]string) ([]Volume, error) {
	var raw struct {
		Volumes []struct {
			Name       string            `json:"Name"`
			Driver     string            `json:"Driver"`
			Mountpoint string            `json:"Mountpoint"`
			Labels     map[string]string `json:"Labels"`
		} `json:"Volumes"`
	}
	if err := c.json(ctx, http.MethodGet, "/volumes", filters(labels, nil), nil, &raw); err != nil {
		return nil, err
	}
	out := make([]Volume, 0, len(raw.Volumes))
	for _, r := range raw.Volumes {
		if r.Labels == nil {
			r.Labels = map[string]string{}
		}
		out = append(out, Volume{Name: r.Name, Driver: r.Driver, Mountpoint: r.Mountpoint, Labels: r.Labels})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// EnsureVolume creates a volume unless it exists; it reports whether it created one.
func (c *Client) EnsureVolume(ctx context.Context, name string, labels map[string]string) (bool, error) {
	err := c.json(ctx, http.MethodGet, "/volumes/"+url.PathEscape(name), nil, nil, nil)
	if err == nil {
		return false, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return false, err
	}
	return true, c.json(ctx, http.MethodPost, "/volumes/create", nil, map[string]any{"Name": name, "Labels": labels}, nil)
}

// RemoveVolume deletes a volume.
func (c *Client) RemoveVolume(ctx context.Context, name string, force bool) error {
	q := url.Values{}
	if force {
		q.Set("force", "1")
	}
	return c.json(ctx, http.MethodDelete, "/volumes/"+url.PathEscape(name), q, nil, nil)
}

// ImagePorts are the ports an image declares (80/tcp).
func (c *Client) ImagePorts(ctx context.Context, ref string) (map[string]struct{}, error) {
	var out struct {
		Config struct{ ExposedPorts map[string]struct{} }
	}
	err := c.json(ctx, http.MethodGet, "/images/"+ref+"/json", nil, nil, &out)
	return out.Config.ExposedPorts, err
}
