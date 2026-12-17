// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Duality VPN

package dnsleak

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/dualityvpn/node/internal/geoip"
)

type fakeLocator map[netip.Addr]geoip.Location

func (f fakeLocator) Locate(addr netip.Addr) geoip.Location { return f[addr] }

func newTestAPI(t *testing.T) (http.Handler, *Store) {
	t.Helper()
	cfg := testConfig()
	cfg.Tests.TTL = time.Minute
	cfg.HTTP.AllowedOrigins = []string{"https://example.com"}
	store := NewStore(cfg.Tests.TTL, 10, 10)
	locator := fakeLocator{resolver: {Country: "DE", ASN: 64500, Organization: "Example Net"}}
	return NewAPI(cfg, store, locator), store
}

func serve(handler http.Handler, method, path, origin string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestAPICreateAndResult(t *testing.T) {
	handler, store := newTestAPI(t)

	created := serve(handler, http.MethodPost, "/v1/tests", "https://example.com")
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	if got := created.Header().Get("Access-Control-Allow-Origin"); got != "https://example.com" {
		t.Errorf("allow origin %q", got)
	}
	if got := created.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("cache control %q", got)
	}
	var test CreatedTest
	if err := json.NewDecoder(created.Body).Decode(&test); err != nil {
		t.Fatal(err)
	}
	if len(test.Hosts) != 2 || test.Hosts[0] != "p0."+test.ID+".leak.example.com" || test.ExpiresIn != 60 {
		t.Errorf("created %+v", test)
	}

	store.Record(test.ID, resolver)
	result := serve(handler, http.MethodGet, "/v1/tests/"+test.ID, "https://example.com")
	if result.Code != http.StatusOK {
		t.Fatalf("result: %d %s", result.Code, result.Body)
	}
	var body TestResult
	if err := json.NewDecoder(result.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	want := Resolver{IP: "198.51.100.7", Country: "DE", ASN: 64500, Organization: "Example Net"}
	if len(body.Resolvers) != 1 || body.Resolvers[0] != want {
		t.Errorf("resolvers %+v, want [%+v]", body.Resolvers, want)
	}
}

func TestAPIEmptyResultIsAList(t *testing.T) {
	handler, store := newTestAPI(t)
	id, _ := store.Create()
	result := serve(handler, http.MethodGet, "/v1/tests/"+id, "")
	if !strings.Contains(result.Body.String(), `"resolvers":[]`) {
		t.Errorf("body %s, want an empty list", result.Body)
	}
}

func TestAPIUnknownTest(t *testing.T) {
	handler, _ := newTestAPI(t)
	for _, id := range []string{"0123456789abcdef", "not-an-id"} {
		if rec := serve(handler, http.MethodGet, "/v1/tests/"+id, ""); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", id, rec.Code)
		}
	}
}

func TestAPIOtherOrigin(t *testing.T) {
	handler, _ := newTestAPI(t)
	rec := serve(handler, http.MethodPost, "/v1/tests", "https://other.example")
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("allow origin %q for a site not in the list", got)
	}
}

func TestAPIBusy(t *testing.T) {
	cfg := testConfig()
	store := NewStore(time.Minute, 0, 10)
	handler := NewAPI(cfg, store, fakeLocator{})
	if rec := serve(handler, http.MethodPost, "/v1/tests", ""); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("create on a full store: %d, want 503", rec.Code)
	}
}
