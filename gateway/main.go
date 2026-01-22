package main

import (
	"encoding/json"
	"flag"
	"log"
	"net"
	"net/url"
	"os"
	"os/signal"
	"time"
	"syscall"

	"github.com/gorilla/websocket"

	"overlayvpn/internal/proto"
)

func main() {
	cfgPath := flag.String("config", "gateway-config.json", "gateway config path")
	flag.Parse()

	cfg, err := LoadGatewayConfig(*cfgPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	tun, err := OpenTun("", cfg.OverlayIP, cfg.MTU)
	if err != nil {
		log.Fatalf("open tun: %v", err)
	}
	defer tun.Close()
	log.Printf("gateway TUN up: %s MTU=%d", tun.Name(), tun.MTU())

	stop := make(chan struct{})
	go runTunnel(cfg, tun, stop)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh
	close(stop)
	time.Sleep(1 * time.Second)
}

func runTunnel(cfg *GatewayConfig, tun TunDevice, stop <-chan struct{}) {
	backoff := time.Second
	for {
		select {
		case <-stop:
			return
		default:
		}

		if err := runTunnelOnce(cfg, tun, stop); err != nil {
			log.Printf("tunnel error: %v", err)
		}
		select {
		case <-stop:
			return
		case <-time.After(backoff):
		}
		if backoff < 30*time.Second {
			backoff *= 2
		}
	}
}

func runTunnelOnce(cfg *GatewayConfig, tun TunDevice, stop <-chan struct{}) error {
	u, err := url.Parse(cfg.RelayURL)
	if err != nil {
		return err
	}
	dialer := websocket.Dialer{}
	conn, _, err := dialer.Dial(u.String(), nil)
	if err != nil {
		return err
	}
	defer conn.Close()

	log.Printf("connected to relay %s", cfg.RelayURL)

	// send REGISTER frame
	regPayload := map[string]string{
		"device_id":    cfg.DeviceID,
		"device_type":  "gateway",
		"site_id":      cfg.SiteID,
		"overlay_ip":   cfg.OverlayIP,
		"device_token": cfg.DeviceToken,
	}
	payloadBytes, err := json.Marshal(regPayload)
	if err != nil {
		return err
	}
	regFrame := &proto.Frame{
		Type:    proto.FrameTypeRegister,
		SrcIP:   net.ParseIP(cfg.OverlayIP),
		DstIP:   net.IPv4zero,
		Payload: payloadBytes,
	}
	frameBytes, err := regFrame.MarshalBinary()
	if err != nil {
		return err
	}
	if err := conn.WriteMessage(websocket.BinaryMessage, frameBytes); err != nil {
		return err
	}

	// reader and writer loops
	wsErr := make(chan error, 1)
	go func() {
		wsErr <- gatewayReadLoop(conn, tun)
	}()
	go func() {
		wsErr <- gatewayWriteLoop(conn, tun, cfg)
	}()

	keepaliveTicker := time.NewTicker(time.Duration(cfg.KeepaliveSeconds) * time.Second)
	defer keepaliveTicker.Stop()

	for {
		select {
		case <-stop:
			return nil
		case err := <-wsErr:
			if err != nil {
				return err
			}
			return nil
		case <-keepaliveTicker.C:
			ping := &proto.Frame{
				Type:    proto.FrameTypePing,
				SrcIP:   net.ParseIP(cfg.OverlayIP),
				DstIP:   net.IPv4zero,
				Payload: nil,
			}
			b, err := ping.MarshalBinary()
			if err == nil {
				_ = conn.WriteMessage(websocket.BinaryMessage, b)
			}
		}
	}
}

func gatewayReadLoop(conn *websocket.Conn, tun TunDevice) error {
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			return err
		}
		var fr proto.Frame
		if err := fr.UnmarshalBinary(data); err != nil {
			continue
		}
		if fr.Type != proto.FrameTypePacket {
			continue
		}
		if len(fr.Payload) == 0 {
			continue
		}
		if err := tun.WritePacket(fr.Payload); err != nil {
			return err
		}
	}
}

func gatewayWriteLoop(conn *websocket.Conn, tun TunDevice, cfg *GatewayConfig) error {
	overlayIP := net.ParseIP(cfg.OverlayIP)
	for {
		pkt, err := tun.ReadPacket()
		if err != nil {
			return err
		}
		if len(pkt) < 20 {
			continue
		}
		// IPv4 dest is bytes 16-19
		dst := net.IPv4(pkt[16], pkt[17], pkt[18], pkt[19])
		fr := &proto.Frame{
			Type:    proto.FrameTypePacket,
			SrcIP:   overlayIP,
			DstIP:   dst,
			Payload: pkt,
		}
		b, err := fr.MarshalBinary()
		if err != nil {
			continue
		}
		if err := conn.WriteMessage(websocket.BinaryMessage, b); err != nil {
			return err
		}
	}
}
