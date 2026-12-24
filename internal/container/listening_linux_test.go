package container

import (
	"net"
	"os"
	"slices"
	"testing"
)

func TestParseListening(t *testing.T) {
	table := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0100007F:0BB8 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 1 1
   1: 00000000:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 1 1
   2: 0100007F:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 1 1
   3: 00000000:0050 0200000A:C350 01 00000000:00000000 00:00000000 00000000     0        0 1 1
   4: 00000000000000000000000001000000:1538 00000000000000000000000000000000:0000 0A 0 0
   5: 00000000000000000000000000000000:0051 00000000000000000000000000000000:0000 0A 0 0
   6: broken`
	got := parseListening(table)
	want := []int{3000, 8080, 8080, 5432, 81}
	if !slices.Equal(got, want) {
		t.Errorf("listening: %+v, want %+v", got, want)
	}
}

func TestListeningOfAProcess(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	port := l.Addr().(*net.TCPAddr).Port
	got, err := listeningOf(os.Getpid())
	if err != nil || !slices.Contains(got, port) {
		t.Errorf("port %d is not in %+v (%v)", port, got, err)
	}
	if _, err := listeningOf(1 << 30); err == nil {
		t.Error("a process that is not there")
	}
}
