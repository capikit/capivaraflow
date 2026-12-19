package docker

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// How a container runs reaches the daemon: read-only root, tmpfs, DNS and
// more hosts.
func TestCreateContainerRuntime(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/containers/create") {
			b, _ := io.ReadAll(r.Body)
			json.Unmarshal(b, &body)
			w.WriteHeader(http.StatusCreated)
			io.WriteString(w, `{"Id":"c1"}`)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	c, err := New(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	id, err := c.CreateContainer(context.Background(), ContainerSpec{Name: "a", Image: "nginx:1", ReadOnly: true,
		Tmpfs: map[string]int64{"/tmp": 16}, DNS: []string{"1.1.1.1"}, ExtraHosts: []string{"db.local:10.0.0.5"}})
	if err != nil || id != "c1" {
		t.Fatalf("create: %q %v", id, err)
	}
	host := body["HostConfig"].(map[string]any)
	if host["ReadonlyRootfs"] != true || !reflect.DeepEqual(host["Tmpfs"], map[string]any{"/tmp": "size=16m"}) ||
		!reflect.DeepEqual(host["Dns"], []any{"1.1.1.1"}) || !reflect.DeepEqual(host["ExtraHosts"], []any{"db.local:10.0.0.5"}) {
		t.Fatalf("host config: %v", host)
	}
}

// Signal, pause, resume and new limits reach the daemon.
func TestControls(t *testing.T) {
	var seen []string
	var update map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.Path[strings.LastIndex(r.URL.Path, "/"):]+"?"+r.URL.RawQuery)
		if strings.HasSuffix(r.URL.Path, "/update") {
			b, _ := io.ReadAll(r.Body)
			json.Unmarshal(b, &update)
			io.WriteString(w, `{}`)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	c, _ := New(srv.URL)
	ctx := context.Background()
	if err := c.KillContainer(ctx, "a", "SIGHUP"); err != nil {
		t.Fatal(err)
	}
	if err := c.PauseContainer(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	if err := c.UnpauseContainer(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	if err := c.UpdateLimits(ctx, "a", 128, 0.5); err != nil {
		t.Fatal(err)
	}
	if strings.Join(seen, ",") != "/kill?signal=SIGHUP,/pause?,/unpause?,/update?" {
		t.Fatalf("calls: %v", seen)
	}
	if update["Memory"] != float64(128<<20) || update["MemorySwap"] != float64(128<<20) || update["NanoCpus"] != float64(5e8) {
		t.Fatalf("update: %v", update)
	}
	if err := c.UpdateLimits(ctx, "a", 0, 0); err != nil || update["MemorySwap"] != float64(-1) {
		t.Fatalf("no limits: %v %v", update, err)
	}
}
