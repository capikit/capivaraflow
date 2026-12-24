package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sort"
	"sync"
	"time"
)

// Releases lists the published releases, newest first: drafts, pre-releases
// and tags that are not release versions are left out. It reads one page of
// GitHub's list (the most recent releases), which is all an update offers.
func (c *Client) Releases(ctx context.Context) ([]Release, error) {
	api := c.API
	if api == "" {
		api = "https://api.github.com"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, api+"/repos/"+c.repo()+"/releases?per_page=50", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "capivaraflow-update")
	resp, err := c.http().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, errors.New("no published release found")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("release lookup: %s", resp.Status)
	}
	var list []struct {
		Tag         string    `json:"tag_name"`
		Name        string    `json:"name"`
		Body        string    `json:"body"`
		URL         string    `json:"html_url"`
		PublishedAt time.Time `json:"published_at"`
		Draft       bool      `json:"draft"`
		Prerelease  bool      `json:"prerelease"`
		Assets      []struct {
			Name string `json:"name"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&list); err != nil {
		return nil, err
	}
	k, err := c.key()
	if err != nil {
		return nil, err
	}
	out := []Release{}
	for _, r := range list {
		if r.Draft || r.Prerelease || !Valid(r.Tag) {
			continue
		}
		if k != nil && !slices.ContainsFunc(r.Assets, func(a struct {
			Name string `json:"name"`
		}) bool {
			return a.Name == SignatureFile
		}) {
			continue // not signed (yet): it would be refused
		}
		out = append(out, Release{Version: r.Tag, Name: r.Name, Notes: r.Body, URL: r.URL, PublishedAt: r.PublishedAt})
	}
	sort.SliceStable(out, func(i, j int) bool { return Compare(out[i].Version, out[j].Version) > 0 })
	return out, nil
}

// releaseCache keeps the list of releases for a few minutes, so that people
// asking for it do not spend the server's allowance of GitHub requests.
type releaseCache struct {
	mu   sync.Mutex
	list []Release
	at   time.Time
}

var releasesOf sync.Map // *Checker -> *releaseCache

// Releases lists the releases this server could install, newest first,
// looked up again at most every five minutes (or now, with force).
func (k *Checker) Releases(ctx context.Context, force bool) ([]Release, error) {
	v, _ := releasesOf.LoadOrStore(k, &releaseCache{})
	cache := v.(*releaseCache)
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if !force && cache.list != nil && time.Since(cache.at) < 5*time.Minute {
		return cache.list, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	list, err := k.Client.Releases(ctx)
	if err != nil {
		return nil, err
	}
	cache.list, cache.at = list, time.Now()
	return list, nil
}
