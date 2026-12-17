// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Duality VPN

package dnsleak

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

const validConfig = `
zone: Leak.Example.com.
nameservers: [ns-leak.example.com]
hostmaster: hostmaster.example.com
dns:
  listen: ":53"
http:
  address: 127.0.0.1
  port: "8053"
  allowed_origins: [https://example.com]
`

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "dnsleak.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadConfig(t *testing.T) {
	cfg, err := LoadConfig(writeConfig(t, validConfig))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Zone != "leak.example.com" {
		t.Errorf("zone %q, want it lowercase without the final dot", cfg.Zone)
	}
	if cfg.Tests.TTL != defaultTestTTL || cfg.Tests.Probes != defaultProbes ||
		cfg.Tests.MaxActive != defaultMaxTests || cfg.Tests.MaxResolvers != defaultMaxResolvers {
		t.Errorf("tests %+v, want the defaults", cfg.Tests)
	}
}

func TestLoadConfigReadsLimits(t *testing.T) {
	cfg, err := LoadConfig(writeConfig(t, validConfig+"tests:\n  ttl: 2m\n  probes: 3\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Tests.TTL != 2*time.Minute || cfg.Tests.Probes != 3 {
		t.Errorf("tests %+v", cfg.Tests)
	}
}

func TestLoadConfigRejectsInvalid(t *testing.T) {
	for name, content := range map[string]string{
		"no zone":        "nameservers: [ns.example.com]\nhostmaster: h.example.com\ndns: {listen: ':53'}\nhttp: {address: 127.0.0.1, port: '8053'}\n",
		"top-level zone": "zone: com\nnameservers: [ns.example.com]\nhostmaster: h.example.com\ndns: {listen: ':53'}\nhttp: {address: 127.0.0.1, port: '8053'}\n",
		"no nameserver":  "zone: leak.example.com\nhostmaster: h.example.com\ndns: {listen: ':53'}\nhttp: {address: 127.0.0.1, port: '8053'}\n",
		"no http":        "zone: leak.example.com\nnameservers: [ns.example.com]\nhostmaster: h.example.com\ndns: {listen: ':53'}\n",
		"origin path":    validConfig + "  allowed_origins: [https://example.com/tools]\n",
		"many probes":    validConfig + "tests:\n  probes: 50\n",
		"not yaml":       "zone: [",
	} {
		if _, err := LoadConfig(writeConfig(t, content)); err == nil {
			t.Errorf("%s: LoadConfig succeeded", name)
		}
	}
}
