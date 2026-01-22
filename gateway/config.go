package main

import (
	"encoding/json"
	"fmt"
	"os"
)

type GatewayConfig struct {
	RelayURL          string   `json:"relay_url"`
	DeviceID          string   `json:"device_id"`
	DeviceToken       string   `json:"device_token"`
	SiteID            string   `json:"site_id"`
	OverlayIP         string   `json:"overlay_ip"`
	AdvertisedSubnets []string `json:"advertised_subnets"`
	AllowedPeerSubnets []string `json:"allowed_peer_subnets"`
	MTU               int      `json:"mtu"`
	KeepaliveSeconds  int      `json:"keepalive_seconds"`
}

func LoadGatewayConfig(path string) (*GatewayConfig, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read gateway config: %w", err)
	}
	var cfg GatewayConfig
	if err := json.Unmarshal(b, &cfg); err != nil {
		return nil, fmt.Errorf("parse gateway config: %w", err)
	}
	if cfg.KeepaliveSeconds == 0 {
		cfg.KeepaliveSeconds = 15
	}
	if cfg.MTU == 0 {
		cfg.MTU = 1400
	}
	return &cfg, nil
}
