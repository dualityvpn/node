// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Duality VPN

package dnsleak

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/dualityvpn/node/internal/geoip"
	"github.com/dualityvpn/node/internal/httpjson"
)

// CreatedTest is the answer to POST /v1/tests.
type CreatedTest struct {
	ID string `json:"id"`
	// Hosts are the names the browser looks up, each new to every resolver.
	Hosts []string `json:"hosts"`
	// ExpiresIn is how many seconds the test and its results are kept.
	ExpiresIn int `json:"expires_in"`
}

// Resolver is one recursive resolver seen for a test.
type Resolver struct {
	IP           string `json:"ip"`
	Country      string `json:"country,omitempty"`
	ASN          uint   `json:"asn,omitempty"`
	Organization string `json:"organization,omitempty"`
}

// TestResult is the answer to GET /v1/tests/{id}.
type TestResult struct {
	Resolvers []Resolver `json:"resolvers"`
}

// API is the HTTP side of the test. It reads no client address and logs nothing.
type API struct {
	store   *Store
	locator geoip.Locator
	zone    string
	probes  int
	ttl     int
	origins map[string]bool
}

// NewAPI returns the HTTP handler of the test.
func NewAPI(cfg *Config, store *Store, locator geoip.Locator) http.Handler {
	origins := make(map[string]bool, len(cfg.HTTP.AllowedOrigins))
	for _, origin := range cfg.HTTP.AllowedOrigins {
		origins[origin] = true
	}
	api := &API{
		store:   store,
		locator: locator,
		zone:    cfg.Zone,
		probes:  cfg.Tests.Probes,
		ttl:     int(cfg.Tests.TTL.Seconds()),
		origins: origins,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/tests", api.create)
	mux.HandleFunc("GET /v1/tests/{id}", api.result)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	return api.withHeaders(mux)
}

// withHeaders lets the allowed sites read the answers and keeps every answer out of caches.
// Both requests of the API are CORS "simple" requests, so there is no preflight to answer.
func (a *API) withHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("Vary", "Origin")
		h.Set("X-Content-Type-Options", "nosniff")
		if origin := r.Header.Get("Origin"); a.origins[origin] {
			h.Set("Access-Control-Allow-Origin", origin)
		}
		next.ServeHTTP(w, r)
	})
}

func (a *API) create(w http.ResponseWriter, _ *http.Request) {
	id, err := a.store.Create()
	if errors.Is(err, ErrFull) {
		httpjson.Error(w, http.StatusServiceUnavailable, "too many tests are running")
		return
	}
	if err != nil {
		httpjson.Error(w, http.StatusInternalServerError, "could not start a test")
		return
	}

	hosts := make([]string, a.probes)
	for i := range hosts {
		hosts[i] = fmt.Sprintf("p%d.%s.%s", i, id, a.zone)
	}
	httpjson.Write(w, http.StatusCreated, CreatedTest{ID: id, Hosts: hosts, ExpiresIn: a.ttl})
}

func (a *API) result(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	addrs, ok := a.store.Resolvers(id)
	if !validID(id) || !ok {
		httpjson.Error(w, http.StatusNotFound, "the test does not exist or has expired")
		return
	}

	resolvers := make([]Resolver, len(addrs))
	for i, addr := range addrs {
		loc := a.locator.Locate(addr)
		resolvers[i] = Resolver{
			IP:           addr.String(),
			Country:      loc.Country,
			ASN:          loc.ASN,
			Organization: loc.Organization,
		}
	}
	httpjson.Write(w, http.StatusOK, TestResult{Resolvers: resolvers})
}
