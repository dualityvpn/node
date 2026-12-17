// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Duality VPN

package dnsleak

import (
	"errors"
	"net/netip"
	"testing"
	"time"
)

type fakeClock struct{ now time.Time }

func (c *fakeClock) Now() time.Time { return c.now }

func newTestStore(maxTests, maxResolvers int) (*Store, *fakeClock) {
	clock := &fakeClock{now: time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)}
	store := NewStore(time.Minute, maxTests, maxResolvers)
	store.now = clock.Now
	return store, clock
}

func TestStoreRecordsResolversOnce(t *testing.T) {
	store, _ := newTestStore(10, 10)
	id, err := store.Create()
	if err != nil {
		t.Fatal(err)
	}
	if !validID(id) {
		t.Fatalf("id %q has the wrong form", id)
	}

	first, second := netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("2001:db8::1")
	store.Record(id, first)
	store.Record(id, second)
	store.Record(id, first)

	got, ok := store.Resolvers(id)
	if !ok || len(got) != 2 || got[0] != first || got[1] != second {
		t.Errorf("resolvers %v %v, want [%v %v] in order", got, ok, first, second)
	}
	if stats := store.TakeStats(); stats.Tests != 1 || stats.Queries != 3 {
		t.Errorf("stats %+v", stats)
	}
	if stats := store.TakeStats(); stats != (Stats{}) {
		t.Errorf("stats after a take %+v, want zero", stats)
	}
}

func TestStoreIgnoresUnknownTests(t *testing.T) {
	store, _ := newTestStore(10, 10)
	store.Record("0123456789abcdef", netip.MustParseAddr("192.0.2.1"))
	if _, ok := store.Resolvers("0123456789abcdef"); ok {
		t.Error("a test nobody created has results")
	}
	if store.Active() != 0 || store.TakeStats().Queries != 0 {
		t.Error("a lookup for an unknown test was kept")
	}
}

func TestStoreExpiresTests(t *testing.T) {
	store, clock := newTestStore(10, 10)
	id, _ := store.Create()
	clock.now = clock.now.Add(time.Minute)
	if _, ok := store.Resolvers(id); ok {
		t.Error("an expired test has results")
	}

	store.Create()
	clock.now = clock.now.Add(2 * time.Minute)
	store.Prune()
	if store.Active() != 0 {
		t.Errorf("%d tests after pruning, want 0", store.Active())
	}
}

func TestStoreLimits(t *testing.T) {
	store, clock := newTestStore(1, 2)
	id, _ := store.Create()
	if _, err := store.Create(); !errors.Is(err, ErrFull) {
		t.Errorf("a second test: %v, want ErrFull", err)
	}
	for _, addr := range []string{"192.0.2.1", "192.0.2.2", "192.0.2.3"} {
		store.Record(id, netip.MustParseAddr(addr))
	}
	if got, _ := store.Resolvers(id); len(got) != 2 {
		t.Errorf("%d resolvers, want the limit of 2", len(got))
	}

	clock.now = clock.now.Add(time.Minute)
	if _, err := store.Create(); err != nil {
		t.Errorf("a test once the first expired: %v", err)
	}
}

func TestValidID(t *testing.T) {
	for id, want := range map[string]bool{
		"0123456789abcdef":  true,
		"0123456789ABCDEF":  false,
		"0123456789abcde":   false,
		"0123456789abcdefa": false,
		"0123456789abcdeg":  false,
	} {
		if validID(id) != want {
			t.Errorf("validID(%q) = %v", id, !want)
		}
	}
}
