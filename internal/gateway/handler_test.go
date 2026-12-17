// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Duality VPN

package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dualityvpn/node/internal/httpjson"
	"github.com/dualityvpn/node/internal/xray"
)

type fakeXray struct {
	added, removed []string
	stats          map[string][]xray.Stat
	resets         []bool
	err            error
	addErr, rmErr  error
}

func (f *fakeXray) AddUser(_ context.Context, inboundTag, id, _ string) error {
	f.added = append(f.added, inboundTag+"/"+id)
	return f.addErr
}

func (f *fakeXray) RemoveUser(_ context.Context, inboundTag, id string) error {
	f.removed = append(f.removed, inboundTag+"/"+id)
	return f.rmErr
}

func (f *fakeXray) QueryStats(_ context.Context, pattern string, reset bool) ([]xray.Stat, error) {
	f.resets = append(f.resets, reset)
	return f.stats[pattern], f.err
}

type fakeStore struct {
	clients map[string]xray.Client
}

func (f *fakeStore) Add(client xray.Client) error {
	if _, exists := f.clients[client.ID]; exists {
		return xray.ErrClientExists
	}
	f.clients[client.ID] = client
	return nil
}

func (f *fakeStore) Remove(id string) (xray.Client, error) {
	client, exists := f.clients[id]
	if !exists {
		return xray.Client{}, xray.ErrClientNotFound
	}
	delete(f.clients, id)
	return client, nil
}

type fakeRestarter struct{ err error }

func (f fakeRestarter) Restart(context.Context) error { return f.err }

type fixture struct {
	xray    *fakeXray
	store   *fakeStore
	handler http.Handler
	log     *strings.Builder
}

func newFixture(restartErr error) *fixture {
	f := &fixture{
		xray:  &fakeXray{stats: map[string][]xray.Stat{}},
		store: &fakeStore{clients: map[string]xray.Client{}},
		log:   &strings.Builder{},
	}
	logger := slog.New(slog.NewJSONHandler(f.log, nil))
	f.handler = NewHandler(f.xray, f.store, fakeRestarter{err: restartErr}, logger)
	return f
}

func (f *fixture) do(method, target, body string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	f.handler.ServeHTTP(recorder, httptest.NewRequest(method, target, strings.NewReader(body)))
	return recorder
}

// The body the backend sends when it grants access.
const addBody = `{"uuid":"u-1","email":"u-1","inboundTag":"inbound","password":"pw"}`

func TestAddUser(t *testing.T) {
	f := newFixture(nil)

	if got := f.do(http.MethodPost, "/api/v1/users/", addBody); got.Code != http.StatusCreated {
		t.Fatalf("status %d, body %s", got.Code, got.Body)
	}
	if f.store.clients["u-1"].Password != "pw" {
		t.Errorf("the user was not stored: %v", f.store.clients)
	}
	if len(f.xray.added) != 1 || f.xray.added[0] != "inbound/u-1" {
		t.Errorf("xray got %v", f.xray.added)
	}

	if got := f.do(http.MethodPost, "/api/v1/users/", addBody); got.Code != http.StatusBadRequest {
		t.Errorf("adding the same user again: status %d, want 400", got.Code)
	}
	if got := f.do(http.MethodPost, "/api/v1/users/", "not json"); got.Code != http.StatusBadRequest {
		t.Errorf("a broken body: status %d, want 400", got.Code)
	}
}

func TestRemoveUser(t *testing.T) {
	f := newFixture(nil)
	f.do(http.MethodPost, "/api/v1/users/", addBody)

	body := `{"email":"u-1","inboundTag":"inbound"}`
	if got := f.do(http.MethodDelete, "/api/v1/users/", body); got.Code != http.StatusNoContent {
		t.Fatalf("status %d, body %s", got.Code, got.Body)
	}
	if len(f.xray.removed) != 1 || f.xray.removed[0] != "inbound/u-1" {
		t.Errorf("xray got %v", f.xray.removed)
	}

	got := f.do(http.MethodDelete, "/api/v1/users/", body)
	if got.Code != http.StatusNotFound {
		t.Fatalf("removing an unknown user: status %d, want 404", got.Code)
	}
	var failure httpjson.ErrorBody
	if err := json.Unmarshal(got.Body.Bytes(), &failure); err != nil || failure.Code != http.StatusNotFound {
		t.Errorf("error body %s", got.Body)
	}
}

func TestCombinedStats(t *testing.T) {
	f := newFixture(nil)
	f.xray.stats["inbound"] = []xray.Stat{
		{Name: "inbound>>>inbound>>>traffic>>>uplink", Value: 10},
		{Name: "inbound>>>inbound>>>traffic>>>downlink", Value: 20},
	}
	f.xray.stats["user"] = []xray.Stat{
		{Name: "user>>>a>>>traffic>>>uplink", Value: 1},
		{Name: "user>>>a>>>traffic>>>downlink", Value: 2},
		{Name: "user>>>b>>>traffic>>>downlink", Value: 5},
		{Name: "outbound>>>direct>>>traffic>>>uplink", Value: 99},
	}

	got := f.do(http.MethodGet, "/api/v1/stats/combined?reset=true", "")
	if got.Code != http.StatusOK {
		t.Fatalf("status %d, body %s", got.Code, got.Body)
	}
	var response combinedStatsResponse
	if err := json.Unmarshal(got.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Inbound != (traffic{Uplink: 10, Downlink: 20}) {
		t.Errorf("inbound %+v", response.Inbound)
	}
	if len(response.Users) != 2 || response.Users["a"] != (traffic{Uplink: 1, Downlink: 2}) ||
		response.Users["b"] != (traffic{Downlink: 5}) {
		t.Errorf("users %+v", response.Users)
	}
	for _, reset := range f.xray.resets {
		if !reset {
			t.Error("reset=true did not reach xray")
		}
	}
}

func TestQueryStats(t *testing.T) {
	f := newFixture(nil)
	f.xray.stats["user>>>a"] = []xray.Stat{{Name: "user>>>a>>>traffic>>>uplink", Value: 7}}

	got := f.do(http.MethodGet, "/api/v1/stats/query?pattern=user%3E%3E%3Ea", "")
	if got.Code != http.StatusOK {
		t.Fatalf("status %d, body %s", got.Code, got.Body)
	}
	var response queryStatsResponse
	if err := json.Unmarshal(got.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	want := xray.Stat{Name: "user>>>a>>>traffic>>>uplink", Value: 7}
	if len(response.Stats) != 1 || response.Stats[0] != want {
		t.Errorf("stats %+v", response.Stats)
	}
	if f.xray.resets[0] {
		t.Error("reset reached xray without reset=true")
	}

	f.xray.err = errors.New("xray is down")
	if got := f.do(http.MethodGet, "/api/v1/stats/query", ""); got.Code != http.StatusInternalServerError {
		t.Errorf("a failing xray: status %d, want 500", got.Code)
	}
}

func TestRestart(t *testing.T) {
	if got := newFixture(nil).do(http.MethodPost, "/api/v1/system/restart", ""); got.Code != http.StatusCreated {
		t.Errorf("status %d, want 201", got.Code)
	}
	failing := newFixture(errors.New("restart xray: exit status 1"))
	if got := failing.do(http.MethodPost, "/api/v1/system/restart", ""); got.Code != http.StatusBadRequest {
		t.Errorf("a failed restart: status %d, want 400", got.Code)
	}
}

func TestHealth(t *testing.T) {
	got := newFixture(nil).do(http.MethodGet, "/health", "")
	body, _ := io.ReadAll(got.Body)
	if got.Code != http.StatusOK || strings.TrimSpace(string(body)) != `{"status":"healthy"}` {
		t.Errorf("status %d, body %s", got.Code, body)
	}
}

func TestServedRequestsLeaveNothingInTheLog(t *testing.T) {
	f := newFixture(nil)
	f.do(http.MethodPost, "/api/v1/users/", addBody)
	f.do(http.MethodGet, "/api/v1/stats/query?pattern=u-1&reset=true", "")

	if log := f.log.String(); log != "" {
		t.Fatalf("want an empty log, got %s", log)
	}
}

func TestAddUserRejectsBadInput(t *testing.T) {
	f := newFixture(nil)
	for name, body := range map[string]string{
		"empty object":   `{}`,
		"no password":    `{"email":"u-1","inboundTag":"inbound"}`,
		"no inbound tag": `{"email":"u-1","password":"pw"}`,
		"id with spaces": `{"email":"u 1","inboundTag":"inbound","password":"pw"}`,
		"id with quote":  `{"email":"u\"1","inboundTag":"inbound","password":"pw"}`,
		"long password":  `{"email":"u-1","inboundTag":"inbound","password":"` + strings.Repeat("x", maxPasswordLength+1) + `"}`,
		"huge body":      `{"email":"u-1","inboundTag":"inbound","password":"pw","pad":"` + strings.Repeat("x", maxBodyBytes) + `"}`,
	} {
		if got := f.do(http.MethodPost, "/api/v1/users/", body); got.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", name, got.Code)
		}
	}
	if len(f.store.clients) != 0 || len(f.xray.added) != 0 {
		t.Errorf("bad input reached the store %v or xray %v", f.store.clients, f.xray.added)
	}
}

func TestAddUserUndoneWhenXrayRefuses(t *testing.T) {
	f := newFixture(nil)
	f.xray.addErr = errors.New("rpc error: connection refused to 127.0.0.1:5009")

	got := f.do(http.MethodPost, "/api/v1/users/", addBody)
	if got.Code != http.StatusInternalServerError {
		t.Fatalf("status %d, want 500", got.Code)
	}
	if strings.Contains(got.Body.String(), "127.0.0.1") {
		t.Errorf("the response names an internal address: %s", got.Body)
	}
	if len(f.store.clients) != 0 {
		t.Errorf("the user stayed in the store after xray refused: %v", f.store.clients)
	}

	f.xray.addErr = nil
	if got := f.do(http.MethodPost, "/api/v1/users/", addBody); got.Code != http.StatusCreated {
		t.Errorf("a retry after the failure: status %d, want 201", got.Code)
	}
}

func TestAddUserAlreadyInXrayIsNotAnError(t *testing.T) {
	f := newFixture(nil)
	f.xray.addErr = errors.New("User u-1 already exists.")

	if got := f.do(http.MethodPost, "/api/v1/users/", addBody); got.Code != http.StatusCreated {
		t.Fatalf("status %d, want 201", got.Code)
	}
	if _, stored := f.store.clients["u-1"]; !stored {
		t.Error("the user is missing from the store")
	}
}

func TestRemoveUserRestoredWhenXrayFails(t *testing.T) {
	f := newFixture(nil)
	f.do(http.MethodPost, "/api/v1/users/", addBody)
	f.xray.rmErr = errors.New("rpc error: unavailable")

	body := `{"email":"u-1","inboundTag":"inbound"}`
	if got := f.do(http.MethodDelete, "/api/v1/users/", body); got.Code != http.StatusInternalServerError {
		t.Fatalf("status %d, want 500", got.Code)
	}
	if f.store.clients["u-1"].Password != "pw" {
		t.Errorf("the user was not put back: %v", f.store.clients)
	}

	f.xray.rmErr = nil
	if got := f.do(http.MethodDelete, "/api/v1/users/", body); got.Code != http.StatusNoContent {
		t.Errorf("a retry after the failure: status %d, want 204", got.Code)
	}
}

func TestRemoveUserUnknownToXrayIsNotAnError(t *testing.T) {
	f := newFixture(nil)
	f.do(http.MethodPost, "/api/v1/users/", addBody)
	f.xray.rmErr = errors.New("User u-1 not found.")

	body := `{"email":"u-1","inboundTag":"inbound"}`
	if got := f.do(http.MethodDelete, "/api/v1/users/", body); got.Code != http.StatusNoContent {
		t.Fatalf("status %d, want 204", got.Code)
	}
	if len(f.store.clients) != 0 {
		t.Errorf("the user stayed in the store: %v", f.store.clients)
	}
}

func TestRestartFailureHidesTheCause(t *testing.T) {
	f := newFixture(errors.New("restart xray: exit status 1: Failed to restart xray.service"))
	got := f.do(http.MethodPost, "/api/v1/system/restart", "")
	if got.Code != http.StatusBadRequest || strings.Contains(got.Body.String(), "xray.service") {
		t.Errorf("status %d, body %s", got.Code, got.Body)
	}
}
