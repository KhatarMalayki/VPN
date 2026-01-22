//go:build !windows && !linux

package main

type TunDevice interface {
	ReadPacket() ([]byte, error)
	WritePacket([]byte) error
	Close() error
	Name() string
	MTU() int
}

func OpenTun(name, ip string, mtu int) (TunDevice, error) {
	return nil, nil
}
