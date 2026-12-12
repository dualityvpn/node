// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Duality VPN

// Command gateway is the management API of a VPN node. The backend calls it to grant and
// revoke access on the local Xray instance and to read traffic counters.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/dualityvpn/node/internal/config"
	"github.com/dualityvpn/node/internal/gateway"
	"github.com/dualityvpn/node/internal/xray"
)

const (
	shutdownTimeout = 5 * time.Second
	// The socket is opened by nginx, which runs in the group of the socket's directory.
	socketMode = 0o660
)

func main() {
	configPath := flag.String("config", "./config/config.yaml", "path to the configuration file")
	flag.Parse()

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	if err := run(*configPath, logger); err != nil {
		logger.Error("gateway stopped", "error", err)
		os.Exit(1)
	}
}

func run(configPath string, logger *slog.Logger) error {
	cfg, err := config.Load(configPath)
	if err != nil {
		return err
	}

	api, err := xray.Dial(cfg.GRPC.UserServiceAddress)
	if err != nil {
		return err
	}
	defer api.Close()

	clients, err := xray.OpenClientFile(cfg.Xray.ConfigPath)
	if err != nil {
		return err
	}

	var restarter gateway.Restarter = gateway.ServiceRestarter{}
	if cfg.Restart.TriggerPath != "" {
		restarter = gateway.TriggerRestarter{Path: cfg.Restart.TriggerPath}
	}

	listener, err := listen(cfg)
	if err != nil {
		return err
	}

	// The write timeout leaves room for a restart of the services, the slowest request.
	server := &http.Server{
		Handler:           gateway.NewHandler(api, clients, restarter, logger),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      45 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	failed := make(chan error, 1)
	go func() {
		logger.Info("gateway listening", "address", listener.Addr().String())
		if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			failed <- err
		}
	}()

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	return server.Shutdown(shutdownCtx)
}

// listen opens the Unix socket of the configuration, or the TCP address when no socket is set.
func listen(cfg *config.Config) (net.Listener, error) {
	if cfg.Server.Socket == "" {
		return net.Listen("tcp", net.JoinHostPort(cfg.Server.Address, cfg.Server.Port))
	}

	// A socket file left by a previous run would make the bind fail.
	if err := os.Remove(cfg.Server.Socket); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	listener, err := net.Listen("unix", cfg.Server.Socket)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(cfg.Server.Socket, socketMode); err != nil {
		listener.Close()
		return nil, err
	}
	return listener, nil
}
