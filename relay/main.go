package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/gorilla/websocket"

	"overlayvpn/internal/proto"
	"overlayvpn/internal/storage"
)

type deviceSession struct {
	device   *storage.Device
	conn     *websocket.Conn
	out      chan []byte
	lastSeen time.Time

	// rate limiting
	windowStart time.Time
	packetCount int
}

type relayServer struct {
	cfg          *RelayConfig
	store        storage.Storage
	overlayNet   *net.IPNet
	maxPPS       int
	maxPacketLen int

	mu           sync.RWMutex
	byDeviceID   map[string]*deviceSession
	byOverlayIP  map[string]*deviceSession
	routes       []*routeEntry
}

type routeEntry struct {
	net       *net.IPNet
	gatewayID string
}

func newRelayServer(cfg *RelayConfig, store storage.Storage) (*relayServer, error) {
	_, ipnet, err := net.ParseCIDR(cfg.OverlayCIDR)
	if err != nil {
		return nil, fmt.Errorf("invalid overlay_cidr: %w", err)
	}
	return &relayServer{
		cfg:          cfg,
		store:        store,
		overlayNet:   ipnet,
		maxPPS:       cfg.MaxPacketsPerSecond,
		maxPacketLen: cfg.MaxPacketBytes,
		byDeviceID:   make(map[string]*deviceSession),
		byOverlayIP:  make(map[string]*deviceSession),
	}, nil
}

func (s *relayServer) loadRoutes(ctx context.Context) error {
	stored, err := s.store.ListRoutes(ctx)
	if err != nil {
		return err
	}
	var entries []*routeEntry
	for _, r := range stored {
		_, n, err := net.ParseCIDR(r.CIDR)
		if err != nil {
			continue
		}
		entries = append(entries, &routeEntry{net: n, gatewayID: r.GatewayID})
	}
	s.mu.Lock()
	s.routes = entries
	s.mu.Unlock()
	return nil
}

func (s *relayServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (s *relayServer) handleRoutes(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if r.Method == http.MethodGet {
		routes, err := s.store.ListRoutes(ctx)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(routes)
		return
	}
	if r.Method == http.MethodPost {
		if r.Header.Get("X-Admin-Token") != s.cfg.AdminToken || s.cfg.AdminToken == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var body storage.Route
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if body.CIDR == "" || body.GatewayID == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if err := s.store.UpsertRoute(ctx, &body); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if err := s.loadRoutes(ctx); err != nil {
			log.Printf("reload routes: %v", err)
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.WriteHeader(http.StatusMethodNotAllowed)
}

type enrollRequest struct {
	DeviceID      string             `json:"device_id"`
	DeviceType    storage.DeviceType `json:"device_type"`
	SiteID        string             `json:"site_id"`
	EnrollmentKey string             `json:"enrollment_key"`
}

type enrollResponse struct {
	DeviceToken string        `json:"device_token"`
	OverlayIP   string        `json:"overlay_ip"`
	Routes      []*storage.Route `json:"routes"`
}

func (s *relayServer) handleEnroll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req enrollRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if req.EnrollmentKey == "" || req.EnrollmentKey != s.cfg.EnrollmentKey {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if req.DeviceID == "" || req.SiteID == "" || (req.DeviceType != storage.DeviceTypeGateway && req.DeviceType != storage.DeviceTypeClient) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	ctx := r.Context()

	overlayIP, err := s.allocateOverlayIP(ctx, req.DeviceID)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	plainToken, err := generateToken(32)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	hash := hashToken(plainToken)
	now := time.Now().UTC()
	dev := &storage.Device{
		DeviceID:   req.DeviceID,
		TokenHash:  hash,
		DeviceType: req.DeviceType,
		SiteID:     req.SiteID,
		OverlayIP:  overlayIP,
		Enabled:    true,
		CreatedAt:  now,
		LastSeen:   now,
	}
	if err := s.store.CreateOrUpdateDevice(ctx, dev); err != nil {
		log.Printf("store device: %v", err)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	routes, _ := s.store.ListRoutes(ctx)
	resp := enrollResponse{
		DeviceToken: plainToken,
		OverlayIP:   overlayIP,
		Routes:      routes,
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func generateToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hashToken(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:])
}

func (s *relayServer) allocateOverlayIP(ctx context.Context, deviceID string) (string, error) {
	// Simple deterministic allocation: hash of deviceID mapped into overlay range
	h := sha256.Sum256([]byte(deviceID))
	base := s.overlayNet.IP.To4()
	maskOnes, _ := s.overlayNet.Mask.Size()
	hostBits := 32 - maskOnes
	var host uint32
	for i := 0; i < 4; i++ {
		host = (host << 8) | uint32(h[i])
	}
	if hostBits < 32 {
		host = host & ((1 << uint(hostBits)) - 1)
	}
	baseInt := ipToUint32(base)
	ipInt := baseInt + host
	ip := uint32ToIP(ipInt)
	if !s.overlayNet.Contains(ip) {
		return "", fmt.Errorf("no ip in pool")
	}
	return ip.String(), nil
}

func ipToUint32(ip net.IP) uint32 {
	v4 := ip.To4()
	if v4 == nil {
		return 0
	}
	return uint32(v4[0])<<24 | uint32(v4[1])<<16 | uint32(v4[2])<<8 | uint32(v4[3])
}

func uint32ToIP(v uint32) net.IP {
	return net.IPv4(byte(v>>24), byte(v>>16), byte(v>>8), byte(v))
}

func (s *relayServer) handleWS(w http.ResponseWriter, r *http.Request) {
	upgrader := websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool { return true },
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("upgrade: %v", err)
		return
	}
	defer conn.Close()

	_, regData, err := conn.ReadMessage()
	if err != nil {
		log.Printf("read register frame: %v", err)
		return
	}
	var fr proto.Frame
	if err := fr.UnmarshalBinary(regData); err != nil {
		log.Printf("bad register frame: %v", err)
		return
	}
	if fr.Type != proto.FrameTypeRegister {
		log.Printf("first frame not REGISTER")
		return
	}
	var regPayload struct {
		DeviceID   string `json:"device_id"`
		DeviceType string `json:"device_type"`
		SiteID     string `json:"site_id"`
		OverlayIP  string `json:"overlay_ip"`
		Token      string `json:"device_token"`
	}
	if err := json.Unmarshal(fr.Payload, &regPayload); err != nil {
		log.Printf("bad register payload: %v", err)
		return
	}
	ctx := r.Context()
	dev, err := s.store.GetDevice(ctx, regPayload.DeviceID)
	if err != nil || !dev.Enabled {
		log.Printf("unknown or disabled device %s", regPayload.DeviceID)
		return
	}
	if hashToken(regPayload.Token) != dev.TokenHash {
		log.Printf("invalid token for %s", regPayload.DeviceID)
		return
	}
	if dev.OverlayIP != regPayload.OverlayIP {
		log.Printf("overlay ip mismatch for %s", regPayload.DeviceID)
		return
	}

	sess := &deviceSession{
		device:      dev,
		conn:        conn,
		out:         make(chan []byte, 1024),
		lastSeen:    time.Now(),
		windowStart: time.Now(),
	}

	s.registerSession(sess)
	defer s.unregisterSession(sess)

	go s.writer(sess)
	s.reader(sess)
}

func (s *relayServer) registerSession(sess *deviceSession) {
	ip := net.ParseIP(sess.device.OverlayIP).String()
	s.mu.Lock()
	defer s.mu.Unlock()
	if old := s.byDeviceID[sess.device.DeviceID]; old != nil {
		old.conn.Close()
	}
	s.byDeviceID[sess.device.DeviceID] = sess
	s.byOverlayIP[ip] = sess
}

func (s *relayServer) unregisterSession(sess *deviceSession) {
	ip := net.ParseIP(sess.device.OverlayIP).String()
	s.mu.Lock()
	if cur := s.byDeviceID[sess.device.DeviceID]; cur == sess {
		delete(s.byDeviceID, sess.device.DeviceID)
	}
	if cur := s.byOverlayIP[ip]; cur == sess {
		delete(s.byOverlayIP, ip)
	}
	s.mu.Unlock()
	close(sess.out)
}

func (s *relayServer) writer(sess *deviceSession) {
	for msg := range sess.out {
		if err := sess.conn.WriteMessage(websocket.BinaryMessage, msg); err != nil {
			log.Printf("write error for %s: %v", sess.device.DeviceID, err)
			return
		}
	}
}

func (s *relayServer) reader(sess *deviceSession) {
	ctx := context.Background()
	for {
		_, data, err := sess.conn.ReadMessage()
		if err != nil {
			log.Printf("read error for %s: %v", sess.device.DeviceID, err)
			return
		}
		var fr proto.Frame
		if err := fr.UnmarshalBinary(data); err != nil {
			continue
		}
		if len(fr.Payload) > s.maxPacketLen {
			continue
		}
		if !s.allowPacket(sess) {
			continue
		}
		sess.lastSeen = time.Now()
		_ = s.store.UpdateDeviceLastSeen(ctx, sess.device.DeviceID, sess.lastSeen)
		s.handleFrame(sess, &fr, data)
	}
}

func (s *relayServer) allowPacket(sess *deviceSession) bool {
	now := time.Now()
	if now.Sub(sess.windowStart) >= time.Second {
		sess.windowStart = now
		sess.packetCount = 0
	}
	if sess.packetCount >= s.maxPPS {
		return false
	}
	sess.packetCount++
	return true
}

func (s *relayServer) handleFrame(sess *deviceSession, fr *proto.Frame, raw []byte) {
	switch fr.Type {
	case proto.FrameTypePing:
		pong := *fr
		pong.Type = proto.FrameTypePong
		b, err := pong.MarshalBinary()
		if err == nil {
			select {
			case sess.out <- b:
			default:
			}
		}
	case proto.FrameTypePacket:
		s.forwardPacket(sess, fr, raw)
	case proto.FrameTypePong, proto.FrameTypeRegister, proto.FrameTypeError:
		// ignore
	}
}

func (s *relayServer) forwardPacket(sess *deviceSession, fr *proto.Frame, raw []byte) {
	dstIPStr := fr.DstIP.String()

	s.mu.RLock()
	if target, ok := s.byOverlayIP[dstIPStr]; ok {
		select {
		case target.out <- raw:
		default:
		}
		s.mu.RUnlock()
		return
	}
	routes := append([]*routeEntry(nil), s.routes...)
	byDevice := s.byDeviceID
	s.mu.RUnlock()

	for _, rt := range routes {
		if rt.net.Contains(fr.DstIP) {
			if gw := byDevice[rt.gatewayID]; gw != nil {
				select {
				case gw.out <- raw:
				default:
				}
			}
			return
		}
	}
}

func main() {
	configPath := flag.String("config", "relay-config.json", "path to relay config")
	flag.Parse()

	cfg, err := LoadConfig(*configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	ctx := context.Background()
	var store storage.Storage
	switch cfg.StorageBackend {
	case StorageBackendSQLite:
		store = storage.NewSQLiteStore(storage.SQLiteConfig{Path: cfg.SQLitePath})
	case StorageBackendJSON:
		store = storage.NewJSONStore(storage.JSONStoreConfig{
			DevicesPath: cfg.DevicesJSONPath,
			RoutesPath:  cfg.RoutesJSONPath,
		})
	default:
		log.Fatalf("invalid storage_backend: %s", cfg.StorageBackend)
	}
	if err := store.Init(ctx); err != nil {
		log.Fatalf("init storage: %v", err)
	}

	server, err := newRelayServer(cfg, store)
	if err != nil {
		log.Fatalf("init relay: %v", err)
	}
	if err := server.loadRoutes(ctx); err != nil {
		log.Printf("load routes: %v", err)
	}

	http.HandleFunc("/health", server.handleHealth)
	http.HandleFunc("/routes", server.handleRoutes)
	http.HandleFunc("/enroll", server.handleEnroll)
	http.HandleFunc("/ws", server.handleWS)

	httpServer := &http.Server{
		Addr: cfg.ListenAddr,
	}

	go func() {
		var err error
		if cfg.TLSCertFile != "" && cfg.TLSKeyFile != "" {
			log.Printf("relay listening on https %s", cfg.ListenAddr)
			err = httpServer.ListenAndServeTLS(cfg.TLSCertFile, cfg.TLSKeyFile)
		} else {
			log.Printf("relay listening on http %s (TLS OFF - for testing behind a TLS terminator)", cfg.ListenAddr)
			err = httpServer.ListenAndServe()
		}
		if err != nil && err != http.ErrServerClosed {
			log.Fatalf("server error: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh
	log.Printf("shutting down relay")
	ctxShutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(ctxShutdown)
}
