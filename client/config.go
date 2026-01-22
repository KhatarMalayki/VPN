package main

import (
	"encoding/json"
	"fmt"
	"os"
)

type ClientConfig struct {
	RelayURL         string   `json:"relay_url"`
	DeviceID         string   `json:"device_id"`
	SiteID           string   `json:"site_id"`
	OverlayIP        string   `json:"overlay_ip"`
	TokenFile        string   `json:"token_file"`
	AllowedSubnets   []string `json:"allowed_peer_subnets"`
	MTU              int      `json:"mtu"`
	KeepaliveSeconds int      `json:"keepalive_seconds"`
}

func LoadClientConfig(path string) (*ClientConfig, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read client config: %w", err)
	}
	var cfg ClientConfig
	if err := json.Unmarshal(b, &cfg); err != nil {
		return nil, fmt.Errorf("parse client config: %w", err)
	}
	if cfg.KeepaliveSeconds == 0 {
		cfg.KeepaliveSeconds = 15
	}
	if cfg.MTU == 0 {
		cfg.MTU = 1400
	}
	return &cfg, nil
}
