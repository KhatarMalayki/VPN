//go:build windows

package main

import (
	"encoding/binary"
	"os"

	"golang.org/x/sys/windows"
)

type dataBlob struct {
	cbData uint32
	pbData *byte
}

func protectData(data []byte) ([]byte, error) {
	var inBlob dataBlob
	if len(data) > 0 {
		inBlob.cbData = uint32(len(data))
		inBlob.pbData = &data[0]
	}
	var outBlob dataBlob
	err := windows.CryptProtectData((*windows.DataBlob)(unsafe.Pointer(&inBlob)), nil, nil, 0, nil, 0, (*windows.DataBlob)(unsafe.Pointer(&outBlob)))
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(outBlob.pbData))))

	b := make([]byte, outBlob.cbData)
	copy(b, (*[1 << 30]byte)(unsafe.Pointer(outBlob.pbData))[:outBlob.cbData:outBlob.cbData])
	return b, nil
}

func unprotectData(data []byte) ([]byte, error) {
	var inBlob dataBlob
	if len(data) > 0 {
		inBlob.cbData = uint32(len(data))
		inBlob.pbData = &data[0]
	}
	var outBlob dataBlob
	err := windows.CryptUnprotectData((*windows.DataBlob)(unsafe.Pointer(&inBlob)), nil, nil, 0, nil, 0, (*windows.DataBlob)(unsafe.Pointer(&outBlob)))
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(outBlob.pbData))))

	b := make([]byte, outBlob.cbData)
	copy(b, (*[1 << 30]byte)(unsafe.Pointer(outBlob.pbData))[:outBlob.cbData:outBlob.cbData])
	return b, nil
}

func SaveTokenDPAPI(path, token string) error {
	enc, err := protectData([]byte(token))
	if err != nil {
		return err
	}
	return os.WriteFile(path, enc, 0o600)
}

func LoadTokenDPAPI(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	dec, err := unprotectData(b)
	if err != nil {
		return "", err
	}
	return string(dec), nil
}
