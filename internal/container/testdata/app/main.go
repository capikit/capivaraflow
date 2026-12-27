// Program app is the workload of the container tests.
package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

func main() {
	switch os.Args[1] {
	case "echo":
		fmt.Println("out:", strings.Join(os.Args[2:], " "))
		fmt.Fprintln(os.Stderr, "err line")
	case "limits": // what the container may do, one fact per line
		status, _ := os.ReadFile("/proc/self/status")
		for _, l := range strings.Split(string(status), "\n") {
			if strings.HasPrefix(l, "CapBnd:") || strings.HasPrefix(l, "Seccomp:") {
				fmt.Println(strings.Join(strings.Fields(l), " "))
			}
		}
		errno := func(err error) string {
			if err == nil {
				return "ok"
			}
			return err.Error()
		}
		fmt.Println("unshare:", errno(syscall.Unshare(syscall.CLONE_NEWUSER)))
		fmt.Println("mount:", errno(syscall.Mount("tmpfs", "/tmp", "tmpfs", 0, "")))
		_, _, e := syscall.RawSyscall(435, 0, 0, 0) // clone3
		fmt.Println("clone3:", errno(e))
		kcore, err := os.ReadFile("/proc/kcore")
		fmt.Println("kcore:", len(kcore), errno(err))
		fmt.Println("sysctl:", errno(os.WriteFile("/proc/sys/kernel/hostname", []byte("x"), 0)))
		out, err := exec.Command("/proc/self/exe", "echo", "child").Output()
		fmt.Println("fork:", strings.TrimSpace(string(out)), errno(err))
	case "facts":
		h, _ := os.Hostname()
		_, statErr := os.Stat("/tmp/capivaraflow-test-host-only")
		in, _ := os.ReadFile("/data/in.txt")
		_, dialErr := net.DialTimeout("tcp", "1.1.1.1:53", time.Second)
		fmt.Printf("pid=%d uid=%d host=%s hostfs=%v in=%s net=%v env=%s\n", os.Getpid(), os.Getuid(), h, statErr == nil, in, dialErr == nil, os.Getenv("GREETING"))
	case "serve", "serve-all": // serve-all listens on every address
		host := "127.0.0.1"
		if os.Args[1] == "serve-all" {
			host = ""
		}
		l, err := net.Listen("tcp", host+":"+os.Args[2])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		fmt.Println("listening")
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			fmt.Fprintf(c, "hello from %s\n", os.Getenv("HOSTNAME"))
			c.Close()
		}
	case "udp-serve": // udp-serve <port>: answers each datagram with who sent it
		pc, err := net.ListenPacket("udp4", ":"+os.Args[2])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		buf := make([]byte, 2048)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			ip, _, _ := net.SplitHostPort(from.String())
			pc.WriteTo([]byte(fmt.Sprintf("%s saw %s: %s", os.Getenv("HOSTNAME"), ip, buf[:n])), from)
		}
	case "udp-send": // udp-send <host:port> <text>: sends until answered
		c, err := net.Dial("udp4", os.Args[2])
		if err != nil {
			fmt.Println("error:", err)
			os.Exit(1)
		}
		me, _, _ := net.SplitHostPort(c.LocalAddr().String())
		buf := make([]byte, 2048)
		for range 20 {
			c.Write([]byte(os.Args[3]))
			c.SetReadDeadline(time.Now().Add(250 * time.Millisecond))
			if n, err := c.Read(buf); err == nil {
				fmt.Printf("me=%s reply=%s\n", me, buf[:n])
				return
			}
		}
		fmt.Println("error: no answer")
		os.Exit(1)
	case "spam": // spam <n>: n numbered lines, to fill the log
		var n int
		fmt.Sscan(os.Args[2], &n)
		for i := 1; i <= n; i++ {
			fmt.Printf("line %d\n", i)
		}
	case "exit":
		os.Exit(7)
	case "tty": // says whether it has a terminal and its size, then echoes one line typed into it
		rows, cols, err := termSize()
		fmt.Printf("terminal: %v %dx%d session leader: %v\n", err == nil, rows, cols, sessionLeader())
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		fmt.Printf("got: %s\n", strings.TrimSpace(line))
		os.Exit(3)
	case "exists": // exists <file>: exit code 1 when it is missing (a health check)
		if _, err := os.Stat(os.Args[2]); err != nil {
			os.Exit(1)
		}
	case "get": // get <host:port>: the first line the server sends
		var c net.Conn
		var err error
		for range 50 {
			if c, err = net.DialTimeout("tcp", os.Args[2], 2*time.Second); err == nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if err != nil {
			fmt.Println("error:", err)
			os.Exit(1)
		}
		buf := make([]byte, 256)
		n, _ := c.Read(buf)
		fmt.Print(string(buf[:n]))
	case "try": // try <host:port>: get, once
		c, err := net.DialTimeout("tcp", os.Args[2], 3*time.Second)
		if err != nil {
			fmt.Println("error:", err)
			return
		}
		buf := make([]byte, 256)
		n, _ := c.Read(buf)
		fmt.Print(string(buf[:n]))
	case "eat": // eat <MB>: takes that much memory and holds it
		mb, _ := strconv.Atoi(os.Args[2])
		var held [][]byte
		for range mb {
			b := make([]byte, 1<<20)
			for i := 0; i < len(b); i += 4096 {
				b[i] = 1
			}
			held = append(held, b)
		}
		fmt.Println("ate", len(held))
	case "burn": // burn: keeps every CPU it gets busy
		for range runtime.NumCPU() {
			go func() {
				for {
				}
			}()
		}
		fmt.Println("ready")
		for {
			time.Sleep(time.Hour)
		}
	case "spawn": // spawn <n>: starts n processes that stay, and says how many it could
		n, _ := strconv.Atoi(os.Args[2])
		made := 0
		for range n {
			if exec.Command("/proc/self/exe", "trap", "10", "0").Start() != nil {
				break
			}
			made++
		}
		fmt.Println("started", made)
		fmt.Println("ready")
		for {
			time.Sleep(time.Hour)
		}
	case "resolve": // resolve <name>
		ips, err := net.LookupHost(os.Args[2])
		if err != nil {
			fmt.Println("error:", err)
			os.Exit(1)
		}
		fmt.Println(strings.Join(ips, " "))
	case "pwd": // the folder it started in
		wd, _ := os.Getwd()
		fmt.Println(wd)
	case "write": // write <file> <text>
		if err := os.WriteFile(os.Args[2], []byte(os.Args[3]), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("wrote", os.Args[2])
	case "cat": // cat <files...>
		for _, f := range os.Args[2:] {
			b, err := os.ReadFile(f)
			if err != nil {
				fmt.Printf("%s: missing\n", f)
				continue
			}
			fmt.Printf("%s: %s\n", f, b)
		}
	case "copy": // copy: what comes in goes out, and then says how many bytes
		n, err := io.Copy(os.Stdout, os.Stdin)
		fmt.Fprintln(os.Stderr, n, err)
	case "flood": // flood <MB>: writes that much at once, a z at its very end, and ends
		mb, _ := strconv.Atoi(os.Args[2])
		os.Stdout.Write(append(bytes.Repeat([]byte{0xff}, mb<<20), 'z'))
	case "leave": // leave: writes, and leaves a program behind that holds its output open
		fmt.Println("bye")
		child := exec.Command("/proc/self/exe", "trap", "10", "0")
		child.Stdout = os.Stdout
		if err := child.Start(); err != nil {
			fmt.Println(err)
		}
	case "ledger": // ledger <folder>: writes the same number in the files a and z, one after the other, for ever
		a, err := os.Create(filepath.Join(os.Args[2], "a"))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		z, _ := os.Create(filepath.Join(os.Args[2], "z"))
		for i := 1; ; i++ {
			n := []byte(fmt.Sprintf("%012d", i))
			a.WriteAt(n, 0)
			z.WriteAt(n, 0)
			if i == 1 {
				fmt.Println("ready")
			}
		}
	case "trap": // trap <signal number> <exit code>: exits with the code on that signal (code -1: never exits)
		n, _ := strconv.Atoi(os.Args[2])
		code, _ := strconv.Atoi(os.Args[3])
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, syscall.Signal(n))
		fmt.Println("ready")
		for {
			<-ch
			if code >= 0 {
				os.Exit(code)
			}
		}
	case "parent": // parent <file>: like a shell running one command; the child records the signals it gets in <file>
		signal.Notify(make(chan os.Signal), syscall.SIGHUP) // survives SIGHUP, ends on SIGTERM
		child := exec.Command("/proc/self/exe", "record", os.Args[2])
		child.Stdout = os.Stdout
		if err := child.Run(); err != nil {
			os.Exit(1)
		}
	case "record": // record <file>: appends each SIGHUP and SIGTERM to <file>; exits on SIGTERM
		ch := make(chan os.Signal, 4)
		signal.Notify(ch, syscall.SIGHUP, syscall.SIGTERM)
		fmt.Println("ready")
		for s := range ch {
			f, _ := os.OpenFile(os.Args[2], os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
			fmt.Fprintln(f, s)
			f.Close()
			if s == syscall.SIGTERM {
				os.Exit(0)
			}
		}
	case "rm": // rm <paths...>: removes files and trees
		for _, p := range os.Args[2:] {
			if err := os.RemoveAll(p); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
		}
	case "renew": // renew <dir>: removes a directory and makes it again, empty
		if err := os.RemoveAll(os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if err := os.Mkdir(os.Args[2], 0o755); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "ls": // ls <paths...>: mode, symlink target or entries of each
		for _, p := range os.Args[2:] {
			fi, err := os.Lstat(p)
			if err != nil {
				fmt.Printf("%s: missing\n", p)
				continue
			}
			line := fmt.Sprintf("%s: %v", p, fi.Mode())
			if t, err := os.Readlink(p); err == nil {
				line += " -> " + t
			}
			if es, err := os.ReadDir(p); err == nil {
				var names []string
				for _, e := range es {
					names = append(names, e.Name())
				}
				line += " [" + strings.Join(names, " ") + "]"
			}
			fmt.Println(line)
		}
	}
}

// termSize asks the terminal on stdin for its size; an error means stdin is
// not a terminal.
func termSize() (rows, cols uint16, err error) {
	var ws struct{ Row, Col, X, Y uint16 }
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, 0, syscall.TIOCGWINSZ, uintptr(unsafe.Pointer(&ws))); e != 0 {
		return 0, 0, e
	}
	return ws.Row, ws.Col, nil
}

func sessionLeader() bool {
	sid, _, _ := syscall.Syscall(syscall.SYS_GETSID, 0, 0, 0)
	return int(sid) == os.Getpid()
}
