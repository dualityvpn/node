// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Duality VPN

package geoip

import (
	"net/netip"
	"path/filepath"
	"testing"
)

func TestOpenWithoutDatabases(t *testing.T) {
	dbs, err := Open("", "")
	if err != nil {
		t.Fatal(err)
	}
	defer dbs.Close()
	if loc := dbs.Locate(netip.MustParseAddr("192.0.2.1")); loc != (Location{}) {
		t.Errorf("location %+v without databases, want none", loc)
	}
}

func TestOpenMissingFile(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.mmdb")
	if _, err := Open(missing, ""); err == nil {
		t.Error("a missing country database: Open succeeded")
	}
	if _, err := Open("", missing); err == nil {
		t.Error("a missing ASN database: Open succeeded")
	}
}
