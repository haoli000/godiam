// Copyright (c) 2026 Hao Li
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/haoli000/godiam/pkg/core/config"
	"github.com/haoli000/godiam/pkg/proto/message"
	"github.com/haoli000/godiam/pkg/proto/types"
)

func TestFailedStartupDoesNotStopAnotherServersExtensions(t *testing.T) {
	cfg := &config.Config{
		Identity: "first.example.com", Realm: "example.com",
		Extensions: []config.ExtensionConfig{{Name: "dea_screening"}},
		Zones: []config.ZoneConfig{{
			Name: "core", Role: config.ZoneRoleInternal,
			Listen: config.ListenConfig{EnableTCP: true, Addresses: []string{"127.0.0.1"}},
		}},
	}
	first, err := startServer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Stop()
	addr, err := net.ResolveTCPAddr("tcp", first.ListenerAddresses()[0])
	if err != nil {
		t.Fatal(err)
	}
	second := &config.Config{
		Identity: "second.example.com", Realm: cfg.Realm,
		Extensions: []config.ExtensionConfig{{Name: "dea_screening"}},
		Zones:      []config.ZoneConfig{cfg.Zones[0]},
	}
	second.Zones[0].Listen.Port = addr.Port
	if other, err := startServer(second); err == nil {
		other.Stop()
		t.Fatal("second server unexpectedly acquired the first server's port")
	}
	status, _, err := first.GetExtensionManager().CheckHealth("dea_screening")
	if err != nil || status != "ok" {
		t.Fatalf("first server screening after rollback: %s, %v", status, err)
	}
}

func TestGeneratedConfigHandshake(t *testing.T) {
	cfg, err := config.Parse([]byte(generateExampleConfig()))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Zones = []config.ZoneConfig{{
		Name: "test", Role: config.ZoneRoleInternal,
		Listen:      config.ListenConfig{EnableTCP: true, Addresses: []string{"127.0.0.1"}},
		PeersPolicy: config.PeersPolicy{AllowUnknown: true},
	}}
	for _, ext := range cfg.Extensions {
		if ext.Name == "dbg_monitor" {
			ext.Config["port"] = 0
		}
	}
	srv, err := startServer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()
	dialer := net.Dialer{Timeout: 5 * time.Second}
	conn, err := dialer.DialContext(context.Background(), "tcp", srv.ListenerAddresses()[0])
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	cer := message.NewRequest(types.CmdCodeCapabilitiesExchange, types.AppIDCommon)
	cer.HopByHopID, cer.EndToEndID = 11, 22
	cer.AddAVP(message.NewDiameterIdentityAVP(types.AVPCodeOriginHost, types.AVPFlagMandatory, "client.example.com"))
	cer.AddAVP(message.NewDiameterIdentityAVP(types.AVPCodeOriginRealm, types.AVPFlagMandatory, "example.com"))
	wire, err := cer.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Write(wire); err != nil {
		t.Fatal(err)
	}
	cea, err := message.ReadMessage(conn)
	if err != nil {
		t.Fatal(err)
	}
	host, _ := cea.GetOriginHost()
	code, _ := cea.GetResultCode()
	if cea.IsRequest() || cea.CommandCode != cer.CommandCode || cea.HopByHopID != cer.HopByHopID ||
		cea.EndToEndID != cer.EndToEndID || code != types.ResultSuccess || string(host) != cfg.Identity {
		t.Fatalf("unexpected CEA: host=%s result=%d message=%v", host, code, cea)
	}
}
