// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Duality VPN

package xray

import "strings"

// Xray reports these two cases only in the text of a gRPC error.

// IsUserNotFound reports whether err says that the running Xray has no such user.
func IsUserNotFound(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "not found")
}

// IsUserExists reports whether err says that the running Xray already has the user.
func IsUserExists(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "already exists")
}
