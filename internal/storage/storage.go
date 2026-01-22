package storage

import (
	"context"
	"time"
)

type DeviceType string

const (
	DeviceTypeGateway DeviceType = "gateway"
	DeviceTypeClient  DeviceType = "client"
)

type Device struct {
	DeviceID   string     `json:"device_id"`
	TokenHash  string     `json:"token_hash"`
	DeviceType DeviceType `json:"device_type"`
	SiteID     string     `json:"site_id"`
	OverlayIP  string     `json:"overlay_ip"`
	Enabled    bool       `json:"enabled"`
	CreatedAt  time.Time  `json:"created_at"`
	LastSeen   time.Time  `json:"last_seen"`
}

type Route struct {
	CIDR          string `json:"cidr"`
	GatewayID     string `json:"gateway_id"`
	Description   string `json:"description,omitempty"`
}

type Storage interface {
	Init(ctx context.Context) error

	CreateOrUpdateDevice(ctx context.Context, d *Device) error
	GetDevice(ctx context.Context, deviceID string) (*Device, error)
	UpdateDeviceLastSeen(ctx context.Context, deviceID string, ts time.Time) error
	ListDevices(ctx context.Context) ([]*Device, error)

	ListRoutes(ctx context.Context) ([]*Route, error)
	UpsertRoute(ctx context.Context, r *Route) error
}
