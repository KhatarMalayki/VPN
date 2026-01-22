package storage

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type JSONStoreConfig struct {
	DevicesPath string
	RoutesPath  string
}

type jsonStore struct {
	cfg JSONStoreConfig
	mu       sync.RWMutex
	devices  map[string]*Device
	routes   []*Route
}

func NewJSONStore(cfg JSONStoreConfig) Storage {
	return &jsonStore{
		cfg:     cfg,
		devices: make(map[string]*Device),
	}
}

func (s *jsonStore) Init(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.loadDevices(); err != nil {
		return err
	}
	if err := s.loadRoutes(); err != nil {
		return err
	}
	return nil
}

func (s *jsonStore) loadDevices() error {
	path := s.cfg.DevicesPath
	if path == "" {
		return errors.New("devices path not set")
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(b) == 0 {
		return nil
	}
	var list []*Device
	if err := json.Unmarshal(b, &list); err != nil {
		return err
	}
	for _, d := range list {
		if s.devices == nil {
			s.devices = make(map[string]*Device)
		}
		s.devices[d.DeviceID] = d
	}
	return nil
}

func (s *jsonStore) loadRoutes() error {
	path := s.cfg.RoutesPath
	if path == "" {
		return errors.New("routes path not set")
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(b) == 0 {
		return nil
	}
	var list []*Route
	if err := json.Unmarshal(b, &list); err != nil {
		return err
	}
	s.routes = list
	return nil
}

func (s *jsonStore) persistDevicesLocked() error {
	list := make([]*Device, 0, len(s.devices))
	for _, d := range s.devices {
		copy := *d
		list = append(list, &copy)
	}
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(s.cfg.DevicesPath, b)
}

func (s *jsonStore) persistRoutesLocked() error {
	b, err := json.MarshalIndent(s.routes, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(s.cfg.RoutesPath, b)
}

func atomicWriteFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (s *jsonStore) CreateOrUpdateDevice(ctx context.Context, d *Device) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if existing, ok := s.devices[d.DeviceID]; ok {
		d.CreatedAt = existing.CreatedAt
	}
	if d.CreatedAt.IsZero() {
		d.CreatedAt = time.Now().UTC()
	}
	s.devices[d.DeviceID] = d
	return s.persistDevicesLocked()
}

func (s *jsonStore) GetDevice(ctx context.Context, deviceID string) (*Device, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	d, ok := s.devices[deviceID]
	if !ok {
		return nil, errors.New("device not found")
	}
	copy := *d
	return &copy, nil
}

func (s *jsonStore) UpdateDeviceLastSeen(ctx context.Context, deviceID string, ts time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	d, ok := s.devices[deviceID]
	if !ok {
		return errors.New("device not found")
	}
	d.LastSeen = ts
	return s.persistDevicesLocked()
}

func (s *jsonStore) ListDevices(ctx context.Context) ([]*Device, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]*Device, 0, len(s.devices))
	for _, d := range s.devices {
		copy := *d
		out = append(out, &copy)
	}
	return out, nil
}

func (s *jsonStore) ListRoutes(ctx context.Context) ([]*Route, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]*Route, len(s.routes))
	for i, r := range s.routes {
		copy := *r
		out[i] = &copy
	}
	return out, nil
}

func (s *jsonStore) UpsertRoute(ctx context.Context, r *Route) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i, existing := range s.routes {
		if existing.CIDR == r.CIDR {
			s.routes[i] = r
			return s.persistRoutesLocked()
		}
	}
	s.routes = append(s.routes, r)
	return s.persistRoutesLocked()
}
