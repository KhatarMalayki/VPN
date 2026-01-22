package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	_ "modernc.org/sqlite"
)

type SQLiteConfig struct {
	Path string
}

type sqliteStore struct {
	cfg SQLiteConfig
	db  *sql.DB
}

func NewSQLiteStore(cfg SQLiteConfig) Storage {
	return &sqliteStore{cfg: cfg}
}

func (s *sqliteStore) Init(ctx context.Context) error {
	if s.cfg.Path == "" {
		return errors.New("sqlite path not set")
	}
	db, err := sql.Open("sqlite", s.cfg.Path)
	if err != nil {
		return err
	}
	s.db = db
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS devices (
			device_id TEXT PRIMARY KEY,
			token_hash TEXT NOT NULL,
			device_type TEXT NOT NULL,
			site_id TEXT NOT NULL,
			overlay_ip TEXT NOT NULL,
			enabled INTEGER NOT NULL,
			created_at TEXT NOT NULL,
			last_seen TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS routes (
			cidr TEXT PRIMARY KEY,
			gateway_id TEXT NOT NULL,
			description TEXT
		);`,
	}
	for _, q := range stmts {
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return nil
}

func (s *sqliteStore) CreateOrUpdateDevice(ctx context.Context, d *Device) error {
	if d.CreatedAt.IsZero() {
		d.CreatedAt = time.Now().UTC()
	}
	if d.LastSeen.IsZero() {
		d.LastSeen = d.CreatedAt
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO devices
		(device_id, token_hash, device_type, site_id, overlay_ip, enabled, created_at, last_seen)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(device_id) DO UPDATE SET
			token_hash=excluded.token_hash,
			device_type=excluded.device_type,
			site_id=excluded.site_id,
			overlay_ip=excluded.overlay_ip,
			enabled=excluded.enabled,
			last_seen=excluded.last_seen`,
		d.DeviceID, d.TokenHash, string(d.DeviceType), d.SiteID, d.OverlayIP,
		boolToInt(d.Enabled), d.CreatedAt.Format(time.RFC3339Nano), d.LastSeen.Format(time.RFC3339Nano))
	return err
}

func (s *sqliteStore) GetDevice(ctx context.Context, deviceID string) (*Device, error) {
	row := s.db.QueryRowContext(ctx, `SELECT device_id, token_hash, device_type, site_id, overlay_ip, enabled, created_at, last_seen FROM devices WHERE device_id=?`, deviceID)
	var d Device
	var dt string
	var lt string
	var enabledInt int
	if err := row.Scan(&d.DeviceID, &d.TokenHash, &d.DeviceType, &d.SiteID, &d.OverlayIP, &enabledInt, &dt, &lt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errors.New("device not found")
		}
		return nil, err
	}
	d.Enabled = enabledInt != 0
	createdAt, err := time.Parse(time.RFC3339Nano, dt)
	if err == nil {
		d.CreatedAt = createdAt
	}
	lastSeen, err := time.Parse(time.RFC3339Nano, lt)
	if err == nil {
		d.LastSeen = lastSeen
	}
	return &d, nil
}

func (s *sqliteStore) UpdateDeviceLastSeen(ctx context.Context, deviceID string, ts time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE devices SET last_seen=? WHERE device_id=?`, ts.Format(time.RFC3339Nano), deviceID)
	return err
}

func (s *sqliteStore) ListDevices(ctx context.Context) ([]*Device, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT device_id, token_hash, device_type, site_id, overlay_ip, enabled, created_at, last_seen FROM devices`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Device
	for rows.Next() {
		var d Device
		var dt string
		var lt string
		var enabledInt int
		if err := rows.Scan(&d.DeviceID, &d.TokenHash, &d.DeviceType, &d.SiteID, &d.OverlayIP, &enabledInt, &dt, &lt); err != nil {
			return nil, err
		}
		d.Enabled = enabledInt != 0
		if t, err := time.Parse(time.RFC3339Nano, dt); err == nil {
			d.CreatedAt = t
		}
		if t, err := time.Parse(time.RFC3339Nano, lt); err == nil {
			d.LastSeen = t
		}
		copy := d
		out = append(out, &copy)
	}
	return out, nil
}

func (s *sqliteStore) ListRoutes(ctx context.Context) ([]*Route, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT cidr, gateway_id, description FROM routes`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Route
	for rows.Next() {
		var r Route
		if err := rows.Scan(&r.CIDR, &r.GatewayID, &r.Description); err != nil {
			return nil, err
		}
		copy := r
		out = append(out, &copy)
	}
	return out, nil
}

func (s *sqliteStore) UpsertRoute(ctx context.Context, r *Route) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO routes (cidr, gateway_id, description) VALUES (?, ?, ?)
		ON CONFLICT(cidr) DO UPDATE SET gateway_id=excluded.gateway_id, description=excluded.description`,
		r.CIDR, r.GatewayID, r.Description)
	return err
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
