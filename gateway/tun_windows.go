//go:build windows

package main

import (
	"errors"

	"golang.zx2c4.com/wintun"
)

type wintunDevice struct {
	adapter *wintun.Adapter
	session wintun.Session
	mtu     int
	name    string
}

type TunDevice interface {
	ReadPacket() ([]byte, error)
	WritePacket([]byte) error
	Close() error
	Name() string
	MTU() int
}

func OpenTun(name, ip string, mtu int) (TunDevice, error) {
	if name == "" {
		name = "OverlayGateway"
	}
	adapter, err := wintun.OpenAdapter(name)
	if errors.Is(err, wintun.ErrNotFound) {
		adapter, err = wintun.CreateAdapter(name, "Wintun", nil)
	}
	if err != nil {
		return nil, err
	}
	session, err := adapter.StartSession(0x800000)
	if err != nil {
		adapter.Close()
		return nil, err
	}
	if mtu <= 0 {
		mtu = 1400
	}
	return &wintunDevice{adapter: adapter, session: session, mtu: mtu, name: name}, nil
}

func (t *wintunDevice) ReadPacket() ([]byte, error) {
	for {
		packet, err := t.session.ReceivePacket()
		if err != nil {
			return nil, err
		}
		if packet == nil {
			continue
		}
		b := make([]byte, len(packet))
		copy(b, packet)
		t.session.ReleaseReceivePacket(packet)
		return b, nil
	}
}

func (t *wintunDevice) WritePacket(p []byte) error {
	buf, err := t.session.AllocateSendPacket(len(p))
	if err != nil {
		return err
	}
	copy(buf, p)
	t.session.SendPacket(buf)
	return nil
}

func (t *wintunDevice) Close() error {
	t.session.End()
	return t.adapter.Close()
}

func (t *wintunDevice) Name() string {
	return t.name
}

func (t *wintunDevice) MTU() int {
	return t.mtu
}
