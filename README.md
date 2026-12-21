# godiam

[![CI](https://github.com/haoli000/godiam/actions/workflows/ci.yml/badge.svg)](https://github.com/haoli000/godiam/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/haoli000/godiam.svg)](https://pkg.go.dev/github.com/haoli000/godiam)
[![License](https://img.shields.io/badge/license-BSD--3--Clause-blue.svg)](LICENSE)

A Go implementation of the Diameter protocol (RFC 6733), ported from [freeDiameter](https://www.freediameter.net/).

## Overview

Use godiam as a Go protocol library, an application endpoint, a
[Diameter Routing Agent (DRA)](docs/dra-reference.md), or a
[Diameter Edge Agent (DEA)](docs/dea-reference.md). It supports:

- Message encoding/decoding (RFC 6733)
- Dictionary subsystem for protocol definitions
- Peer state machine with connection management
- CER/CEA, DWR/DWA, DPR/DPA handling
- YAML-based configuration
- Dynamic extension management via REST API
- Credit-Control Application (RFC 4006)
- Diameter Edge Agent: zones, roaming partners, ingress screening, topology
  hiding and per-partner rate limiting (see [docs/dea-reference.md](docs/dea-reference.md))

## Installation

Use Go 1.23 or later. To import the codec into an existing Go module:

```bash
go get github.com/haoli000/godiam/pkg/proto/message
```

To install the daemon without cloning the repository, run
`go install github.com/haoli000/godiam/cmd/diameterd@latest`.
The commands below assume a checkout at the repository root.

## Quick Start

### Using the Library

See the [executable example](pkg/proto/message/example_test.go) or run
`go test ./pkg/proto/message -run ExampleNewRequest -v`.

```go
package main

import (
    "fmt"
    "log"

    "github.com/haoli000/godiam/pkg/proto/message"
    "github.com/haoli000/godiam/pkg/proto/types"
)

func main() {
    // Minimal codec example, not a complete charging request
    msg := message.NewRequest(types.CmdCodeCreditControl, types.AppIDCreditControl)
    msg.AddAVP(message.NewUTF8StringAVP(types.AVPCodeSessionID, types.AVPFlagMandatory, "session123"))
    msg.AddAVP(message.NewDiameterIdentityAVP(types.AVPCodeOriginHost, types.AVPFlagMandatory, "client.example.com"))
    msg.AddAVP(message.NewDiameterIdentityAVP(types.AVPCodeOriginRealm, types.AVPFlagMandatory, "example.com"))

    // Encode to wire format
    data, err := msg.Encode()
    if err != nil {
        log.Fatal(err)
    }
    fmt.Printf("Encoded message: %d bytes\n", len(data))

    // Decode from wire format
    decoded, err := message.DecodeMessage(data)
    if err != nil {
        log.Fatal(err)
    }
    originHost, _ := decoded.GetOriginHost()
    fmt.Printf("Origin-Host: %s\n", originHost)
}
```

### Running the Daemon

```bash
# Build the daemon
go build -o diameterd ./cmd/diameterd

# Generate example configuration
./diameterd --gen-config > diameter.yaml

# Edit the configuration as needed
# Then run the daemon
./diameterd --config diameter.yaml
```

The generated example enables several application and debugging extensions.
Review its identity, peers and extension list before starting it. For a local
multi-node example, run `make -C tests/dra build test` with Docker.

### Custom extensions

**Migration:** replace `extension.Register(&myExtension{})` with a factory.
Each server gets its own instances, so rolling back a failed startup does not
stop another server's handlers.

```go
func init() {
    extension.Register(func() extension.Extension { return &myExtension{} })
}
```

The factory also runs during registration to discover the name. Allocate
resources in `Init` and release them in `Stop`. Import your extension package
in the executable so its `init` runs, then enable its `Name()` in YAML.
`extension.Get` and `GetAll` create new instances; use the server's
`GetExtensionManager()` to inspect running extensions. For local identity, use
`p.LocalConfig()` in peer handlers or `ctx.GetConfig()` during initialization.
`peer.SetLocalConfig` now only supplies a default for standalone peers.

### Configuration

This endpoint accepts a configured peer and handles Credit-Control locally.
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

## Project Structure

```plaintext
godiam/
├── cmd/diameterd/          # Main daemon
├── cmd/diameterc/          # Diameter client
├── cmd/diameterbench/      # Load generator
├── docs/                   # Routing, edge and development guides
├── examples/               # Usage examples
├── helm/godiam/            # Kubernetes chart
├── tests/                  # Docker integration and load suites
├── pkg/
│   ├── proto/              # Protocol library
│   │   ├── types/          # Core Diameter types
│   │   ├── dictionary/     # Dictionary subsystem
│   │   ├── radius/         # RADIUS packet codec
│   │   └── message/        # Message encoding/decoding
│   ├── core/               # Core framework
│   │   ├── config/         # Configuration
│   │   ├── edge/           # Edge agent zone/partner registry
│   │   ├── extension/      # Extension manager and lifecycle
│   │   ├── routing/        # Message routing engine
│   │   ├── peer/           # Peer state machine
│   │   ├── session/        # Session storage and expiry
│   │   ├── transport/      # TCP and platform-specific SCTP
│   │   └── server/         # Server implementation
│   └── extensions/         # Built-in extensions
│       ├── admin_api/      # REST API for extension management
│       ├── app_cc/         # Credit-Control Application
│       ├── app_gx/         # 3GPP Gx (Policy and Charging)
│       ├── app_s6a/        # 3GPP S6a (HSS interface)
│       ├── dbg_msg_timings/ # Request-to-answer latency tracking
│       ├── dea_ratelimit/  # Per-partner throttling (edge agent)
│       ├── dea_route/      # Partner-aware routing and failover (edge agent)
│       ├── dea_screening/  # GSMA FS.19 ingress screening (edge agent)
│       ├── dea_topohide/   # Topology hiding (edge agent)
│       ├── fifo_stats/    # Queue depth & time-in-queue statistics
│       ├── prom_metrics/   # Prometheus metrics endpoint
│       ├── rt_busypeers/   # Busy peer retry (TOO_BUSY failover)
│       ├── rt_deny_by_size/ # Message size limit enforcement
│       ├── rt_ereg/        # Regex-based routing
│       ├── rt_load_balance/ # Least-loaded peer selection
│       ├── rt_randomize/   # Random tie-breaking for equal peers
│       ├── rt_redirect/    # Redirect indication caching (RFC 6733 §6.12)
│       ├── rt_rewrite/     # AVP rewriting
│       └── ...             # See pkg/extensions/ for full list
└── go.mod
```

## Protocol references

- **RFC 6733** - Diameter Base Protocol
- **RFC 4006** - Diameter Credit-Control Application

godiam uses YAML configuration, Go dictionaries and extensions compiled into
the executable. TCP is available on all supported platforms; SCTP requires
Linux. See the [freeDiameter interoperability test](tests/dra_integration/README.md)
for the specific mixed-network scenario exercised in CI.

## Dynamic Extension Management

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

### Configuration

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

### Configuration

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

## Testing

```bash
make unit-test                              # Go tests with race detection
make -C tests/dra_integration build test    # freeDiameter interoperability
make -C tests/dea_perf build test           # Plain relay vs edge agent
make -C tests/endurance build test          # Failover and network recovery
make -C tests/dea_soak build test           # Load, churn and resource recovery
```

The `tests/` commands require Docker. See the [test guide](tests/README.md)
for all 15 suites, microbenchmarks, pass criteria and troubleshooting.

## More Examples

### Basic message codec

Load the dictionary and encode and decode a sample CCR without a network peer:

```bash
go run examples/basic/main.go
```

### HSS-Lite (S6a)

A simulated Home Subscriber Server (HSS) handling S6a Update-Location-Requests (ULR):

```bash
cd examples/hss_lite
go run main.go
```

This example simulates 3GPP S6a interface transactions with subscriber lookup and AVPs from TS 29.272.

## License

See [LICENSE](LICENSE).

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for setup and pull request checks.
