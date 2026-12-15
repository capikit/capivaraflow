package container

import (
	"fmt"
	"net/netip"
	"os"
	"syscall"
	"unsafe"
)

// tunFile is the container's eth0, kept open by init for the container's
// whole life: the device exists while a descriptor does, and the engine
// asks for it again when capivaraflow restarts.
var tunFile *os.File

const (
	tunSetIff = 0x400454ca
	iffTun    = 0x0001
	iffNoPi   = 0x1000
)

type ifreqFlags struct {
	name  [16]byte
	flags uint16
	_     [22]byte
}

type ifreqAddr struct {
	name [16]byte
	addr syscall.RawSockaddrInet4
	_    [8]byte
}

type ifreqMTU struct {
	name [16]byte
	mtu  int32
	_    [20]byte
}

// rtentry is struct rtentry on 64-bit Linux.
type rtentry struct {
	pad1    uint64
	dst     syscall.RawSockaddrInet4
	gateway syscall.RawSockaddrInet4
	genmask syscall.RawSockaddrInet4
	flags   uint16
	pad2    int16
	pad3    uint64
	pad4    uintptr
	metric  int16
	dev     *byte
	mtu     uint64
	window  uint64
	irtt    uint16
}

// setupEth0 creates eth0 as a TUN device in the container's network
// namespace, gives it its address and routes everything through it. It
// runs as root of the container's user namespace, which owns the network
// namespace, so no privilege on the host is needed.
func setupEth0(a netAddrs) error {
	p, err := netip.ParsePrefix(a.Address)
	if err != nil {
		return err
	}
	f, err := os.OpenFile("/dev/net/tun", os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("open /dev/net/tun: %w", err)
	}
	var req ifreqFlags
	copy(req.name[:], "eth0")
	req.flags = iffTun | iffNoPi
	if err := ioctl(int(f.Fd()), tunSetIff, unsafe.Pointer(&req)); err != nil {
		f.Close()
		return fmt.Errorf("create eth0: %w", err)
	}
	tunFile = f

	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)
	inet := func(ip [4]byte) syscall.RawSockaddrInet4 {
		return syscall.RawSockaddrInet4{Family: syscall.AF_INET, Addr: ip}
	}
	addr := ifreqAddr{addr: inet(p.Addr().As4())}
	copy(addr.name[:], "eth0")
	if err := ioctl(fd, syscall.SIOCSIFADDR, unsafe.Pointer(&addr)); err != nil {
		return fmt.Errorf("eth0 address: %w", err)
	}
	var m [4]byte
	for i := 0; i < p.Bits(); i++ {
		m[i/8] |= 0x80 >> (i % 8)
	}
	nm := ifreqAddr{addr: inet(m)}
	copy(nm.name[:], "eth0")
	if err := ioctl(fd, syscall.SIOCSIFNETMASK, unsafe.Pointer(&nm)); err != nil {
		return fmt.Errorf("eth0 netmask: %w", err)
	}
	if a.MTU > 0 {
		mt := ifreqMTU{mtu: int32(a.MTU)}
		copy(mt.name[:], "eth0")
		_ = ioctl(fd, syscall.SIOCSIFMTU, unsafe.Pointer(&mt))
	}
	up := ifreqFlags{}
	copy(up.name[:], "eth0")
	if err := ioctl(fd, syscall.SIOCGIFFLAGS, unsafe.Pointer(&up)); err != nil {
		return err
	}
	up.flags |= syscall.IFF_UP | syscall.IFF_RUNNING
	if err := ioctl(fd, syscall.SIOCSIFFLAGS, unsafe.Pointer(&up)); err != nil {
		return fmt.Errorf("eth0 up: %w", err)
	}
	// Default route: every other address goes out through eth0.
	dev := []byte("eth0\x00")
	rt := rtentry{dst: inet([4]byte{}), genmask: inet([4]byte{}), flags: syscall.RTF_UP, dev: &dev[0]}
	if err := ioctl(fd, syscall.SIOCADDRT, unsafe.Pointer(&rt)); err != nil {
		return fmt.Errorf("default route: %w", err)
	}
	return nil
}

func ioctl(fd int, req uintptr, arg unsafe.Pointer) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), req, uintptr(arg)); e != 0 {
		return e
	}
	return nil
}
