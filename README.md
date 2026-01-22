# OverlayVPN – HTTPS/WSS Full L3 Overlay Tunnel

This monorepo contains a minimal, VPN-like L3 overlay system that:

- **Looks like normal HTTPS/WSS traffic (TCP 443)**
- **Implements its own simple tunnel protocol** (no WireGuard/OpenVPN/IPsec)
- **Connects multiple branch LANs and remote Windows laptops** via a **cloud relay**
- Uses **TUN/Wintun** interfaces for real L3 routing

Topology (hub-and-spoke):

- Laptop Clients (Windows) → Cloud Relay (public VPS, TCP 443 HTTPS/WSS) ← On-Prem Gateways (Windows/Linux)

---

## WHAT YOU MUST CUSTOMIZE

Before running anything, edit the configs to set **your own values**. Never hardcode secrets or your real hostnames in code.

- **Relay hostname/IP and RELAY_URL**
  - In all configs, `relay_url` must be set to your relay HTTPS endpoint, e.g.:
    - `wss://<YOURNAME>.duckdns.org/ws`
    - `wss://<PUBLIC_IP>/ws`

- **Enrollment key** (master key for auto-enrollment)
  - In `relay-config.json`: set `"enrollment_key": "CHANGE_ME_STRONG_RANDOM"`.
  - Used by `/enroll` to issue per-device tokens and overlay IPs.

- **Admin token for routes API**
  - In `relay-config.json`: set `"admin_token": "CHANGE_ME_ADMIN_TOKEN"`.
  - Required in header `X-Admin-Token` for `POST /routes`.

- **Site IDs**
  - Assign a short ID per site, e.g. `siteA`, `siteB`, `hq`.
  - Used in:
    - Relay `/enroll` payloads
    - `gateway-*.json` and `client-example.json` configs

- **Overlay CIDR and pools**
  - In `relay-config.json`: set `"overlay_cidr": "100.64.0.0/16"` (example).
  - The relay deterministically maps `device_id` → overlay IP inside this CIDR.
  - Ensure it does **not overlap** with your physical LAN address spaces.

- **LAN subnets per site**
  - In `gateway-siteX.json`: set `"advertised_subnets"` to each site’s LAN CIDRs, e.g. `"192.168.10.0/24"`.
  - Populate `"allowed_peer_subnets"` as the remote LANs this gateway should route to.

- **Client allowed subnets**
  - In `client-example.json`: set `"allowed_peer_subnets"` to internal networks you want laptops to reach via the overlay.

- **Firewall outbound 443 requirements**
  - Allow **outbound TCP 443** from:
    - Cloud relay to the Internet (for cert management if using ACME/Let’s Encrypt via reverse proxy).
    - Gateways (Linux/Windows) **to the relay** (TCP 443 only).
    - Clients (Windows laptops) **to the relay** (TCP 443 only).
  - There is **no UDP** and **no custom VPN protocol signatures** – just WSS.

- **TLS certificates for HTTPS 443**
  - The relay supports:
    - Direct TLS (`ListenAndServeTLS`) if you provide `tls_cert_file` and `tls_key_file`.
    - Or plain HTTP behind an external TLS terminator (Nginx, Caddy, HAProxy) that offloads HTTPS.
  - Options:
    - **Public hostname** (e.g. DuckDNS + Let’s Encrypt) terminating at Nginx/Caddy, proxying `/ws`, `/enroll`, `/routes`, `/health` to the Go relay.
    - **Self-signed cert** for lab/testing; configure gateways/clients to trust it.

- **Wintun DLL placement (Windows)**
  - Download Wintun from: https://www.wintun.net/
  - Place `wintun.dll` **next to the executable** (`gateway.exe`/`client.exe`) or in a directory on `PATH`.
  - The Go bindings expect `wintun.dll` to be loadable via standard Windows DLL search paths.

---

## Repository Layout

- **`/relay`**
  - `main.go` – HTTP/HTTPS/WSS server (`/ws`, `/enroll`, `/routes`, `/health`)
  - `config.go` – relay configuration loader
  - Uses shared:
    - `internal/proto` – tunnel frame format
    - `internal/storage` – storage interface + JSON/SQLite implementations

- **`/gateway`**
  - `main.go` – on-prem gateway agent (Windows/Linux)
  - `config.go` – gateway configuration loader
  - `tun_linux.go` – Linux `/dev/net/tun` implementation
  - `tun_windows.go` – Wintun implementation (Windows)
  - `tun.go` – fallback stub for non-Linux/non-Windows
  - `gateway.service` – example systemd unit file
  - `install_service.ps1` / `uninstall_service.ps1` – example Windows service helpers

- **`/client`** (Windows client agent)
  - `main.go` – Windows client tunnel agent
  - `config.go` – client configuration loader
  - `tun_windows.go` – Wintun implementation
  - `dpapi_windows.go` – DPAPI-based token storage (device token protected per-user or per-machine)
  - `routes_windows.go` – interface IP + static route configuration via `netsh` and `route` cmd
  - `install_service.ps1` / `uninstall_service.ps1` – example Windows service helpers
  - (Tray icon/UI is intentionally left minimal; see notes below.)

- **`/internal`**
  - `internal/proto/frame.go` – frame format and (un)marshal logic
  - `internal/storage` – storage interface + `jsonstore.go` + `sqlitestore.go`

- **Configs (root)**
  - `relay-config.json` – relay configuration
  - `gateway-siteA.json`, `gateway-siteB.json`, `gateway-siteC.json` – example gateway configs
  - `client-example.json` – example Windows laptop config

---

## Tunnel Protocol Overview

Single long-lived **WSS** connection per device.

Frame structure (IPv4 MVP):

- `version: uint8`
- `type: uint8` – REGISTER, PACKET, PING, PONG, ERROR
- `src_overlay_ip: 4 bytes` – overlay IPv4
- `dst_ip: 4 bytes` – destination IPv4 of **inner IP packet**
- `payload_len: uint16`
- `payload: raw IP bytes from TUN/Wintun`

Routing in relay:

- If `dst_ip` matches an **overlay client IP** → forward to that client session.
- Else, if `dst_ip` is inside a known **LAN subnet route** → forward to that gateway session.
- Else, drop.

Rate limiting per device:

- Configurable **max packets/sec** and **max packet size** in `relay-config.json`.

Keepalive:

- Periodic **PING/PONG** frames are exchanged from gateways/clients to keep connections alive and detect dead links.

---

## Storage Backends

Select via `storage_backend` in `relay-config.json`:

- `"sqlite"` – uses `relay.db` via `modernc.org/sqlite`.
- `"json"` – uses `devices.json` + `routes.json` with atomic writes.

Persisted fields per device:

- `device_id`
- `device_token_hash` (SHA-256; **never plaintext**)
- `device_type` – `gateway` or `client`
- `site_id`
- `overlay_ip`
- `enabled` (boolean; set false to revoke)
- `created_at`, `last_seen`

Routes (LAN subnet → gateway):

- `cidr` – e.g. `192.168.10.0/24`
- `gateway_id` – `device_id` of gateway
- `description` – optional

---

## Enrollment Flow (`/enroll`)

1. You provision a device with **device_id**, **device_type** (`gateway` or `client`), **site_id**, and the **enrollment key**.
2. Device (or an enrollment helper script) calls:

   ```http
   POST /enroll
   Content-Type: application/json

   {
     "device_id": "siteA-gw1",
     "device_type": "gateway",
     "site_id": "siteA",
     "enrollment_key": "<YOUR_ENROLLMENT_KEY>"
   }
   ```

3. Relay validates `enrollment_key` and:
   - Allocates an **overlay IP** from `overlay_cidr` (deterministic function of `device_id`).
   - Generates a random `device_token`.
   - Stores `SHA-256(device_token)` in storage.
   - Returns:

   ```json
   {
     "device_token": "<RANDOM_TOKEN>",
     "overlay_ip": "100.64.1.10",
     "routes": [ ... known LAN routes ... ]
   }
   ```

4. You **store the token securely**:
   - For gateways: in `gateway-siteX.json` as `device_token`.
   - For Windows clients: protect with DPAPI using `client.exe -init-token -token <TOKEN>`.

5. To **revoke** a device: set `enabled=false` for that `device_id` in the storage backend.

---

## Gateway Agent (Linux + Windows)

Responsibilities:

- Maintain an outbound **WSS 443** tunnel to the relay.
- Use a **TUN (Linux)** or **Wintun (Windows)** interface for full L3 routing.
- Forward IP packets:
  - LAN → overlay (to remote sites/clients)
  - Overlay → LAN (return traffic)
- Do **not** set a default route to the tunnel; only site-to-site / internal routes.

Key config (see `gateway-siteA.json`):

- `relay_url`: `wss://<RELAY_HOSTNAME_OR_IP>/ws`
- `device_id`, `device_token`, `site_id`, `overlay_ip`
- `advertised_subnets`: local LAN CIDRs behind this gateway
- `allowed_peer_subnets`: remote LANs this site may reach
- `mtu`, `keepalive_seconds`

### Linux service (systemd)

Example: `gateway/gateway.service` (edit paths):

```ini
[Unit]
Description=OverlayVPN Gateway
After=network.target

[Service]
ExecStart=/usr/local/bin/gateway -config /etc/overlayvpn/gateway-siteA.json
Restart=always
User=root

[Install]
WantedBy=multi-user.target
```

Install:

```bash
sudo cp gateway/gateway.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable gateway
sudo systemctl start gateway
```

### Windows service (gateway)

Use `gateway/install_service.ps1` / `uninstall_service.ps1` as starting points:

- `install_service.ps1` calls `New-Service` with the path to `gateway.exe -config C:\path\gateway-siteA.json`.
- Adjust service name, paths, and account as needed.

---

## Windows Laptop Client Agent

Responsibilities:

- Outbound **WSS 443** tunnel to relay.
- Wintun adapter for overlay IP.
- Installs **routes to allowed subnets** via the tunnel.
- **Token storage using DPAPI**:
  - Run once per user/machine to protect the device token into `token_file`.

Usage:

```powershell
# One-time: protect token
client.exe -config client-example.json -init-token -token <DEVICE_TOKEN_FROM_ENROLL>

# Run the client (foreground)
client.exe -config client-example.json
```

Example `client-example.json` shows placeholders for:

- `relay_url`
- `device_id`, `site_id`, `overlay_ip`
- `token_file` – path to DPAPI-protected token
- `allowed_peer_subnets` – remote LANs reachable by this laptop

### Windows service (client)

Use `client/install_service.ps1` / `uninstall_service.ps1` as starting points.

- Service command should be like:

  ```powershell
  client.exe -config C:\path\client-example.json
  ```

- Consider running as a dedicated low-privilege account with necessary network privileges.

### Tray icon / status

- This MVP focuses on the **service and tunnel logic**. A minimal tray icon can be added later using a Go GUI or systray library.
- You can expose simple status via logs or an optional local HTTP endpoint and have the tray poll it.

---

## Example Configs

See these example files (all with placeholders you must change):

- `relay-config.json`
- `gateway-siteA.json`
- `gateway-siteB.json`
- `gateway-siteC.json`
- `client-example.json`

They demonstrate **site IDs**, **overlay IPs**, and **LAN subnets** across three sample sites and one client.

---

## Building

You’ll need Go 1.21+.

Add the following dependencies to `go.mod` (if not already present):

```go
require (
    github.com/gorilla/websocket v1.5.1
    modernc.org/sqlite v1.26.0
    golang.org/x/sys v0.14.0
    golang.zx2c4.com/wintun v0.0.0-20230126152724-3f573a0c6a3c // or latest
)
```

Then build:

```bash
# Relay
cd relay
go build -o relay .

# Gateway
cd ../gateway
go build -o gateway .

# Client (Windows)
cd ../client
go build -o client.exe .
```

On Windows, ensure `wintun.dll` is present next to the `.exe` before running.

---

## Testing Steps (Lab Scenario)

1. **Deploy relay** on a public VPS (1 GB RAM is sufficient):
   - Configure `relay-config.json` with your `listen_addr`, TLS certs, `overlay_cidr`, `enrollment_key`, and storage backend.
   - Run `./relay -config relay-config.json` (or behind Nginx/Caddy on 443).

2. **Enroll two gateways and a client** via `/enroll`:
   - For each device (e.g. `siteA-gw1`, `siteB-gw1`, `laptop01`), POST to `/enroll` with the shared `enrollment_key`.
   - Capture `device_token` and `overlay_ip` from the response.
   - Fill the gateway/client configs with these values.

3. **Configure routes** on relay:
   - For each site LAN, call:

     ```http
     POST /routes
     X-Admin-Token: <ADMIN_TOKEN>
     Content-Type: application/json

     {"cidr": "192.168.10.0/24", "gateway_id": "siteA-gw1", "description": "Site A LAN"}
     ```

   - Repeat for Site B, Site C, etc.

4. **Start gateways**:
   - Linux: enable and start the `gateway` systemd service.
   - Windows: run `gateway.exe` directly first to verify, then install as a service.
   - Verify they connect by checking relay logs and `/routes` output.

5. **Start client** (Windows laptop):
   - Protect token with `-init-token` once.
   - Run `client.exe -config client-example.json`.
   - Confirm Wintun interface created and static routes added.

6. **Verify connectivity**:
   - From Site A LAN host → ping Site B LAN host.
   - From laptop → ping Site A/B LAN hosts.
   - Optionally test DNS/AD or internal web apps across the overlay.

7. **Check routing correctness**:
   - Confirm no **default route** points to the tunnel on gateways or clients.
   - Use `traceroute`/`tracert` to ensure site-to-site paths traverse the overlay.

---

## Out of Scope / Not Implemented

To stay within your constraints, the following are intentionally **not** implemented:

- No WireGuard/OpenVPN/IPsec, no UDP transport.
- No P2P mesh – strictly hub-and-spoke via the relay.
- No large admin dashboard – only basic JSON APIs.
- No full-featured GUI client – just service/CLI and simple route setup.

This should give you a solid, inspectable baseline that you can harden, extend (e.g. IPv6, mTLS, multi-relay HA), and integrate with your existing infrastructure.
