package container

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
)

// Listening reads the TCP ports the programs of a running container listen
// on, from the kernel's tables of its network.
func (n *Native) Listening(_ context.Context, id string) ([]int, error) {
	c, err := n.find(id)
	if err != nil {
		return nil, err
	}
	pid := n.snapshot(c).Pid
	if pid == 0 {
		return nil, ErrNotRunning
	}
	return listeningOf(pid)
}

func listeningOf(pid int) ([]int, error) {
	out, read := []int{}, 0
	for _, table := range []string{"tcp", "tcp6"} {
		b, err := os.ReadFile(fmt.Sprintf("/proc/%d/net/%s", pid, table))
		if err != nil {
			continue
		}
		read++
		out = append(out, parseListening(string(b))...)
	}
	if read == 0 {
		return nil, ErrNotRunning
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// parseListening reads the lines of /proc/net/tcp in the state LISTEN (0A).
func parseListening(table string) []int {
	var out []int
	for _, line := range strings.Split(table, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || f[3] != "0A" {
			continue
		}
		_, hex, _ := strings.Cut(f[1], ":")
		if port, err := strconv.ParseUint(hex, 16, 16); err == nil {
			out = append(out, int(port))
		}
	}
	return out
}
