// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Duality VPN

// Package xray talks to the Xray instance of the node: its gRPC API and its configuration file.
package xray

import (
	"context"
	"fmt"

	"github.com/xtls/xray-core/app/proxyman/command"
	statscommand "github.com/xtls/xray-core/app/stats/command"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/proxy/trojan"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// Stat is one Xray counter, for example "user>>><id>>>>traffic>>>uplink".
type Stat struct {
	Name  string `json:"name"`
	Value int64  `json:"value"`
}

// API is a client of the Xray gRPC API.
type API struct {
	conn     *grpc.ClientConn
	handlers command.HandlerServiceClient
	stats    statscommand.StatsServiceClient
}

// Dial prepares a client of the Xray API at address. The API listens on the loopback
// interface, so the connection is not encrypted. The connection is made on first use.
func Dial(address string) (*API, error) {
	conn, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("xray api at %s: %w", address, err)
	}

	return &API{
		conn:     conn,
		handlers: command.NewHandlerServiceClient(conn),
		stats:    statscommand.NewStatsServiceClient(conn),
	}, nil
}

// Close closes the connection to the Xray API.
func (a *API) Close() error {
	return a.conn.Close()
}

// AddUser adds a Trojan user to the running inbound.
func (a *API) AddUser(ctx context.Context, inboundTag, id, password string) error {
	operation := &command.AddUserOperation{
		User: &protocol.User{
			Email:   id,
			Account: serial.ToTypedMessage(&trojan.Account{Password: password}),
		},
	}
	return a.alterInbound(ctx, inboundTag, serial.ToTypedMessage(operation))
}

// RemoveUser removes a user from the running inbound.
func (a *API) RemoveUser(ctx context.Context, inboundTag, id string) error {
	operation := &command.RemoveUserOperation{Email: id}
	return a.alterInbound(ctx, inboundTag, serial.ToTypedMessage(operation))
}

func (a *API) alterInbound(ctx context.Context, inboundTag string, operation *serial.TypedMessage) error {
	_, err := a.handlers.AlterInbound(ctx, &command.AlterInboundRequest{
		Tag:       inboundTag,
		Operation: operation,
	})
	return err
}

// QueryStats returns the counters whose name contains pattern, and all counters for an empty
// pattern. With reset, Xray sets the returned counters to zero.
func (a *API) QueryStats(ctx context.Context, pattern string, reset bool) ([]Stat, error) {
	response, err := a.stats.QueryStats(ctx, &statscommand.QueryStatsRequest{
		Pattern: pattern,
		Reset_:  reset,
	})
	if err != nil {
		return nil, err
	}

	stats := make([]Stat, len(response.GetStat()))
	for i, stat := range response.GetStat() {
		stats[i] = Stat{Name: stat.GetName(), Value: stat.GetValue()}
	}
	return stats, nil
}
