// Copyright (c) 2026 Hao Li
// SPDX-License-Identifier: BSD-3-Clause

package routing

import (
	"fmt"
	"time"

	"github.com/haoli000/godiam/pkg/core/peer"
	"github.com/haoli000/godiam/pkg/proto/message"
	"github.com/haoli000/godiam/pkg/proto/types"
)

// relayPeerIdentity returns the identity the router knows a peer by, which is
// the key side of a relay transaction. The negotiated CER identity is
// authoritative once the peer is open; before that the configured identity is
// the only name the routing tables could have used.
func relayPeerIdentity(p *peer.Peer) string {
	if id := p.DiameterID(); id != "" {
		return string(id)
	}
	return string(p.Config().DiameterIdentity)
}

// relayKey identifies a relay transaction.
//
// A hop-by-hop ID is only unique *per connection* (RFC 6733 3), and every peer
// generates its own sequence starting from zero, so two outbound peers hand out
// the same IDs. Keying the transaction map on the ID alone therefore made
// concurrent relays to different peers collide: the second Store evicted the
// first, one answer was dropped with "no routes available", and the other was
// returned to the client carrying the wrong original hop-by-hop ID. Pairing the
// ID with the peer it was minted for restores the uniqueness the map assumes.
type relayKey struct {
	OutboundPeer string
	HBHID        types.HopByHopID
}

// relayTxn stores relay transaction info for routing answers back.
type relayTxn struct {
	OriginalPeer  string           // Original inbound peer identity
	OriginalHBHID types.HopByHopID // Original hop-by-hop ID from inbound request
	OutboundPeer  string           // Outbound peer identity the request was forwarded to
	CreatedAt     time.Time        // When this transaction was created
}

func containsRouteRecord(msg *message.Message, identity string) bool {
	if identity == "" {
		return false
	}
	for _, avp := range msg.FindAllAVPs(types.AVPCodeRouteRecord, 0) {
		if avp.GetDiameterIdentity() == types.DiamID(identity) {
			return true
		}
	}
	return false
}

func removeLocalProxyInfo(msg *message.Message, identity string) {
	if identity == "" {
		return
	}
	for i := len(msg.AVPs) - 1; i >= 0; i-- {
		avp := msg.AVPs[i]
		if avp.Code != types.AVPCodeProxyInfo {
			continue
		}
		host := avp.FindChild(types.AVPCodeProxyHost, 0)
		if host != nil && host.GetDiameterIdentity() == types.DiamID(identity) {
			msg.AVPs = append(msg.AVPs[:i], msg.AVPs[i+1:]...)
			return
		}
	}
}

func addProxyInfo(msg *message.Message, identity string) {
	if identity == "" {
		return
	}
	state := fmt.Sprintf("%s-%d", identity, time.Now().UnixNano())
	pi := message.NewGroupedAVP(types.AVPCodeProxyInfo, types.AVPFlagMandatory, 0,
		message.NewDiameterIdentityAVP(types.AVPCodeProxyHost, types.AVPFlagMandatory, types.DiamID(identity)),
		message.NewOctetStringAVP(types.AVPCodeProxyState, types.AVPFlagMandatory, []byte(state)),
	)
	msg.AddAVP(pi)
}

func (r *Router) relayAnswer(p *peer.Peer, msg *message.Message) error {
	if p != nil {
		key := relayKey{OutboundPeer: relayPeerIdentity(p), HBHID: msg.HopByHopID}
		value, _ := r.prevHopByHop.LoadAndDelete(key)
		if txn, ok := value.(relayTxn); ok && r.peerLookup != nil {
			obj, found := r.peerLookup(types.DiamID(txn.OriginalPeer))
			if sender, ok := obj.(interface{ Send(*message.Message) error }); found && ok {
				removeLocalProxyInfo(msg, r.localIdentity)
				msg.HopByHopID = txn.OriginalHBHID
				if err := sender.Send(msg); err != nil {
					return err
				}
				r.stats.AnswersRelayed.Add(1)
				return nil
			}
		}
	}
	r.stats.RoutingErrors.Add(1)
	return nil
}

// RelayOrigin returns the identity of the peer that originated the relayed
// request that the given outbound peer answered with the given hop-by-hop ID,
// if that transaction is still in flight. The entry is left in place, so this
// is safe to call from an incoming handler before RouteIn consumes it.
//
// The hop-by-hop ID is chosen by this node, so an answer can only match a
// transaction if it genuinely belongs to a request this node relayed. Handlers
// use it to discover where an answer is headed, which the answer itself does
// not say. The peer is required because the ID is unique only per connection.
func (r *Router) RelayOrigin(outboundPeer string, hbhID types.HopByHopID) (string, bool) {
	val, loaded := r.prevHopByHop.Load(relayKey{OutboundPeer: outboundPeer, HBHID: hbhID})
	if !loaded {
		return "", false
	}
	txn, ok := val.(relayTxn)
	if !ok {
		return "", false
	}
	return txn.OriginalPeer, true
}

// FailoverPeer removes all relay transactions involving the given peer identity
// (either as inbound originator or outbound target) and returns the number of
// removed entries. This should be called when a peer disconnects to prevent
// unbounded growth of the prevHopByHop map.
func (r *Router) FailoverPeer(identity string) int {
	removed := 0
	r.prevHopByHop.Range(func(key, value any) bool {
		txn, ok := value.(relayTxn)
		if !ok {
			return true
		}
		if txn.OriginalPeer == identity || txn.OutboundPeer == identity {
			r.prevHopByHop.Delete(key)
			removed++
		}
		return true
	})
	return removed
}

// RelayTxnCount returns the number of in-flight relay transactions.
func (r *Router) RelayTxnCount() int {
	count := 0
	r.prevHopByHop.Range(func(_, _ any) bool {
		count++
		return true
	})
	return count
}

// StartRelaySweep starts a background goroutine that periodically removes
// relay transactions older than ttl. This prevents unbounded growth of the
// prevHopByHop map when answers never arrive (e.g., remote peer dropped the
// request). The sweep runs every interval. Call StopRelaySweep to stop it.
func (r *Router) StartRelaySweep(interval, ttl time.Duration) {
	r.sweepTTL = ttl
	r.sweepStop = make(chan struct{})
	r.sweepDone = make(chan struct{})

	go func() {
		defer close(r.sweepDone)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				r.sweepExpired()
			case <-r.sweepStop:
				return
			}
		}
	}()
}

// StopRelaySweep stops the background sweep goroutine and waits for it to exit.
func (r *Router) StopRelaySweep() {
	if r.sweepStop != nil {
		close(r.sweepStop)
		<-r.sweepDone
	}
}

// sweepExpired removes relay transactions that have exceeded the configured TTL.
// Returns the number of expired entries removed.
func (r *Router) sweepExpired() int {
	if r.sweepTTL <= 0 {
		return 0
	}
	cutoff := time.Now().Add(-r.sweepTTL)
	removed := 0
	r.prevHopByHop.Range(func(key, value any) bool {
		txn, ok := value.(relayTxn)
		if !ok {
			return true
		}
		if txn.CreatedAt.Before(cutoff) {
			r.prevHopByHop.Delete(key)
			removed++
		}
		return true
	})
	return removed
}
