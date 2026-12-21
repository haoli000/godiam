// Copyright (c) 2026 Hao Li
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"context"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/haoli000/godiam/pkg/core/config"
	"github.com/haoli000/godiam/pkg/core/peer"
	"github.com/haoli000/godiam/pkg/core/server"
	"github.com/haoli000/godiam/pkg/proto/dictionary"
	"github.com/haoli000/godiam/pkg/proto/message"
	"github.com/haoli000/godiam/pkg/proto/types"
)

func TestWorkerDrainsLastAnswer(t *testing.T) {
	dict := dictionary.New()
	s := server.New(&config.Config{
		Identity: *serverID, Realm: *realm,
		Zones: []config.ZoneConfig{{
			Name: "bench", Role: config.ZoneRoleInternal,
			Listen:      config.ListenConfig{EnableTCP: true, Addresses: []string{"127.0.0.1"}},
			PeersPolicy: config.PeersPolicy{AllowUnknown: true},
		}},
	}, dict)
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	var first sync.Once
	s.Router().RegisterDispatchHandler(types.AppIDCreditControl, func(p *peer.Peer, req *message.Message) error {
		first.Do(func() {
			stop()
			time.Sleep(20 * time.Millisecond)
		})
		return p.Send(message.NewAnswerWithResult(req, types.ResultSuccess))
	})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	addr, err := net.ResolveTCPAddr("tcp", s.ListenerAddresses()[0])
	if err != nil {
		t.Fatal(err)
	}
	original := *serverPort
	*serverPort = addr.Port
	defer func() { *serverPort = original }()
	start := make(chan struct{})
	close(start)
	var m metrics
	var ready atomic.Int32
	runWorker(0, dict, &m, start, ctx.Done(), &ready)
	if m.requests == 0 || m.answers != m.requests || m.failures.Load() != 0 {
		t.Fatalf("sent %d, received %d", m.requests, m.answers)
	}
}
