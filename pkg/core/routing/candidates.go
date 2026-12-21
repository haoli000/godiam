// Copyright (c) 2026 Hao Li
// SPDX-License-Identifier: BSD-3-Clause

package routing

import (
	"fmt"
	"math/rand"
	"sort"

	"github.com/haoli000/godiam/pkg/proto/message"
	"github.com/haoli000/godiam/pkg/proto/types"
)

// RouteOutWithExclusion determines routing while excluding specified peers.
func (r *Router) RouteOutWithExclusion(msg *message.Message, exclude map[types.DiamID]struct{}) (types.DiamID, error) {
	// Build initial candidate list
	candidates := r.buildCandidates(msg)
	if len(candidates) == 0 {
		return "", fmt.Errorf("no routes available")
	}

	// Apply routing handlers
	for _, entry := range r.outHandlers {
		var err error
		candidates, err = entry.handler(msg, candidates)
		if err != nil {
			return "", err
		}
		if len(candidates) == 0 {
			return "", fmt.Errorf("routing handler %s eliminated all candidates", entry.name)
		}
	}

	// Sort by score (descending)
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].Score > candidates[j].Score
	})

	// Iterate by score tiers, pick first non-excluded in the top tier; if top tier is fully excluded, move to next tier.
	i := 0
	for i < len(candidates) {
		topScore := candidates[i].Score
		start := i
		for i < len(candidates) && candidates[i].Score == topScore {
			i++
		}
		tier := candidates[start:i]
		var tierChoices []Route
		for _, c := range tier {
			if exclude != nil {
				if _, skip := exclude[c.PeerIdentity]; skip {
					continue
				}
			}
			tierChoices = append(tierChoices, c)
		}
		if len(tierChoices) == 0 {
			continue
		}
		if len(tierChoices) == 1 {
			r.firePostRouteHandlers(msg, tierChoices[0].PeerIdentity)
			return tierChoices[0].PeerIdentity, nil
		}
		idx := rand.Intn(len(tierChoices)) //nolint:gosec // G404: crypto randomness not needed for load balancing
		r.firePostRouteHandlers(msg, tierChoices[idx].PeerIdentity)
		return tierChoices[idx].PeerIdentity, nil
	}

	return "", fmt.Errorf("no routes available after exclusions")
}

// RouteOut determines the routing for an outgoing message.
// Returns the best peer identity to send the message to.
func (r *Router) RouteOut(msg *message.Message) (types.DiamID, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.RouteOutWithExclusion(msg, nil)
}

// buildCandidates builds the initial list of routing candidates.
func (r *Router) buildCandidates(msg *message.Message) []Route {
	var candidates []Route
	added := make(map[string]struct{})

	// Check for direct host route first
	if destHost, ok := msg.GetDestinationHost(); ok && destHost != "" {
		if peer, ok := r.hostRoutes[string(destHost)]; ok {
			candidates = append(candidates, Route{
				PeerIdentity: types.DiamID(peer),
				Score:        1000, // Highest priority for direct routing
				Reason:       "direct host route",
			})
			added[peer] = struct{}{}
			return candidates
		}
		// If destination host specified but no direct route, still try
		candidates = append(candidates, Route{
			PeerIdentity: destHost,
			Score:        500,
			Reason:       "destination host",
		})
		added[string(destHost)] = struct{}{}
	}

	// Check realm-based routing
	destRealm := ""
	if dr, ok := msg.GetDestinationRealm(); ok {
		destRealm = string(dr)
	} else if r.defaultRealm != "" {
		destRealm = r.defaultRealm
	}

	if destRealm != "" {
		if peers, ok := r.realmRoutes[destRealm]; ok {
			for _, peer := range peers {
				candidates = append(candidates, Route{
					PeerIdentity: types.DiamID(peer),
					Score:        100, // Equal score to allow randomized selection among realm peers
					Reason:       fmt.Sprintf("realm route for %s", destRealm),
				})
				added[peer] = struct{}{}
			}
		}
		// Also include currently connected peers in the target realm (dynamic)
		if r.dynamicRealmPeers && r.peerEnumerate != nil {
			for _, p := range r.peerEnumerate() {
				if string(p.Realm()) == destRealm {
					id := string(p.DiameterID())
					if _, ok := added[id]; !ok {
						candidates = append(candidates, Route{
							PeerIdentity: p.DiameterID(),
							Score:        90, // Slightly lower than static realm routes
							Reason:       fmt.Sprintf("connected peer in realm %s", destRealm),
						})
						added[id] = struct{}{}
					}
				}
			}
		}
	}

	// Check app-based routing
	if peers, ok := r.appRoutes[msg.ApplicationID]; ok {
		for i, peer := range peers {
			candidates = append(candidates, Route{
				PeerIdentity: types.DiamID(peer),
				Score:        200 - i,
				Reason:       fmt.Sprintf("application route for %d", msg.ApplicationID),
			})
			added[peer] = struct{}{}
		}
	}

	return candidates
}
