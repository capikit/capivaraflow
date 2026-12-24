package service

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// After the binary is replaced, the process that runs is known to be of
// the one before, and an untouched one is not.
func TestRunsAnother(t *testing.T) {
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("no sleep")
	}
	bin := filepath.Join(t.TempDir(), "sleep")
	place := func() {
		in, err := os.Open(sleep)
		if err != nil {
			t.Fatal(err)
		}
		defer in.Close()
		out, err := os.OpenFile(bin+".new", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(out, in); err != nil {
			t.Fatal(err)
		}
		if err := out.Close(); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(bin+".new", bin); err != nil {
			t.Fatal(err)
		}
	}
	place()
	cmd := exec.Command(bin, "30")
	cmd.Args[0] = "sleep"
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	// Right after the start, /proc may still show the program that started it.
	for i := 0; i < 200 && runsAnother(cmd.Process.Pid, bin); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if runsAnother(cmd.Process.Pid, bin) {
		t.Error("the same binary taken for another")
	}
	place()
	if !runsAnother(cmd.Process.Pid, bin) {
		t.Error("a replaced binary not noticed")
	}
	if runsAnother(0, bin) || runsAnother(cmd.Process.Pid, bin+".missing") || runsAnother(1<<30, bin) {
		t.Error("nothing to compare must be false")
	}
}
