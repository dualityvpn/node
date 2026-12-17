// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Duality VPN

package dnsleak

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"
)

// idBytes is the length of a test id before hex encoding: 64 random bits, which a scan of the
// zone cannot guess.
const idBytes = 8

// ErrFull is returned when the store holds as many tests as it may.
var ErrFull = errors.New("too many active tests")

// Stats are aggregate counters since the last call to Store.TakeStats. They hold no address.
type Stats struct {
	Tests   uint64
	Queries uint64
}

type test struct {
	expires time.Time
	// resolvers in the order they were first seen.
	resolvers []netip.Addr
}

// Store holds the active tests in memory. It is safe for concurrent use.
type Store struct {
	ttl          time.Duration
	maxTests     int
	maxResolvers int
	now          func() time.Time

	mu    sync.Mutex
	tests map[string]*test

	createdCount atomic.Uint64
	queryCount   atomic.Uint64
}

// NewStore returns an empty store whose tests last ttl.
func NewStore(ttl time.Duration, maxTests, maxResolvers int) *Store {
	return &Store{
		ttl:          ttl,
		maxTests:     maxTests,
		maxResolvers: maxResolvers,
		now:          time.Now,
		tests:        make(map[string]*test),
	}
}

// Create starts a test and returns its id.
func (s *Store) Create() (string, error) {
	buf := make([]byte, idBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	id := hex.EncodeToString(buf)

	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.tests) >= s.maxTests {
		s.pruneLocked()
		if len(s.tests) >= s.maxTests {
			return "", ErrFull
		}
	}
	s.tests[id] = &test{expires: s.now().Add(s.ttl)}
	s.createdCount.Add(1)
	return id, nil
}

// Record notes that resolver asked for a name of test id. An unknown or expired id is ignored,
// so lookups that no test started take no memory.
func (s *Store) Record(id string, resolver netip.Addr) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.liveLocked(id)
	if !ok {
		return
	}
	s.queryCount.Add(1)
	for _, seen := range t.resolvers {
		if seen == resolver {
			return
		}
	}
	if len(t.resolvers) < s.maxResolvers {
		t.resolvers = append(t.resolvers, resolver)
	}
}

// Resolvers returns the resolvers seen for test id, and false when there is no such test.
func (s *Store) Resolvers(id string) ([]netip.Addr, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.liveLocked(id)
	if !ok {
		return nil, false
	}
	return append([]netip.Addr(nil), t.resolvers...), true
}

// Prune drops the expired tests.
func (s *Store) Prune() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked()
}

// Active is the number of tests held, expired ones not yet pruned included.
func (s *Store) Active() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.tests)
}

// TakeStats returns the counters and sets them back to zero.
func (s *Store) TakeStats() Stats {
	return Stats{Tests: s.createdCount.Swap(0), Queries: s.queryCount.Swap(0)}
}

func (s *Store) liveLocked(id string) (*test, bool) {
	t, ok := s.tests[id]
	if !ok {
		return nil, false
	}
	if !s.now().Before(t.expires) {
		delete(s.tests, id)
		return nil, false
	}
	return t, true
}

func (s *Store) pruneLocked() {
	now := s.now()
	for id, t := range s.tests {
		if !now.Before(t.expires) {
			delete(s.tests, id)
		}
	}
}

// validID reports whether id has the form Create gives ids.
func validID(id string) bool {
	if len(id) != 2*idBytes {
		return false
	}
	for _, c := range id {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
