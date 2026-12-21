// Copyright (c) 2026 Hao Li
// SPDX-License-Identifier: BSD-3-Clause

package server

import (
	"context"
	"net"
	"testing"

	"github.com/haoli000/godiam/pkg/core/config"
	"github.com/haoli000/godiam/pkg/core/extension"
	"github.com/haoli000/godiam/pkg/proto/dictionary"
)

type mockExtension struct {
	initialized bool
	stopped     bool
}

func (m *mockExtension) Stop() error {
	m.stopped = true
	return nil
}

func TestStartupRollsBackEarlierZonesAndExtensions(t *testing.T) {
	var lc net.ListenConfig
	occupied, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = occupied.Close() }()
	var mock *mockExtension
	extension.Register(func() extension.Extension {
		mock = &mockExtension{}
		return mock
	})
	defer extension.Unregister("mock_ext")
	first := config.ListenConfig{EnableTCP: true, Addresses: []string{"127.0.0.1"}, Port: freePort(t)}
	second := first
	second.Port = occupied.Addr().(*net.TCPAddr).Port
	s := New(&config.Config{
		Extensions: []config.ExtensionConfig{{Name: mock.Name()}},
		Zones:      []config.ZoneConfig{{Name: "first", Listen: first}, {Name: "second", Listen: second}},
	}, testDictionary(t))
	defer s.Stop()
	if err := s.Start(); err == nil {
		t.Fatal("expected second bind to fail")
	}
	if !mock.initialized || !mock.stopped {
		t.Error("extension was not started and stopped")
	}
	l, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: first.Port})
	if err != nil {
		t.Fatalf("first port not released: %v", err)
	}
	_ = l.Close()
}

func (m *mockExtension) Name() string { return "mock_ext" }
func (m *mockExtension) Init(_ extension.InitContext, _ map[string]interface{}) error {
	m.initialized = true
	return nil
}

func TestServerExtensionInitialization(t *testing.T) {
	var mock *mockExtension
	extension.Register(func() extension.Extension {
		mock = &mockExtension{}
		return mock
	})
	defer extension.Unregister("mock_ext")

	cfg := &config.Config{
		Identity: "server.test.com",
		Realm:    "test.com",
		Extensions: []config.ExtensionConfig{
			{Name: "mock_ext"},
		},
	}

	dict := dictionary.New()
	srv := New(cfg, dict)

	if err := srv.startExtensions(); err != nil {
		t.Fatalf("Failed to start extensions: %v", err)
	}

	if !mock.initialized {
		t.Error("Extension was not initialized")
	}
}
