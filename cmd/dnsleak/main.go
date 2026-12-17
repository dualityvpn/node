// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Duality VPN

// Command dnsleak serves the DNS leak test of the site: an authoritative name server for one
// delegated zone and the HTTP API the test page calls. It keeps tests in memory only and logs
// nothing but its start, its stop and hourly counts.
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

	"github.com/miekg/dns"

	"github.com/dualityvpn/node/internal/dnsleak"
	"github.com/dualityvpn/node/internal/geoip"
)

const (
	shutdownTimeout = 5 * time.Second
	pruneInterval   = time.Minute
	statsInterval   = time.Hour
	dnsTimeout      = 2 * time.Second
)

func main() {
	configPath := flag.String("config", "./config/dnsleak.yaml", "path to the configuration file")
	flag.Parse()

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	if err := run(*configPath, logger); err != nil {
		logger.Error("dnsleak stopped", "error", err)
		os.Exit(1)
	}
}

func run(configPath string, logger *slog.Logger) error {
	cfg, err := dnsleak.LoadConfig(configPath)
	if err != nil {
		return err
	}

	locator, err := geoip.Open(cfg.GeoIP.Country, cfg.GeoIP.ASN)
	if err != nil {
		return err
	}
	defer locator.Close()

	store := dnsleak.NewStore(cfg.Tests.TTL, cfg.Tests.MaxActive, cfg.Tests.MaxResolvers)
	nameserver := dnsleak.NewNameserver(cfg, store)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	dnsServers := []*dns.Server{
		{Addr: cfg.DNS.Listen, Net: "udp", Handler: nameserver, ReadTimeout: dnsTimeout, WriteTimeout: dnsTimeout},
		{Addr: cfg.DNS.Listen, Net: "tcp", Handler: nameserver, ReadTimeout: dnsTimeout, WriteTimeout: dnsTimeout},
	}
	httpServer := &http.Server{
		Addr:              net.JoinHostPort(cfg.HTTP.Address, cfg.HTTP.Port),
		Handler:           dnsleak.NewAPI(cfg, store, locator),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}

	failed := make(chan error, len(dnsServers)+1)
	for _, server := range dnsServers {
		go func() {
			if err := server.ListenAndServe(); err != nil {
				failed <- err
			}
		}()
	}
	go func() {
		if err := httpServer.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			failed <- err
		}
	}()
	logger.Info("dnsleak listening", "zone", cfg.Zone, "dns", cfg.DNS.Listen, "http", httpServer.Addr)

	prune := time.NewTicker(pruneInterval)
	defer prune.Stop()
	stats := time.NewTicker(statsInterval)
	defer stats.Stop()

	var runErr error
loop:
	for {
		select {
		case runErr = <-failed:
			break loop
		case <-ctx.Done():
			break loop
		case <-prune.C:
			store.Prune()
		case <-stats.C:
			counts := store.TakeStats()
			logger.Info("dnsleak hourly counts", "tests", counts.Tests, "queries", counts.Queries, "active", store.Active())
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	errs := []error{runErr, httpServer.Shutdown(shutdownCtx)}
	for _, server := range dnsServers {
		errs = append(errs, server.ShutdownContext(shutdownCtx))
	}
	return errors.Join(errs...)
}
