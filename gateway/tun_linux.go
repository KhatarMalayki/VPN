//go:build linux

package main

import (
	"os"
	"unsafe"

	"golang.org/x/sys/unix"
)

type linuxTun struct {
	f   *os.File
	mtu int
	name string
}

func OpenTun(name, ip string, mtu int) (TunDevice, error) {
	if name == "" {
		name = "ovgw0"
	}
	f, err := os.OpenFile("/dev/net/tun", os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	var ifr [unix.IFNAMSIZ]byte
	copy(ifr[:], []byte(name))
	req := struct {
		Name  [unix.IFNAMSIZ]byte
		Flags uint16
		Pad   [40 - unix.IFNAMSIZ]byte
	}{Flags: unix.IFF_TUN | unix.IFF_NO_PI}
	copy(req.Name[:], ifr[:])
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, f.Fd(), uintptr(unix.TUNSETIFF), uintptr(unsafe.Pointer(&req)))
	if errno != 0 {
		f.Close()
		return nil, errno
	}
	if mtu <= 0 {
		mtu = 1400
	}
	return &linuxTun{f: f, mtu: mtu, name: name}, nil
}

func (t *linuxTun) ReadPacket() ([]byte, error) {
	buf := make([]byte, 65535)
	n, err := t.f.Read(buf)
	if err != nil {
		return nil, err
	}
	return buf[:n], nil
}

func (t *linuxTun) WritePacket(p []byte) error {
	_, err := t.f.Write(p)
	return err
}

func (t *linuxTun) Close() error {
	return t.f.Close()
}

func (t *linuxTun) Name() string {
	return t.name
}

func (t *linuxTun) MTU() int {
	return t.mtu
}
