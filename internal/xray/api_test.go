// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Duality VPN

package xray

import (
	"testing"

	"github.com/xtls/xray-core/app/proxyman/command"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/proxy/trojan"
)

// Xray finds the handler of an operation by its message type name.
func TestTypedMessageNames(t *testing.T) {
	for want, message := range map[string]*serial.TypedMessage{
		"xray.proxy.trojan.Account":                     serial.ToTypedMessage(&trojan.Account{}),
		"xray.app.proxyman.command.AddUserOperation":    serial.ToTypedMessage(&command.AddUserOperation{}),
		"xray.app.proxyman.command.RemoveUserOperation": serial.ToTypedMessage(&command.RemoveUserOperation{}),
	} {
		if message.GetType() != want {
			t.Errorf("type %q, want %q", message.GetType(), want)
		}
	}
}
