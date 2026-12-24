package cli

import (
	"os"
	"os/user"
	"strconv"
	"syscall"
)

// otherOwner names the user dir belongs to when root runs the command and
// that user is not root; "" otherwise.
func otherOwner(dir string) string {
	if os.Geteuid() != 0 {
		return ""
	}
	return ownerName(dir)
}

func ownerName(dir string) string {
	fi, err := os.Stat(dir)
	if err != nil {
		return ""
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || st.Uid == 0 {
		return ""
	}
	id := strconv.Itoa(int(st.Uid))
	if u, err := user.LookupId(id); err == nil {
		return u.Username
	}
	return "#" + id // sudo takes it like this
}
