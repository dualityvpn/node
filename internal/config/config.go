// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Duality VPN

// Package config reads the gateway configuration file.
package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

const defaultXrayConfigPath = "/usr/local/etc/xray/config.json"

// Config is the content of the gateway configuration file.
type Config struct {
	Server struct {
		// Socket is the path of a Unix socket to listen on. When it is set, Address and Port
		// are not used: the gateway is then reachable only by local processes that may open
		// the socket file, and not over TCP at all.
		Socket  string `yaml:"socket"`
		Address string `yaml:"address"`
		Port    string `yaml:"port"`
	} `yaml:"server"`
	GRPC struct {
		// UserServiceAddress is the address of the Xray API listener.
		UserServiceAddress string `yaml:"user_service_address"`
	} `yaml:"grpc"`
	Xray struct {
		// ConfigPath is the Xray configuration file that holds the client list.
		ConfigPath string `yaml:"config_path"`
	} `yaml:"xray"`
	Restart struct {
		// TriggerPath is a file watched by a systemd path unit that restarts Xray and nginx.
		// When it is empty the gateway restarts the services itself, which needs root.
		TriggerPath string `yaml:"trigger_path"`
	} `yaml:"restart"`
}

// Load reads and validates the configuration file at path.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}

	if cfg.Server.Socket == "" && (cfg.Server.Address == "" || cfg.Server.Port == "") {
		return nil, fmt.Errorf("config %s: server.socket, or server.address and server.port, are required", path)
	}
	if cfg.GRPC.UserServiceAddress == "" {
		return nil, fmt.Errorf("config %s: grpc.user_service_address is required", path)
	}
	if cfg.Xray.ConfigPath == "" {
		cfg.Xray.ConfigPath = defaultXrayConfigPath
	}

	return &cfg, nil
}
