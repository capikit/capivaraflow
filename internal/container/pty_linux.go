package container

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// openPTY opens a pseudo-terminal: the engine keeps the master, the command
// in the container gets the other end as its terminal.
func openPTY() (master, slave *os.File, err error) {
	fd, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("open a terminal: %w", err)
	}
	master = os.NewFile(uintptr(fd), "ptmx")
	if err = unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		master.Close()
		return nil, nil, fmt.Errorf("unlock the terminal: %w", err)
	}
	num, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		master.Close()
		return nil, nil, fmt.Errorf("find the terminal: %w", err)
	}
	sfd, err := unix.Open(fmt.Sprintf("/dev/pts/%d", num), unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		master.Close()
		return nil, nil, fmt.Errorf("open the terminal: %w", err)
	}
	return master, os.NewFile(uintptr(sfd), "pts"), nil
}

func setWinsize(f *os.File, rows, cols uint16) {
	if rows == 0 || cols == 0 {
		return
	}
	_ = unix.IoctlSetWinsize(int(f.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: rows, Col: cols})
}

// execTTY runs the command of raw with a terminal: init makes the terminal's
// other end the command's stdin, stdout and stderr.
func (n *Native) execTTY(ctx context.Context, c *native, raw []byte, e ExecSpec) (int, error) {
	master, slave, err := openPTY()
	if err != nil {
		return -1, err
	}
	defer master.Close()
	setWinsize(master, e.Rows, e.Cols)
	conn, err := dialCtl(c.dir)
	if err != nil {
		slave.Close()
		return -1, fmt.Errorf("container %s does not answer: %w", c.Name, err)
	}
	defer conn.Close()
	uc := conn.(*net.UnixConn)
	fd := int(slave.Fd())
	_, _, err = uc.WriteMsgUnix(append([]byte("exec "), raw...), syscall.UnixRights(fd, fd, fd), nil)
	slave.Close()
	if err != nil {
		return -1, err
	}
	out := make(chan struct{})
	go func() {
		defer close(out)
		w := e.Stdout
		if w == nil {
			w = io.Discard
		}
		// Ends with an error when the command and everything it started
		// have let go of the terminal.
		_, _ = io.Copy(w, master)
	}()
	if e.Stdin != nil {
		go func() { _, _ = io.Copy(master, e.Stdin) }()
	}
	done := make(chan struct{})
	defer close(done)
	if e.Resize != nil {
		go func() {
			for {
				select {
				case sz, ok := <-e.Resize:
					if !ok {
						return
					}
					setWinsize(master, sz[0], sz[1])
				case <-done:
					return
				}
			}
		}()
	}
	// Closing the connection makes init stop the command.
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	line, rerr := bufio.NewReader(uc).ReadString('\n')
	// What the command wrote last is still on its way through the terminal.
	select {
	case <-out:
	case <-time.After(500 * time.Millisecond):
	}
	return execAnswer(ctx, c, line, rerr)
}
