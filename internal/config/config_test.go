// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Duality VPN

package config

import (
	"os"
	"path/filepath"
	"testing"
)

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoad(t *testing.T) {
	cfg, err := Load(writeConfig(t, `
server:
  port: "5010"
  address: "127.0.0.1"
grpc:
  user_service_address: "127.0.0.1:5009"
`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.Address != "127.0.0.1" || cfg.Server.Port != "5010" {
		t.Errorf("server %+v", cfg.Server)
	}
	if cfg.GRPC.UserServiceAddress != "127.0.0.1:5009" {
		t.Errorf("grpc %+v", cfg.GRPC)
	}
	if cfg.Xray.ConfigPath != defaultXrayConfigPath {
		t.Errorf("xray config path %q, want the default", cfg.Xray.ConfigPath)
	}
}

func TestLoadRejectsIncompleteConfig(t *testing.T) {
	for name, content := range map[string]string{
		"no server": "grpc:\n  user_service_address: \"127.0.0.1:5009\"\n",
		"no grpc":   "server:\n  port: \"5010\"\n  address: \"127.0.0.1\"\n",
		"not yaml":  "server: [",
	} {
		if _, err := Load(writeConfig(t, content)); err == nil {
			t.Errorf("%s: Load succeeded", name)
		}
	}
	if _, err := Load(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Error("a missing file: Load succeeded")
	}
}

func TestLoadWithSocket(t *testing.T) {
	cfg, err := Load(writeConfig(t, `
server:
  socket: "/run/vpn-node/gateway.sock"
grpc:
  user_service_address: "127.0.0.1:5009"
restart:
  trigger_path: "/run/vpn-node/restart"
`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.Socket != "/run/vpn-node/gateway.sock" || cfg.Restart.TriggerPath != "/run/vpn-node/restart" {
		t.Errorf("config %+v", cfg)
	}
}
