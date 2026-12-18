package app

import (
	"errors"
	"net"
	"os"
	"strings"
	"syscall"
	"testing"
)

// A refused low port names the command that grants it (a reinstall without
// --public-ports left a server failing on :443 with no hint how to fix it).
func TestListenErrorNamesTheFix(t *testing.T) {
	refused := &net.OpError{Op: "listen", Net: "tcp", Err: os.NewSyscallError("bind", syscall.EACCES)}
	err := listenError(":443", refused)
	if !strings.Contains(err.Error(), "sudo capi server service install --public-ports") {
		t.Fatalf("no fix in %q", err)
	}
	if !errors.Is(err, syscall.EACCES) {
		t.Fatal("the cause is lost")
	}
	other := listenError(":8443", errors.New("address already in use"))
	if strings.Contains(other.Error(), "public-ports") {
		t.Fatalf("other errors get no permission hint: %q", other)
	}
}
