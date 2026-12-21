// Copyright (c) 2026 Hao Li
// SPDX-License-Identifier: BSD-3-Clause

package routing

import (
	"sort"

	"github.com/haoli000/godiam/pkg/proto/message"
	"github.com/haoli000/godiam/pkg/proto/types"
)

type inHandlerEntry struct {
	priority int
	handler  InHandler
	name     string
	owner    string // extension that registered this handler
}

type outHandlerEntry struct {
	priority int
	handler  OutHandler
	name     string
	owner    string // extension that registered this handler
}

type postRouteHandlerEntry struct {
	name    string
	owner   string
	handler PostRouteHandler
}

// RegisterOutHandler registers a handler for outgoing message routing.
// The handler name is also used as the owner for deregistration purposes.
func (r *Router) RegisterOutHandler(name string, priority int, handler OutHandler) {
	r.RegisterOutHandlerWithOwner(name, name, priority, handler)
}

// RegisterOutHandlerWithOwner registers a handler with an explicit owner.
func (r *Router) RegisterOutHandlerWithOwner(name, owner string, priority int, handler OutHandler) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.outHandlers = append(r.outHandlers, outHandlerEntry{
		priority: priority,
		handler:  handler,
		name:     name,
		owner:    owner,
	})
	sort.Slice(r.outHandlers, func(i, j int) bool {
		return r.outHandlers[i].priority < r.outHandlers[j].priority
	})
}

// RegisterInHandler registers a handler for incoming message routing.
// The handler name is also used as the owner for deregistration purposes.
func (r *Router) RegisterInHandler(name string, priority int, handler InHandler) {
	r.RegisterInHandlerWithOwner(name, name, priority, handler)
}

// RegisterInHandlerWithOwner registers a handler with an explicit owner.
func (r *Router) RegisterInHandlerWithOwner(name, owner string, priority int, handler InHandler) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.inHandlers = append(r.inHandlers, inHandlerEntry{
		priority: priority,
		handler:  handler,
		name:     name,
		owner:    owner,
	})
	sort.Slice(r.inHandlers, func(i, j int) bool {
		return r.inHandlers[i].priority < r.inHandlers[j].priority
	})
}

// RegisterPostRouteHandler registers a handler called after peer selection.
// The handler name is also used as the owner for deregistration purposes.
func (r *Router) RegisterPostRouteHandler(name string, handler PostRouteHandler) {
	r.RegisterPostRouteHandlerWithOwner(name, name, handler)
}

// RegisterPostRouteHandlerWithOwner registers a post-route handler with an explicit owner.
func (r *Router) RegisterPostRouteHandlerWithOwner(name, owner string, handler PostRouteHandler) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.postRouteHandlers = append(r.postRouteHandlers, postRouteHandlerEntry{
		name:    name,
		owner:   owner,
		handler: handler,
	})
}

// firePostRouteHandlers notifies all registered post-route handlers of a peer selection.
func (r *Router) firePostRouteHandlers(msg *message.Message, selected types.DiamID) {
	for _, entry := range r.postRouteHandlers {
		entry.handler(msg, selected)
	}
}

// RegisterDispatchHandler registers a dispatch handler for an application.
// The owner defaults to empty string; use RegisterDispatchHandlerWithOwner for explicit ownership.
func (r *Router) RegisterDispatchHandler(appID types.ApplicationID, handler DispatchHandler) {
	r.RegisterDispatchHandlerWithOwner(appID, "", handler)
}

// RegisterDispatchHandlerWithOwner registers a dispatch handler with an explicit owner.
func (r *Router) RegisterDispatchHandlerWithOwner(appID types.ApplicationID, owner string, handler DispatchHandler) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.dispatchHandlers[appID] = handler
	r.dispatchOwner[appID] = owner
}

// DeregisterInHandler removes an incoming handler by name.
func (r *Router) DeregisterInHandler(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, h := range r.inHandlers {
		if h.name == name {
			r.inHandlers = append(r.inHandlers[:i], r.inHandlers[i+1:]...)
			return true
		}
	}
	return false
}

// DeregisterOutHandler removes an outgoing handler by name.
func (r *Router) DeregisterOutHandler(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, h := range r.outHandlers {
		if h.name == name {
			r.outHandlers = append(r.outHandlers[:i], r.outHandlers[i+1:]...)
			return true
		}
	}
	return false
}

// DeregisterDispatchHandler removes a dispatch handler by application ID.
func (r *Router) DeregisterDispatchHandler(appID types.ApplicationID) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.dispatchHandlers[appID]; ok {
		delete(r.dispatchHandlers, appID)
		delete(r.dispatchOwner, appID)
		return true
	}
	return false
}

// DeregisterAllByOwner removes all handlers (in, out, dispatch) registered by the given owner.
func (r *Router) DeregisterAllByOwner(owner string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	// Remove in-handlers
	filtered := r.inHandlers[:0]
	for _, h := range r.inHandlers {
		if h.owner != owner {
			filtered = append(filtered, h)
		}
	}
	r.inHandlers = filtered

	// Remove out-handlers
	filteredOut := r.outHandlers[:0]
	for _, h := range r.outHandlers {
		if h.owner != owner {
			filteredOut = append(filteredOut, h)
		}
	}
	r.outHandlers = filteredOut

	// Remove post-route handlers
	filteredPost := r.postRouteHandlers[:0]
	for _, h := range r.postRouteHandlers {
		if h.owner != owner {
			filteredPost = append(filteredPost, h)
		}
	}
	r.postRouteHandlers = filteredPost

	// Remove dispatch handlers
	for appID, o := range r.dispatchOwner {
		if o == owner {
			delete(r.dispatchHandlers, appID)
			delete(r.dispatchOwner, appID)
		}
	}
}
