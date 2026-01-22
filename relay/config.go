package main

import (
	"encoding/json"
	"fmt"
	"os"
)

type StorageBackend string

const (
	StorageBackendSQLite StorageBackend = "sqlite"
	StorageBackendJSON   StorageBackend = "json"
)

type RelayConfig struct {
	ListenAddr          string         `json:"listen_addr"`
	TLSCertFile         string         `json:"tls_cert_file"`
	TLSKeyFile          string         `json:"tls_key_file"`
	StorageBackend      StorageBackend `json:"storage_backend"`
	SQLitePath          string         `json:"sqlite_path"`
	DevicesJSONPath     string         `json:"devices_json_path"`
	RoutesJSONPath      string         `json:"routes_json_path"`
	EnrollmentKey       string         `json:"enrollment_key"`
	AdminToken          string         `json:"admin_token"`
	OverlayCIDR         string         `json:"overlay_cidr"`
	MaxPacketsPerSecond int            `json:"max_packets_per_second"`
	MaxPacketBytes      int            `json:"max_packet_bytes"`
}

func LoadConfig(path string) (*RelayConfig, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	var cfg RelayConfig
	if err := json.Unmarshal(b, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = ":443"
	}
	if cfg.MaxPacketsPerSecond == 0 {
		cfg.MaxPacketsPerSecond = 1000
	}
	if cfg.MaxPacketBytes == 0 {
		cfg.MaxPacketBytes = 65535
	}
	return &cfg, nil
}
