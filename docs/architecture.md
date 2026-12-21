# How godiam processes a Diameter message

The [codec](../pkg/proto/message) understands Diameter messages and AVPs
without opening a socket. The [server](../pkg/core/server/server.go) adds
peer connections and a router. The same router can deliver a request to a
local application or relay it to another peer. Extensions supply application
handlers and routing policy, so an edge agent does not need a separate
protocol stack.

## From configuration to a running server

1. [diameterd](../cmd/diameterd/main.go) imports the built-in extensions,
   loads [configuration](../pkg/core/config) and prepares the
   [dictionary](../pkg/proto/dictionary). Imports determine which extensions
   are available; YAML selects which ones start.
2. Each server owns its router and extension manager. `Start` prepares the
   local Diameter identity, initializes extensions in YAML order and sets
   up routing. Both accepted and dialed peers use that server's identity.
3. The server binds all [zone listeners](../pkg/core/server/zones.go)
   before accepting connections. A bind failure triggers rollback: the
   server closes listeners and stops initialized `Stoppable` extensions in
   reverse order. A failed outbound connection attempt, by contrast, does
   not prevent the server from serving other peers.

On shutdown, `Stop` stops extensions, cancels the server context and closes
listeners and peers. The [lifecycle tests](../pkg/core/server/server_lifecycle_test.go)
exercise startup failure and cleanup.

## Request and answer paths

```text
incoming peer -> peer state machine -> router inbound callbacks
                                        |
                   local request -------+--> application handler
                   relay request -------+--> candidate selection -> outgoing peer
                   relay answer --------+--> correlation lookup  -> original peer
```

The [peer state machine](../pkg/core/peer/state_machine.go) handles capability
exchange, watchdogs and disconnects. Once open, initiating and responding
peers share the same message handling. A successful `Send` queues a message;
it does not confirm delivery. Do not call the peer's blocking `Stop` from
its own callback.

The server invokes the legacy message callback before handing the message
to [`RouteIn`](../pkg/core/routing/router.go). Inbound callbacks run in
priority order. For local dispatch, the router checks application-specific
[handlers](../pkg/core/routing/handlers.go) before common handlers. For
forwarding, [candidate selection](../pkg/core/routing/candidates.go) applies
routing policy to the available peers.

### Why answers take a different path

Suppose peer A sends a request with Hop-by-Hop ID `17`. The relay forwards
it to B with ID `42`. Two checks serve different purposes:

- **Peer:** Is this an answer to a pending request on B's connection?
  The peer rejects unknown Hop-by-Hop IDs and checks the End-to-End ID
  when the pending request's End-to-End ID is nonzero.
- **Relay:** Where should the answer go? The [relay table](../pkg/core/routing/relay.go)
  looks up B's identity and `42`, restores `17` and returns the answer to A.
  In relay mode a missing mapping ends processing. The router must not
  treat the answer as a new request or dispatch it locally.

See the [DRA reference](dra-reference.md) for routing and failover, and
the [DEA reference](dea-reference.md) for how [edge policy](../pkg/core/edge)
uses zones and partners to screen traffic.

## Custom extensions

Use [app_cc](../pkg/extensions/app_cc) as an example of local application
handling. The [extension registry](../pkg/core/extension/extension.go)
stores factories, not running handlers.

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

Use the router's `Register*WithOwner` methods with the extension name.
When an operator disables the extension, the [manager](../pkg/core/extension/manager.go)
removes its handlers by owner before calling `Stop`. See the
[admin API](operations.md#dynamic-extension-management) for the optional
interfaces needed for live changes.

## Message codec

For a wire-format round trip without a server, see the
[executable example](../pkg/proto/message/example_test.go) or run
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

For an application-level example, run `cd examples/hss_lite && go run main.go`
from the repository root. The [HSS simulator](../examples/hss_lite) handles
S6a Update-Location requests using subscriber lookup and 3GPP TS 29.272 AVPs.
