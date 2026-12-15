package docker

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDemux(t *testing.T) {
	var stream bytes.Buffer
	frame := func(kind byte, s string) {
		h := make([]byte, 8)
		h[0] = kind
		binary.BigEndian.PutUint32(h[4:], uint32(len(s)))
		stream.Write(h)
		stream.WriteString(s)
	}
	frame(1, "hello ")
	frame(2, "oops")
	frame(1, "world")
	var so, se bytes.Buffer
	if err := demux(&stream, &so, &se, 8); err != nil {
		t.Fatal(err)
	}
	if so.String() != "hello wo" || se.String() != "oops" {
		t.Fatalf("got %q / %q", so.String(), se.String())
	}
}

func TestSplitRef(t *testing.T) {
	for in, want := range map[string][2]string{
		"nginx":                     {"nginx", "latest"},
		"nginx:1.27":                {"nginx", "1.27"},
		"localhost:5000/app":        {"localhost:5000/app", "latest"},
		"localhost:5000/app:v2":     {"localhost:5000/app", "v2"},
		"ghcr.io/o/img@sha256:abcd": {"ghcr.io/o/img@sha256:abcd", ""},
	} {
		n, tag := splitRef(in)
		if n != want[0] || tag != want[1] {
			t.Errorf("%s: got %s %s", in, n, tag)
		}
	}
}

// TestDaemon runs against a real daemon when CAPIVARAFLOW_TEST_DOCKER_IMAGE names
// an image that is already present (no download happens).
func TestDaemon(t *testing.T) {
	img := os.Getenv("CAPIVARAFLOW_TEST_DOCKER_IMAGE")
	if img == "" {
		t.Skip("set CAPIVARAFLOW_TEST_DOCKER_IMAGE (an image already present locally) to test against Docker")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c, err := New(os.Getenv("CAPIVARAFLOW_TEST_DOCKER_HOST"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Version(ctx); err != nil {
		t.Fatal(err)
	}
	labels := map[string]string{LabelManaged: "true", "io.capivaraflow.test": "1"}

	res, err := c.RunOnce(ctx, ContainerSpec{Image: img, Cmd: []string{"sh", "-c", "cat /work/in.txt; echo err >&2; exit 3"},
		Labels: labels, NetworkNone: true}, map[string][]byte{"work/in.txt": []byte("from file")})
	if err != nil {
		t.Fatal(err)
	}
	if res.Stdout != "from file" || strings.TrimSpace(res.Stderr) != "err" || res.ExitCode != 3 {
		t.Fatalf("run once: %+v", res)
	}

	name := "capivaraflow-test-" + time.Now().Format("150405")
	if _, err := c.EnsureVolume(ctx, name, labels); err != nil {
		t.Fatal(err)
	}
	if created, err := c.EnsureNetwork(ctx, name, labels, true); err != nil || !created {
		t.Fatalf("network: %v %v", created, err)
	}
	if created, _ := c.EnsureNetwork(ctx, name, labels, true); created {
		t.Fatal("second EnsureNetwork should not create")
	}
	id, err := c.CreateContainer(ctx, ContainerSpec{Name: name, Image: img, Cmd: []string{"sleep", "300"}, Labels: labels,
		Network: name, Mounts: []Mount{{Source: name, Target: "/data"}}, Env: map[string]string{"GREETING": "hi"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c.RemoveContainer(context.Background(), id, true, false)
		c.RemoveNetwork(context.Background(), name)
		c.RemoveVolume(context.Background(), name, true)
	})
	if err := c.StartContainer(ctx, id); err != nil {
		t.Fatal(err)
	}
	ex, err := c.Exec(ctx, name, []string{"sh", "-c", "echo $GREETING > /data/x && cat /data/x"}, "", "", nil)
	if err != nil || strings.TrimSpace(ex.Stdout) != "hi" {
		t.Fatalf("exec: %+v %v", ex, err)
	}
	list, err := c.ListContainers(ctx, true, map[string]string{"io.capivaraflow.test": "1"})
	if err != nil || len(list) != 1 || list[0].Name != name || list[0].State != "running" {
		t.Fatalf("list: %+v %v", list, err)
	}
	d, err := c.InspectContainer(ctx, name)
	if err != nil || !d.Running || len(d.Networks) != 1 {
		t.Fatalf("inspect: %+v %v", d, err)
	}
	if err := c.StopContainer(ctx, name, time.Second); err != nil {
		t.Fatal(err)
	}
	if _, err := c.InspectContainer(ctx, "capivaraflow-does-not-exist"); err == nil || !strings.Contains(err.Error(), "No such container") {
		t.Fatalf("want not found, got %v", err)
	}
}
