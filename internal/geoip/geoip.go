// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Duality VPN

// Package geoip names the country and the network (ASN) of an IP address from MaxMind DB
// files, such as DB-IP Lite (CC BY 4.0, https://db-ip.com).
package geoip

import (
	"errors"
	"fmt"
	"net/netip"

	"github.com/oschwald/maxminddb-golang/v2"
)

// Location is what the databases know of an address; a field is empty when they do not.
type Location struct {
	// Country is the ISO 3166-1 alpha-2 code.
	Country string
	ASN     uint
	// Organization is the name of the network that holds the address.
	Organization string
}

// Locator looks addresses up.
type Locator interface {
	Locate(addr netip.Addr) Location
}

// Databases is a Locator over a country database and an ASN database, either of which may be
// missing.
type Databases struct {
	country *maxminddb.Reader
	asn     *maxminddb.Reader
}

type countryRecord struct {
	Country struct {
		ISOCode string `maxminddb:"iso_code"`
	} `maxminddb:"country"`
}

type asnRecord struct {
	Number       uint   `maxminddb:"autonomous_system_number"`
	Organization string `maxminddb:"autonomous_system_organization"`
}

// Open opens the database files; an empty path leaves that database out.
func Open(countryPath, asnPath string) (*Databases, error) {
	var dbs Databases
	var err error
	if countryPath != "" {
		if dbs.country, err = maxminddb.Open(countryPath); err != nil {
			return nil, fmt.Errorf("open country database: %w", err)
		}
	}
	if asnPath != "" {
		if dbs.asn, err = maxminddb.Open(asnPath); err != nil {
			dbs.Close()
			return nil, fmt.Errorf("open ASN database: %w", err)
		}
	}
	return &dbs, nil
}

// Locate implements Locator. An address the databases do not hold gives an empty Location.
func (d *Databases) Locate(addr netip.Addr) Location {
	var loc Location
	if d.country != nil {
		var rec countryRecord
		if d.country.Lookup(addr).Decode(&rec) == nil {
			loc.Country = rec.Country.ISOCode
		}
	}
	if d.asn != nil {
		var rec asnRecord
		if d.asn.Lookup(addr).Decode(&rec) == nil {
			loc.ASN = rec.Number
			loc.Organization = rec.Organization
		}
	}
	return loc
}

// Close releases the database files.
func (d *Databases) Close() error {
	var errs []error
	for _, db := range []*maxminddb.Reader{d.country, d.asn} {
		if db != nil {
			errs = append(errs, db.Close())
		}
	}
	return errors.Join(errs...)
}
