# DRA (Diameter Routing Agent) Reference

This document describes how freeDiameter configures DRA mode and how the
equivalent works in godiam. It serves as a design reference for the routing
subsystem. For the path from peer connection to local dispatch or relay,
see [Request and answer paths](architecture.md#request-and-answer-paths).

## Overview

A Diameter Routing Agent (DRA) relays requests between peers and routes answers
back to the previous hop. This guide separates godiam's YAML settings from
freeDiameter's configuration syntax. For partner policies, see the
[DEA reference](dea-reference.md).

## Run a godiam relay

Unlike freeDiameter, godiam requires `routing.relay_enabled: true`. This
advertises the Relay Application-ID (`0xffffffff`) in CER/CEA. Declaring an
application or a realm route alone does not enable relaying.

```yaml
identity: dra.test.realm
realm: test.realm
listen:
  port: 3869
  enable_tcp: true
peers_policy:
  allow_identities: ["client.test.realm"]
peers:
  - identity: server.backend.realm
    realm: backend.realm
    addresses: ["127.0.0.1"]
    port: 3868
    connect_on_start: true
    persistent: true
routing:
  relay_enabled: true
  realm_routes:
    backend.realm: ["server.backend.realm"]
```

This assumes a backend on port 3868 and a client presenting `client.test.realm`.
For a self-contained deployment with generated traffic, run
`make -C tests/dra_perf build test` from the repository root. See its
[relay](../tests/dra_perf/conf/dra.yaml) and [backend](../tests/dra_perf/conf/server.yaml)
configurations.

## How godiam routes a message

1. **Incoming handlers** run in ascending priority order. A handler can
   consume the message before dispatch or forwarding.
2. **Answers in relay mode** use the answering peer identity and Hop-by-Hop
   ID to find the previous hop. A match restores the original ID and removes
   the local Proxy-Info. Missing transactions and unavailable previous hops
   increment the router error count. An answer never starts another relay
   transaction.
3. **Local requests** in relay mode must name this node in Destination-Host.
   The router looks for the application handler, then the common handler.
   If neither exists, it returns a `DispatchError` to its caller rather than
   trying another peer. This is not a guarantee of an error answer on the wire.
4. **Forwarded requests** are checked for this node's identity in Route-Record.
   The relay adds its own Route-Record and, for a proxiable request, Proxy-Info.
5. **Candidate selection** starts with a direct host mapping if one exists.
   Otherwise, candidates can come from Destination-Host, application routes,
   realm routes and optional dynamic peers. `default_realm` applies when
   Destination-Realm is absent, not when a named realm has no route.
6. **Outgoing handlers** adjust the candidates before selection. The router
   chooses randomly among the highest-scoring non-excluded peers. A missing
   peer or failed send excludes that peer from the next attempt. This is
   not a retry after an accepted request times out.

See [candidate selection](../pkg/core/routing/candidates.go),
[handler registration](../pkg/core/routing/handlers.go) and
[relay transactions](../pkg/core/routing/relay.go). `StartRelaySweep` is
opt-in for callers embedding the router; the daemon does not start it
automatically.

## freeDiameter DRA Configuration

### 1. Enable Relay Application (Default: Enabled)

By default, freeDiameter acts as a relay. The configuration option `NoRelay;`
**disables** this:

```conf
# In freediameter.conf
# To enable DRA mode (default behavior):
# (do NOT include NoRelay - relay is enabled by default)
# To disable relay (act as endpoint only):
# NoRelay;
```

**What happens internally:**

- When relay is enabled, freeDiameter advertises application ID `0xffffffff`
  (Relay) in CER/CEA
- Messages not handled by local extensions are forwarded to appropriate peers
- Route-Record AVPs are added to track message path

### 2. Define Peer Connections

```conf
ConnectPeer = "hss.realm-a.com" { No_TLS; };
ConnectPeer = "mme.realm-b.com" { No_TLS; port = 3868; };
ConnectPeer = "dra2.realm-c.com" { ConnectTo = "10.0.0.1"; No_TLS; };
```

### 3. Routing Extensions

Essential extensions for DRA functionality:

```conf
LoadExtension = "dbg_msg_dumps.fdx" : "0x0080";
LoadExtension = "rt_default.fdx" : "/etc/freeDiameter/rt_default.conf";
LoadExtension = "rt_rewrite.fdx" : "/etc/freeDiameter/rt_rewrite.conf";
LoadExtension = "rt_busypeers.fdx" : "/etc/freeDiameter/rt_busypeers.conf";
```

### 4. Routing Rules (rt_default.conf)

```conf
dr="realm-a.com" : "hss.realm-b.com" += REALM ;
un=["^123.*"] : "hss1.example.com" += FINALDEST ;
un=["^456.*"] : "hss2.example.com" += FINALDEST ;
* : "upstream-dra.example.com" += DEFAULT ;
```

**Score Constants:**

| Constant      | Value | Meaning                        |
| ------------- | ----- | ------------------------------ |
| NO_DELIVERY   | -70   | Never route to this peer       |
| DEFAULT       | 5     | Basic routing preference       |
| DEFAULT_REALM | 10    | Peer matches Destination-Realm |
| REALM         | 15    | Strong realm match             |
| FINALDEST     | 100   | This is the final destination  |

### 5. Remove Destination-Host for Load Balancing

```conf
DROP = "Destination-Host";
```

When Destination-Host is set, freeDiameter gives that peer a score of
`FD_SCORE_FINALDEST = 100`. Removing it allows the DRA to select any peer that
matches Destination-Realm, enabling true load balancing.

## Example: Two-DRA Setup

```text
peer11 ─┐                          ┌─ peer2
        ├─ dra1 ←───────────→ dra2 ┤
peer12 ─┘    (access.realm)     (backend.realm)
```

See the [godiam-only](../tests/dra/README.md) and
[mixed freeDiameter](../tests/dra_integration/README.md) examples.

## References

- freeDiameter source: <https://github.com/freeDiameter/freeDiameter>
- RFC 6733: Diameter Base Protocol
- RFC 3588: Diameter Base Protocol (obsolete, but referenced)
