package container

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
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

// readTTY takes the terminal init hands over, or the line that says why there
// is none.
func readTTY(c *net.UnixConn) (*os.File, string, error) {
	buf, oob := make([]byte, 4096), make([]byte, syscall.CmsgSpace(4))
	nb, noob, _, _, err := c.ReadMsgUnix(buf, oob)
	if err != nil {
		return nil, "", err
	}
	if noob == 0 {
		return nil, string(buf[:nb]), nil
	}
	msgs, err := syscall.ParseSocketControlMessage(oob[:noob])
	if err != nil || len(msgs) == 0 {
		return nil, "", fmt.Errorf("bad answer from container")
	}
	fds, err := syscall.ParseUnixRights(&msgs[0])
	if err != nil || len(fds) == 0 {
		return nil, "", fmt.Errorf("bad answer from container")
	}
	unix.CloseOnExec(fds[0])
	return os.NewFile(uintptr(fds[0]), "terminal"), "", nil
}

// openTTY asks init to run the command of raw with a terminal, and returns the
// end people type into, or init's answer when the command did not start.
func (n *Native) openTTY(ctx context.Context, c *native, raw []byte) (*net.UnixConn, *os.File, string, error) {
	msg := append([]byte("exec "), raw...)
	dial := func() (*net.UnixConn, error) {
		conn, err := dialCtl(c.dir)
		if err != nil {
			return nil, fmt.Errorf("container %s does not answer: %w", c.Name, err)
		}
		return conn.(*net.UnixConn), nil
	}
	conn, err := dial()
	if err != nil {
		return nil, nil, "", err
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	_, err = conn.Write(msg)
	var master *os.File
	var line string
	if err == nil {
		master, line, err = readTTY(conn)
	}
	stop()
	if err == nil && (master != nil || strings.TrimSpace(line) != "error "+badRequest) {
		return conn, master, line, nil
	}
	conn.Close()
	if err != nil {
		return nil, nil, "", err
	}
	// The init of a container started before runc wants a terminal made here.
	if conn, err = dial(); err != nil {
		return nil, nil, "", err
	}
	master, slave, err := openPTY()
	if err == nil {
		fd := int(slave.Fd())
		_, _, err = conn.WriteMsgUnix(msg, syscall.UnixRights(fd, fd, fd), nil)
		slave.Close()
	}
	if err != nil {
		if master != nil {
			master.Close()
		}
		conn.Close()
		return nil, nil, "", err
	}
	return conn, master, "", nil
}

// execTTY runs the command of raw with a terminal; the engine holds the end
// people type into.
func (n *Native) execTTY(ctx context.Context, c *native, raw []byte, e ExecSpec) (int, error) {
	conn, master, line, err := n.openTTY(ctx, c, raw)
	if err != nil {
		return -1, err
	}
	defer conn.Close()
	if master == nil {
		return execAnswer(ctx, c, line, nil)
	}
	defer master.Close()
	// Closing the connection makes init stop the command.
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	setWinsize(master, e.Rows, e.Cols)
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
	line, rerr := bufio.NewReader(conn).ReadString('\n')
	// What the command wrote last is still on its way through the terminal.
	select {
	case <-out:
	case <-time.After(500 * time.Millisecond):
	}
	return execAnswer(ctx, c, line, rerr)
}
