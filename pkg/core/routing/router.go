// Copyright (c) 2026 Hao Li
// SPDX-License-Identifier: BSD-3-Clause

// Package routing provides Diameter message routing.
// This corresponds to routing_dispatch.c from the original freeDiameter.
package routing

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/haoli000/godiam/pkg/core/peer"
	"github.com/haoli000/godiam/pkg/proto/message"
	"github.com/haoli000/godiam/pkg/proto/types"
)

// RouterStats holds atomic counters for routing activity.
type RouterStats struct {
	RequestsRouted     atomic.Uint64 // Total requests entering RouteIn
	RequestsRelayed    atomic.Uint64 // Requests relayed to another peer
	RequestsDispatched atomic.Uint64 // Requests dispatched to local handler
	RoutingErrors      atomic.Uint64 // Routing failures (error answers sent)
	LoopDetections     atomic.Uint64 // Loop detection hits
	AnswersRelayed     atomic.Uint64 // Answers forwarded back via relay
}

// Route represents a routing decision for a message.
type Route struct {
	// PeerIdentity is the peer to route the message to
	PeerIdentity types.DiamID
	// Score is the routing score (higher = better)
	Score int
	// Reason describes why this route was selected
	Reason string
}

// InHandler is a function that processes incoming routing decisions.
// It receives the peer, the message and a list of candidate routes.
// If it handles the message (e.g. by sending an answer), it should return an error
// to stop further processing.
type InHandler func(p *peer.Peer, msg *message.Message, candidates []Route) ([]Route, error)

// OutHandler is a function that processes outgoing routing decisions.
type OutHandler func(msg *message.Message, candidates []Route) ([]Route, error)

// PostRouteHandler is called after a peer has been selected for an outgoing message.
// It receives the routed message and the identity of the selected peer.
type PostRouteHandler func(msg *message.Message, selectedPeer types.DiamID)

// ErrConsumed is returned by a routing handler to indicate it has handled the message.
var ErrConsumed = fmt.Errorf("message consumed by routing handler")

// DispatchHandler is called to dispatch a message to an application.
type DispatchHandler func(p *peer.Peer, msg *message.Message) error

// DispatchError conveys a Diameter result code for dispatch failures.
type DispatchError struct {
	Code types.ResultCode
	Msg  string
}

func (e *DispatchError) Error() string {
	return e.Msg
}

// RoutingError conveys a Diameter routing failure along with an error answer.
//
//nolint:revive // Error() method prevents renaming
type RoutingError struct {
	Code   types.ResultCode
	Answer *message.Message
	Msg    string
	Sent   bool
}

func (e *RoutingError) Error() string {
	if e.Msg != "" {
		return e.Msg
	}
	return fmt.Sprintf("routing error %d", e.Code)
}

// Router manages message routing and dispatch.
type Router struct {
	mu sync.RWMutex

	// Routing tables
	realmRoutes   map[string][]string // realm -> list of peer identities
	hostRoutes    map[string]string   // host -> peer identity
	appRoutes     map[types.ApplicationID][]string
	localIdentity string
	localRealm    string
	relayEnabled  bool

	// Default realm for messages without Destination-Realm
	defaultRealm string

	// Routing handlers (called in priority order)
	outHandlers []outHandlerEntry // For outgoing messages
	inHandlers  []inHandlerEntry  // For incoming messages

	// Post-route handlers (called after peer selection)
	postRouteHandlers []postRouteHandlerEntry

	// Dispatch handlers by application ID
	dispatchHandlers map[types.ApplicationID]DispatchHandler
	dispatchOwner    map[types.ApplicationID]string // appID -> owner extension name

	// Peer lookup function (provided by server)
	peerLookup func(identity types.DiamID) (interface{}, bool)
	// Peer enumerator to list connected peers (provided by server)
	peerEnumerate     func() []*peer.Peer
	dynamicRealmPeers bool

	// Transaction map: new Hop-by-Hop ID -> relay transaction info
	// Used to relay answers back to the originating peer with correct HBHID
	// Using sync.Map for lock-free concurrent access (optimal for distinct keys per goroutine)
	prevHopByHop sync.Map // relayKey -> relayTxn

	// nextHBH is a counter used to generate unique Hop-by-Hop IDs for relay
	// via non-*peer.Peer senders (the interface-based send path).
	nextHBH atomic.Uint32

	// Stats tracks routing counters (lock-free atomic operations).
	stats RouterStats

	// Relay transaction expiry sweep
	sweepStop chan struct{} // Signal to stop the sweep goroutine
	sweepDone chan struct{} // Closed when sweep goroutine exits
	sweepTTL  time.Duration // Max age for relay transactions (0 = no expiry)
}

func (r *Router) errorAnswer(p *peer.Peer, req *message.Message, code types.ResultCode, reason string) error {
	r.stats.RoutingErrors.Add(1)
	ans := message.NewAnswer(req)
	ans.SetError(true)
	ans.SetResultCode(code)

	if r.localIdentity != "" {
		ans.AddAVP(message.NewDiameterIdentityAVP(types.AVPCodeOriginHost, types.AVPFlagMandatory, types.DiamID(r.localIdentity)))
	}
	if r.localRealm != "" {
		ans.AddAVP(message.NewDiameterIdentityAVP(types.AVPCodeOriginRealm, types.AVPFlagMandatory, types.DiamID(r.localRealm)))
	}
	if r.localIdentity != "" {
		ans.AddAVP(message.NewDiameterIdentityAVP(types.AVPCodeErrorReportingHost, types.AVPFlagMandatory, types.DiamID(r.localIdentity)))
	}

	sent := false
	if p != nil {
		if err := p.Send(ans); err == nil {
			sent = true
		}
	}

	return &RoutingError{Code: code, Answer: ans, Msg: reason, Sent: sent}
}

// NewRouter creates a new router.
func NewRouter() *Router {
	// Note: As of Go 1.20, rand is auto-seeded, no need to call rand.Seed
	return &Router{
		realmRoutes:      make(map[string][]string),
		hostRoutes:       make(map[string]string),
		appRoutes:        make(map[types.ApplicationID][]string),
		dispatchHandlers: make(map[types.ApplicationID]DispatchHandler),
		dispatchOwner:    make(map[types.ApplicationID]string),
		// prevHopByHop uses sync.Map, no initialization needed
	}
}

// SetDefaultRealm sets the default realm for routing.
func (r *Router) SetDefaultRealm(realm string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.defaultRealm = realm
}

// SetLocalIdentity sets the local Diameter identity.
func (r *Router) SetLocalIdentity(identity, realm string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.localIdentity = identity
	r.localRealm = realm
}

// AddRealmRoute adds a route for a realm.
func (r *Router) AddRealmRoute(realm string, peers ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.realmRoutes[realm] = append(r.realmRoutes[realm], peers...)
}

// AddHostRoute adds a direct route to a specific host.
func (r *Router) AddHostRoute(host, peer string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.hostRoutes[host] = peer
}

// AddAppRoute adds a route for a specific application.
func (r *Router) AddAppRoute(appID types.ApplicationID, peers ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.appRoutes[appID] = append(r.appRoutes[appID], peers...)
}

// SetRelay enables or disables relaying (forwarding) of messages.
func (r *Router) SetRelay(enabled bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.relayEnabled = enabled
}

// SetPeerLookup sets the function to lookup peers.
func (r *Router) SetPeerLookup(fn func(identity types.DiamID) (interface{}, bool)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.peerLookup = fn
}

// LookupPeer calls the peer lookup function.
func (r *Router) LookupPeer(identity types.DiamID) (interface{}, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.peerLookup == nil {
		return nil, false
	}
	return r.peerLookup(identity)
}

// SetPeerEnumerator sets the function to enumerate connected peers.
func (r *Router) SetPeerEnumerator(fn func() []*peer.Peer) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.peerEnumerate = fn
}

// SetDynamicRealmPeers enables or disables dynamic realm-based peer discovery.
func (r *Router) SetDynamicRealmPeers(enabled bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.dynamicRealmPeers = enabled
}

// RouteIn processes an incoming message for local dispatch or forwarding.
func (r *Router) RouteIn(p *peer.Peer, msg *message.Message) error {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if msg.IsRequest() {
		r.stats.RequestsRouted.Add(1)
	}

	// Apply incoming routing handlers
	candidates := []Route{}
	for _, entry := range r.inHandlers {
		var err error
		candidates, err = entry.handler(p, msg, candidates)
		if err != nil {
			if errors.Is(err, ErrConsumed) {
				return nil // Handled successfully
			}
			return err
		}
	}

	// Incoming handlers can consume local exchanges. A relay answer must
	// never enter request selection, even if its previous hop disappeared.
	if !msg.IsRequest() && r.relayEnabled {
		return r.relayAnswer(p, msg)
	}

	// Determine if the message is for us
	// Behavior depends on relay mode:
	// - If relay is enabled (DRA), only treat as local when Destination-Host equals local identity.
	// - If relay is disabled (application endpoint), treat as local when:
	//     DestHost equals local OR (DestHost absent and DestRealm equals local realm)
	isLocal := false
	if r.relayEnabled {
		if destHost, ok := msg.GetDestinationHost(); ok && destHost != "" {
			if string(destHost) == r.localIdentity {
				isLocal = true
			}
		}
	} else {
		isLocal = true
		if destHost, ok := msg.GetDestinationHost(); ok && destHost != "" {
			if string(destHost) != r.localIdentity {
				isLocal = false
			}
		} else if destRealm, ok := msg.GetDestinationRealm(); ok && destRealm != "" {
			if string(destRealm) != r.localRealm {
				isLocal = false
			}
		}
	}

	if isLocal {
		return r.dispatch(p, msg)
	}

	if msg.IsRequest() && r.relayEnabled && containsRouteRecord(msg, r.localIdentity) {
		r.stats.LoopDetections.Add(1)
		return r.errorAnswer(p, msg, types.ResultLoopDetected, "loop detected: local identity already in Route-Record")
	}

	// If not local, check if relaying is enabled
	if !r.relayEnabled {
		return r.errorAnswer(p, msg, types.ResultUnableToDeliver, fmt.Sprintf("message for remote host but relaying is disabled: cmd=%d", msg.CommandCode))
	}

	exclude := make(map[types.DiamID]struct{})

	// Add Route-Record and Proxy-Info once for this relay attempt
	msg.AddAVP(message.NewDiameterIdentityAVP(types.AVPCodeRouteRecord, types.AVPFlagMandatory, types.DiamID(r.localIdentity)))
	if msg.IsRequest() && msg.IsProxiable() {
		addProxyInfo(msg, r.localIdentity)
	}

	// A peer that refuses a message is excluded and the loop retries, so when
	// every candidate is gone the surviving error says only that no route is
	// left. That is misleading when the route existed and the peer simply
	// applied backpressure: reporting the last send failure distinguishes an
	// overloaded next hop from a genuine routing gap.
	var lastSendErr error

	for {
		nextHop, err := r.RouteOutWithExclusion(msg, exclude)
		if err != nil {
			if lastSendErr != nil {
				return r.errorAnswer(p, msg, types.ResultUnableToDeliver,
					fmt.Sprintf("relay failed: %v (last next hop refused the message: %v)", err, lastSendErr))
			}
			return r.errorAnswer(p, msg, types.ResultUnableToDeliver, fmt.Sprintf("relay failed: %v", err))
		}

		if r.peerLookup == nil {
			return r.errorAnswer(p, msg, types.ResultUnableToDeliver, fmt.Sprintf("relay: no peer object found for next hop %s", nextHop))
		}

		peerObj, ok := r.peerLookup(nextHop)
		if !ok {
			exclude[nextHop] = struct{}{}
			continue
		}

		// Try full peer for HBH handling
		if outPeer, ok := peerObj.(*peer.Peer); ok {
			originalHBHID := msg.HopByHopID
			newHBHID := outPeer.NextHopByHopID()
			msg.HopByHopID = newHBHID

			// Key on the identity the answer will arrive under, which is the
			// peer's own, not the routing-table name that selected it.
			outID := relayPeerIdentity(outPeer)
			if p != nil {
				r.prevHopByHop.Store(relayKey{OutboundPeer: outID, HBHID: newHBHID}, relayTxn{
					OriginalPeer:  string(p.DiameterID()),
					OriginalHBHID: originalHBHID,
					OutboundPeer:  string(nextHop),
					CreatedAt:     time.Now(),
				})
			}

			if err := outPeer.Send(msg); err != nil {
				lastSendErr = err
				r.prevHopByHop.Delete(relayKey{OutboundPeer: outID, HBHID: newHBHID})
				msg.HopByHopID = originalHBHID
				exclude[nextHop] = struct{}{}
				continue
			}
			r.stats.RequestsRelayed.Add(1)
			return nil
		}

		if sender, ok := peerObj.(interface{ Send(*message.Message) error }); ok {
			originalHBHID := msg.HopByHopID
			newHBHID := types.HopByHopID(r.nextHBH.Add(1))
			msg.HopByHopID = newHBHID

			if p != nil {
				r.prevHopByHop.Store(relayKey{OutboundPeer: string(nextHop), HBHID: newHBHID}, relayTxn{
					OriginalPeer:  string(p.DiameterID()),
					OriginalHBHID: originalHBHID,
					OutboundPeer:  string(nextHop),
					CreatedAt:     time.Now(),
				})
			}

			if err := sender.Send(msg); err != nil {
				lastSendErr = err
				r.prevHopByHop.Delete(relayKey{OutboundPeer: string(nextHop), HBHID: newHBHID})
				msg.HopByHopID = originalHBHID
				exclude[nextHop] = struct{}{}
				continue
			}
			r.stats.RequestsRelayed.Add(1)
			return nil
		}

		exclude[nextHop] = struct{}{}
	}
}

// dispatch sends the message to the registered application handler.
func (r *Router) dispatch(p *peer.Peer, msg *message.Message) error {
	r.stats.RequestsDispatched.Add(1)
	handler, ok := r.dispatchHandlers[msg.ApplicationID]
	if !ok {
		// Try common messages (application ID 0)
		handler, ok = r.dispatchHandlers[types.AppIDCommon]
	}
	if !ok {
		return &DispatchError{Code: types.ResultApplicationUnsupported, Msg: fmt.Sprintf("no handler for application %d", msg.ApplicationID)}
	}
	return handler(p, msg)
}

// Dispatch dispatches a message to the registered handler.
func (r *Router) Dispatch(p *peer.Peer, msg *message.Message) error {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.dispatch(p, msg)
}

// RoutingTable returns a copy of the current routing table for inspection.
func (r *Router) RoutingTable() TableInfo {
	r.mu.RLock()
	defer r.mu.RUnlock()

	info := TableInfo{
		DefaultRealm: r.defaultRealm,
		RealmRoutes:  make(map[string][]string),
		HostRoutes:   make(map[string]string),
	}

	for realm, peers := range r.realmRoutes {
		info.RealmRoutes[realm] = append([]string{}, peers...)
	}
	for host, peer := range r.hostRoutes {
		info.HostRoutes[host] = peer
	}

	return info
}

// TableInfo contains routing table information.
type TableInfo struct {
	DefaultRealm string
	RealmRoutes  map[string][]string
	HostRoutes   map[string]string
}

// Stats returns a snapshot of routing counters.
func (r *Router) Stats() (routed, relayed, dispatched, errors, loops, answersRelayed uint64) {
	return r.stats.RequestsRouted.Load(),
		r.stats.RequestsRelayed.Load(),
		r.stats.RequestsDispatched.Load(),
		r.stats.RoutingErrors.Load(),
		r.stats.LoopDetections.Load(),
		r.stats.AnswersRelayed.Load()
}
