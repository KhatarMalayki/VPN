package proto

import (
	"encoding/binary"
	"errors"
	"net"
)

const (
	FrameVersion       = 1
	FrameTypeRegister  = 1
	FrameTypePacket    = 2
	FrameTypePing      = 3
	FrameTypePong      = 4
	FrameTypeError     = 5
	MaxFramePayloadLen = 64 * 1024
)

var (
	ErrFrameTooShort   = errors.New("frame too short")
	ErrFrameTooLarge   = errors.New("frame payload too large")
	ErrFrameBadVersion = errors.New("unsupported frame version")
)

type Frame struct {
	Version uint8
	Type    uint8
	SrcIP   net.IP // overlay IPv4, 4 bytes on the wire
	DstIP   net.IP // IPv4 dest of inner packet
	Payload []byte // raw IP packet
}

func (f *Frame) MarshalBinary() ([]byte, error) {
	if len(f.Payload) > MaxFramePayloadLen {
		return nil, ErrFrameTooLarge
	}
	buf := make([]byte, 1+1+4+4+2+len(f.Payload))
	buf[0] = FrameVersion
	buf[1] = f.Type
	copy(buf[2:6], f.SrcIP.To4())
	copy(buf[6:10], f.DstIP.To4())
	binary.BigEndian.PutUint16(buf[10:12], uint16(len(f.Payload)))
	copy(buf[12:], f.Payload)
	return buf, nil
}

func (f *Frame) UnmarshalBinary(data []byte) error {
	if len(data) < 12 {
		return ErrFrameTooShort
	}
	if data[0] != FrameVersion {
		return ErrFrameBadVersion
	}
	plen := int(binary.BigEndian.Uint16(data[10:12]))
	if plen != len(data)-12 {
		return ErrFrameTooShort
	}
	if plen > MaxFramePayloadLen {
		return ErrFrameTooLarge
	}
	f.Version = data[0]
	f.Type = data[1]
	f.SrcIP = net.IPv4(data[2], data[3], data[4], data[5])
	f.DstIP = net.IPv4(data[6], data[7], data[8], data[9])
	f.Payload = make([]byte, plen)
	copy(f.Payload, data[12:])
	return nil
}
