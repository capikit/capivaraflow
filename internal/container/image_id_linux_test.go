package container

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"capivaraflow/internal/docker"
	"capivaraflow/internal/oci"
)

// A container may be started from one image exactly, by its id: it is called
// by the name it was asked with, and an image that is not here is not fetched
// in its place.
func TestRunFromAnImagesID(t *testing.T) {
	n := engine(t)
	ctx := context.Background()
	img, err := n.images.Get("test/app:1")
	if err != nil {
		t.Fatal(err)
	}
	info, err := n.Run(ctx, Spec{Image: "local/shop:latest", ImageID: "sha256:" + strings.TrimPrefix(img.ID, "sha256:"), Cmd: []string{"echo", "hi"}})
	if err != nil {
		t.Fatal(err)
	}
	if info.Image != "local/shop:latest" || strings.TrimPrefix(info.ImageID, "sha256:") != strings.TrimPrefix(img.ID, "sha256:") {
		t.Errorf("runs %s, %s", info.Image, info.ImageID)
	}
	if _, err := n.Run(ctx, Spec{Image: "test/app:1", ImageID: "sha256:" + strings.Repeat("0", 64), Cmd: []string{"echo", "hi"}}); !errors.Is(err, oci.ErrNotFound) {
		t.Errorf("an image that is not here: %v", err)
	}
}

// The same with a Docker daemon, which only knows a container made from an id
// by that id: the name goes with it.
func TestDockerRunFromAnImagesID(t *testing.T) {
	var made struct {
		Image  string
		Labels map[string]string
	}
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path[strings.LastIndex(r.URL.Path, "/"):])
		w.Header().Set("Content-Type", "application/json")
		one := map[string]any{"Id": "c1", "Names": []string{"/shop"}, "Name": "/shop", "Image": made.Image, "State": "running", "Labels": made.Labels}
		switch {
		case strings.HasSuffix(r.URL.Path, "/containers/create"):
			if err := json.NewDecoder(r.Body).Decode(&made); err != nil {
				t.Error(err)
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]string{"Id": "c1"})
		case strings.HasSuffix(r.URL.Path, "/start"):
			w.WriteHeader(http.StatusNoContent)
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			_ = json.NewEncoder(w).Encode([]any{one})
		default:
			one["State"] = map[string]any{"Status": "running"}
			one["Config"] = map[string]any{"Image": made.Image, "Labels": made.Labels}
			_ = json.NewEncoder(w).Encode(one)
		}
	}))
	defer srv.Close()
	c, err := docker.New(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	d := Docker{C: c}
	ctx := context.Background()
	for _, labels := range []map[string]string{nil, {"app": "shop"}} {
		asked = nil
		info, err := d.Run(ctx, Spec{Name: "shop", Image: "local/shop:latest", ImageID: "sha256:abc", Labels: labels, Network: NetworkNone})
		if err != nil {
			t.Fatal(err)
		}
		if made.Image != "sha256:abc" || info.Image != "local/shop:latest" || made.Labels["app"] != labels["app"] || labels[LabelImage] != "" {
			t.Errorf("made from %q with %v, called %q", made.Image, made.Labels, info.Image)
		}
		if strings.Join(asked, ",") != "/create,/start,/json" {
			t.Errorf("the daemon was asked %v", asked)
		}
	}
	list, err := d.List(ctx, nil, true)
	if err != nil || len(list) != 1 || list[0].Image != "local/shop:latest" {
		t.Errorf("the list: %+v %v", list, err)
	}
}
