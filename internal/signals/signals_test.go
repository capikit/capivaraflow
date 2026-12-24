package signals

import (
	"syscall"
	"testing"
)

func TestParse(t *testing.T) {
	for in, want := range map[string]syscall.Signal{
		"SIGQUIT": 3, "QUIT": 3, "quit": 3, "sigquit": 3, "3": 3, " 15 ": 15,
		"SIGTERM": 15, "SIGKILL": 9, "SIGWINCH": 28, "SIGIOT": 6, "SIGPWR": 30,
		"SIGRTMIN": 34, "SIGRTMIN+3": 37, "RTMIN+30": 64, "SIGRTMAX": 64, "SIGRTMAX-2": 62, "64": 64,
	} {
		got, err := Parse(in)
		if err != nil || got != want {
			t.Errorf("Parse(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "0", "-1", "65", "999", "SIGFOO", "SIG", "RTMIN+31", "RTMAX+1", "RTMIN-1", "RTMIN+x", "3.0", "TERM KILL"} {
		if got, err := Parse(bad); err == nil {
			t.Errorf("Parse(%q) = %d, want an error", bad, got)
		}
	}
}

func TestName(t *testing.T) {
	for sig, want := range map[syscall.Signal]string{3: "SIGQUIT", 6: "SIGABRT", 17: "SIGCHLD", 29: "SIGIO", 34: "SIGRTMIN", 37: "SIGRTMIN+3", 64: "SIGRTMIN+30", 99: "99"} {
		if got := Name(sig); got != want {
			t.Errorf("Name(%d) = %q, want %q", sig, got, want)
		}
	}
	if got, err := Normalize("rtmax-27"); err != nil || got != "SIGRTMIN+3" {
		t.Errorf("Normalize = %q, %v", got, err)
	}
}
