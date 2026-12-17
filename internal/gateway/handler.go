// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Duality VPN

// Package gateway is the HTTP API the backend uses to manage a node.
package gateway

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/dualityvpn/node/internal/httpjson"
	"github.com/dualityvpn/node/internal/xray"
)

// XrayAPI is the part of the Xray gRPC API the gateway needs.
type XrayAPI interface {
	AddUser(ctx context.Context, inboundTag, id, password string) error
	RemoveUser(ctx context.Context, inboundTag, id string) error
	QueryStats(ctx context.Context, pattern string, reset bool) ([]xray.Stat, error)
}

// ClientStore keeps the client list across Xray restarts.
type ClientStore interface {
	Add(client xray.Client) error
	Remove(id string) (xray.Client, error)
}

// Restarter restarts the services of the node.
type Restarter interface {
	Restart(ctx context.Context) error
}

type handler struct {
	xray      XrayAPI
	clients   ClientStore
	restarter Restarter
	logger    *slog.Logger
}

// NewHandler returns the HTTP handler of the gateway.
func NewHandler(api XrayAPI, clients ClientStore, restarter Restarter, logger *slog.Logger) http.Handler {
	h := &handler{xray: api, clients: clients, restarter: restarter, logger: logger}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", h.health)
	mux.HandleFunc("POST /api/v1/users", h.addUser)
	mux.HandleFunc("POST /api/v1/users/{$}", h.addUser)
	mux.HandleFunc("DELETE /api/v1/users", h.removeUser)
	mux.HandleFunc("DELETE /api/v1/users/{$}", h.removeUser)
	mux.HandleFunc("GET /api/v1/stats/query", h.queryStats)
	mux.HandleFunc("GET /api/v1/stats/combined", h.combinedStats)
	mux.HandleFunc("POST /api/v1/system/restart", h.restart)

	return mux
}

func (h *handler) health(w http.ResponseWriter, _ *http.Request) {
	httpjson.Write(w, http.StatusOK, map[string]string{"status": "healthy"})
}

// fail answers 500 with a short message and keeps the cause in the log: the cause can name
// files and addresses of the node, which the caller has no use for.
func (h *handler) fail(w http.ResponseWriter, r *http.Request, action string, err error) {
	h.logger.ErrorContext(r.Context(), "request failed", "action", action, "error", err)
	httpjson.Error(w, http.StatusInternalServerError, "could not "+action)
}
