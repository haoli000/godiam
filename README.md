# godiam

[![CI](https://github.com/haoli000/godiam/actions/workflows/ci.yml/badge.svg)](https://github.com/haoli000/godiam/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/haoli000/godiam.svg)](https://pkg.go.dev/github.com/haoli000/godiam)
[![License](https://img.shields.io/badge/license-BSD--3--Clause-blue.svg)](LICENSE)

godiam implements [Diameter (RFC 6733)](https://www.rfc-editor.org/rfc/rfc6733)
in Go, ported from [freeDiameter](https://www.freediameter.net/). Use the
codec in your own application or run `diameterd` as an application endpoint,
Diameter Routing Agent (DRA) or Diameter Edge Agent (DEA).

## Installation

Use Go 1.23 or later. To import the codec into an existing Go module:

```bash
go get github.com/haoli000/godiam/pkg/proto/message
```

To install the daemon without cloning the repository, run
`go install github.com/haoli000/godiam/cmd/diameterd@latest`.
The commands below assume a checkout at the repository root.

## Quick Start

### Try the codec without a peer

```bash
go run examples/basic/main.go
```

This [example](examples/basic/main.go) loads a dictionary and encodes and
decodes a Credit-Control request. See the [minimal Go snippet](docs/architecture.md#message-codec)
or the [S6a HSS simulator](examples/hss_lite) for a full application example.

### Run the daemon

```bash
go build -o diameterd ./cmd/diameterd
./diameterd --gen-config > diameter.yaml
```

The generated example enables several application and debugging extensions.
Review its identity, peers and extension list, then start the daemon:

```bash
./diameterd --config diameter.yaml
```

## Guides

| Goal | Start here |
| --- | --- |
| Trace a request or write an extension | [Architecture](docs/architecture.md) |
| Configure an endpoint, manage extensions or scrape metrics | [Operations](docs/operations.md) |
| Route between peers and handle failover | [DRA reference](docs/dra-reference.md) |
| Screen roaming traffic and hide network topology | [DEA reference](docs/dea-reference.md) |
| Deploy on Kubernetes | [Helm chart](helm/godiam/README.md) |

## Testing

```bash
make unit-test                              # Go tests with race detection
make -C tests/dra build test                # Multi-node routing with Docker
```

See the [test guide](tests/README.md) for freeDiameter interoperability,
load, failover and soak tests, and [Contributing](CONTRIBUTING.md) for PR checks.

Licensed under [BSD-3-Clause](LICENSE).
