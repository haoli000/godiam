# Operating diameterd

Start with the [daemon quick start](../README.md#run-the-daemon). For a
routing node rather than a local application, use the [DRA](dra-reference.md)
or [DEA](dea-reference.md) configuration instead. TCP is available on all
supported platforms; SCTP requires Linux.

## Credit-Control endpoint

This endpoint connects to a configured peer at startup and handles
[Credit-Control (RFC 4006)](https://www.rfc-editor.org/rfc/rfc4006) locally.
Replace the example peer identity and address with your own:

```yaml
identity: "diameter.example.com"
realm: "example.com"

listen:
  port: 3868
  enable_tcp: true

local:
  vendor_id: 0
  product_name: "godiam"
  watchdog_interval: 30s

peers:
  - identity: "peer.example.com"
    realm: "example.com"
    addresses:
      - "192.168.1.100"
    connect_on_start: true
    persistent: true

applications:
  - id: 4
    type: auth

extensions:
  - name: app_cc
```

To add management and monitoring to this endpoint, append the entries below
to the **same** `extensions` list as `app_cc`. Do not repeat the YAML key.

## Dynamic extension management

Enable `admin_api` in the existing `extensions:` list to manage extensions
compiled into the daemon. Available operations depend on each extension's
capabilities. This does not load new Go code or reload the whole YAML file.

### Admin API

The `admin_api` extension starts an HTTP server (default `127.0.0.1:9001`) exposing management endpoints:

| Method | Path                                | Description                                  |
| ------ | ----------------------------------- | -------------------------------------------- |
| GET    | `/api/v1/extensions`                | List all extensions with state               |
| GET    | `/api/v1/extensions/{name}`         | Get single extension detail                  |
| POST   | `/api/v1/extensions/{name}/enable`  | Enable with optional config body             |
| POST   | `/api/v1/extensions/{name}/disable` | Disable (requires Stoppable)                 |
| PUT    | `/api/v1/extensions/{name}/config`  | Live reconfigure (requires Reconfigurable)   |
| POST   | `/api/v1/extensions/{name}/restart` | Disable + re-enable with optional new config |
| GET    | `/api/v1/extensions/{name}/health`  | Health check (requires HealthCheckable)      |
| GET    | `/api/v1/edge`                      | Inspect edge zones and partners               |

Add `?persist=true` to request a write of the active extension configuration
to the loaded YAML file. Check the daemon log for persistence errors: a
successful runtime change does not guarantee that the file was updated.

### Example Usage

```bash
# List all extensions and their states
curl http://localhost:9001/api/v1/extensions

# Enable an inactive extension (skip if dbg_monitor is already active)
curl -X POST http://localhost:9001/api/v1/extensions/dbg_monitor/enable \
  -d '{"config": {"port": 9000}}'

# Disable an extension
curl -X POST http://localhost:9001/api/v1/extensions/dbg_monitor/disable

# Live-reconfigure an active DEA screening extension
curl -X PUT http://localhost:9001/api/v1/extensions/dea_screening/config \
  -H 'Content-Type: application/json' -d '{"config":{"audit_log":true}}'

# Restart with new config and persist to disk
curl -X POST "http://localhost:9001/api/v1/extensions/dbg_monitor/restart?persist=true" \
  -H 'Content-Type: application/json' -d '{"config":{"port":9002}}'
```

### Extension Lifecycle Interfaces

Extensions can opt into dynamic management by implementing optional interfaces:

- **Stoppable** (`Stop() error`) -- required for disable/restart
- **Reconfigurable** (`Reconfigure(config map[string]interface{}) error`) -- required for live reconfiguration
- **HealthCheckable** (`HealthCheck() (string, map[string]interface{})`) -- required for health endpoint

An extension implementing only `Extension` can be enabled at startup or
through the API, but cannot be disabled or reconfigured live. The admin API
does not allow disabling or restarting itself.

### Admin configuration

To enable the admin API, add it to your `diameter.yaml`:

```yaml
extensions:
  - name: "admin_api"
    config:
      port: 9001           # default: 9001
      bind_address: "127.0.0.1"  # default: 127.0.0.1
```

## Prometheus Metrics

The `prom_metrics` extension exposes a Prometheus-compatible `/metrics` endpoint with Diameter-specific metrics, Go runtime stats, and process metrics.

### Metrics configuration

```yaml
extensions:
  - name: "prom_metrics"
    config:
      port: 9090           # default: 9090
```

### Exposed Metrics

| Metric | Type | Labels | Description |
| ------ | ---- | ------ | ----------- |
| `diameter_server_info` | gauge | identity, realm, version | Server identity (always 1) |
| `diameter_server_uptime_seconds` | gauge | | Seconds since server start |
| `diameter_peers_total` | gauge | | Peers currently tracked by the server, including dynamic peers |
| `diameter_peer_up` | gauge | peer, realm, zone, partner | 1 if peer connection is open |
| `diameter_peer_messages_sent_total` | gauge | peer, realm, zone, partner | Messages sent to peer |
| `diameter_peer_messages_received_total` | gauge | peer, realm, zone, partner | Messages received from peer |
| `diameter_peer_bytes_sent_total` | gauge | peer, realm, zone, partner | Bytes sent to peer |
| `diameter_peer_bytes_received_total` | gauge | peer, realm, zone, partner | Bytes received from peer |
| `diameter_peer_connection_duration_seconds` | gauge | peer, realm, zone, partner | Current connection duration |
| `diameter_routing_requests_total` | gauge | | Requests entering the router |
| `diameter_routing_relayed_total` | gauge | | Requests relayed to another peer |
| `diameter_routing_dispatched_total` | gauge | | Requests dispatched locally |
| `diameter_routing_errors_total` | gauge | | Routing errors |
| `diameter_routing_loops_detected_total` | gauge | | Loop detections |
| `diameter_routing_answers_relayed_total` | gauge | | Answers relayed back |
| `diameter_dictionary_vendors` | gauge | | Vendors in dictionary |
| `diameter_dictionary_applications` | gauge | | Applications in dictionary |
| `diameter_dictionary_avps` | gauge | | AVPs in dictionary |
| `diameter_dictionary_commands` | gauge | | Commands in dictionary |
| `diameter_extensions_total` | gauge | state | Extensions by state |
| `diameter_edge_zones` | gauge | role | Configured edge zones by role |
| `diameter_edge_partners` | gauge | zone | Configured roaming partners by zone |
| `diameter_edge_partner_peers_up` | gauge | partner, zone | Connected peers per partner |

Standard Go runtime metrics (`go_*`) and process metrics (`process_*`) are also included.

### Example

```bash
curl http://localhost:9090/metrics
```
