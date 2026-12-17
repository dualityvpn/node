// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Duality VPN

// Package dnsleak is the server side of a DNS leak test: an authoritative name server for one
// delegated zone that notes which recursive resolvers ask for the names of a test, and an HTTP
// API that starts a test and returns those resolvers. Everything is kept in memory for a few
// minutes; nothing is written to disk or to the log.
package dnsleak

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/miekg/dns"
	"gopkg.in/yaml.v3"
)

const (
	defaultTestTTL      = 5 * time.Minute
	defaultProbes       = 6
	defaultMaxTests     = 50000
	defaultMaxResolvers = 32
	maxProbes           = 20
)

// Config is the content of the DNS leak test configuration file.
type Config struct {
	// Zone is the zone delegated to this server, such as leak.example.com.
	Zone string `yaml:"zone"`
	// Nameservers are the names the parent zone delegates Zone to; the server gives them in its
	// NS and SOA answers. They lie outside Zone, so the parent zone holds their addresses.
	Nameservers []string `yaml:"nameservers"`
	// Hostmaster is the mailbox of the SOA record in domain form (hostmaster.example.com).
	Hostmaster string `yaml:"hostmaster"`
	DNS        struct {
		// Listen is the address the name server answers on, over UDP and TCP (":53").
		Listen string `yaml:"listen"`
	} `yaml:"dns"`
	HTTP struct {
		Address string `yaml:"address"`
		Port    string `yaml:"port"`
		// AllowedOrigins are the sites whose pages may read the API's answers (CORS).
		AllowedOrigins []string `yaml:"allowed_origins"`
	} `yaml:"http"`
	Tests struct {
		// TTL is how long a test and the resolvers seen for it are kept.
		TTL time.Duration `yaml:"ttl"`
		// Probes is how many names a test gives the browser to look up.
		Probes int `yaml:"probes"`
		// MaxActive bounds the tests held at once; a new test is refused beyond it.
		MaxActive int `yaml:"max_active"`
		// MaxResolvers bounds the resolvers noted for one test.
		MaxResolvers int `yaml:"max_resolvers"`
	} `yaml:"tests"`
	GeoIP struct {
		// Country and ASN are MaxMind DB files (DB-IP Lite); either may be left empty.
		Country string `yaml:"country"`
		ASN     string `yaml:"asn"`
	} `yaml:"geoip"`
}

// LoadConfig reads and validates the configuration file at path.
func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}
	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	return &cfg, nil
}

func (c *Config) validate() error {
	c.Zone = strings.TrimSuffix(strings.ToLower(c.Zone), ".")
	if _, ok := dns.IsDomainName(c.Zone); !ok || dns.CountLabel(c.Zone) < 2 {
		return fmt.Errorf("zone %q is not a domain name below a top-level domain", c.Zone)
	}
	if len(c.Nameservers) == 0 {
		return fmt.Errorf("nameservers are required")
	}
	for i, ns := range c.Nameservers {
		c.Nameservers[i] = strings.TrimSuffix(strings.ToLower(ns), ".")
		if _, ok := dns.IsDomainName(c.Nameservers[i]); !ok {
			return fmt.Errorf("nameserver %q is not a domain name", ns)
		}
	}
	if _, ok := dns.IsDomainName(c.Hostmaster); !ok || c.Hostmaster == "" {
		return fmt.Errorf("hostmaster %q is not a domain name", c.Hostmaster)
	}
	if c.DNS.Listen == "" {
		return fmt.Errorf("dns.listen is required")
	}
	if c.HTTP.Address == "" || c.HTTP.Port == "" {
		return fmt.Errorf("http.address and http.port are required")
	}
	for _, origin := range c.HTTP.AllowedOrigins {
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.Path != "" {
			return fmt.Errorf("allowed origin %q is not a scheme and a host", origin)
		}
	}

	if c.Tests.TTL == 0 {
		c.Tests.TTL = defaultTestTTL
	}
	if c.Tests.Probes == 0 {
		c.Tests.Probes = defaultProbes
	}
	if c.Tests.MaxActive == 0 {
		c.Tests.MaxActive = defaultMaxTests
	}
	if c.Tests.MaxResolvers == 0 {
		c.Tests.MaxResolvers = defaultMaxResolvers
	}
	if c.Tests.TTL < 0 || c.Tests.MaxActive < 0 || c.Tests.MaxResolvers < 0 {
		return fmt.Errorf("tests.ttl, tests.max_active and tests.max_resolvers must be positive")
	}
	if c.Tests.Probes < 1 || c.Tests.Probes > maxProbes {
		return fmt.Errorf("tests.probes must be between 1 and %d", maxProbes)
	}
	return nil
}
