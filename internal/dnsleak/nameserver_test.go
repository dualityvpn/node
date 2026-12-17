// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Duality VPN

package dnsleak

import (
	"net"
	"net/netip"
	"sync"
	"testing"

	"github.com/miekg/dns"
)

type recorded struct {
	id       string
	resolver netip.Addr
}

// fakeRecorder is safe for concurrent use: over UDP the server records on its own goroutine.
type fakeRecorder struct {
	mu    sync.Mutex
	calls []recorded
}

func (f *fakeRecorder) Record(id string, resolver netip.Addr) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, recorded{id, resolver})
}

func (f *fakeRecorder) recorded() []recorded {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]recorded(nil), f.calls...)
}

func testConfig() *Config {
	cfg := &Config{
		Zone:        "leak.example.com",
		Nameservers: []string{"ns-leak.example.com"},
		Hostmaster:  "hostmaster.example.com",
	}
	cfg.Tests.Probes = 2
	return cfg
}

var resolver = netip.MustParseAddr("198.51.100.7")

func query(name string, qtype uint16) *dns.Msg {
	m := new(dns.Msg)
	m.SetQuestion(name, qtype)
	return m
}

func TestNameserverRecordsTestLookups(t *testing.T) {
	rec := &fakeRecorder{}
	ns := NewNameserver(testConfig(), rec)

	for _, name := range []string{
		"p0.0123456789abcdef.leak.example.com.",
		// Resolvers may randomise the case of the name (DNS 0x20).
		"P1.0123456789ABCDEF.LEAK.example.COM.",
		// A resolver that minimises the name asks for the id alone first.
		"0123456789abcdef.leak.example.com.",
	} {
		reply := ns.answer(query(name, dns.TypeA), resolver)
		if reply.Rcode != dns.RcodeSuccess || !reply.Authoritative || len(reply.Answer) != 0 {
			t.Errorf("%s: rcode %d, aa %v, %d answers; want an authoritative NODATA",
				name, reply.Rcode, reply.Authoritative, len(reply.Answer))
		}
		if len(reply.Ns) != 1 || reply.Ns[0].Header().Rrtype != dns.TypeSOA {
			t.Errorf("%s: authority %v, want the SOA", name, reply.Ns)
		}
	}

	if len(rec.calls) != 3 {
		t.Fatalf("%d lookups recorded, want 3", len(rec.calls))
	}
	for _, call := range rec.calls {
		if call.id != "0123456789abcdef" || call.resolver != resolver {
			t.Errorf("recorded %+v", call)
		}
	}
}

func TestNameserverIgnoresOtherNames(t *testing.T) {
	rec := &fakeRecorder{}
	ns := NewNameserver(testConfig(), rec)

	if reply := ns.answer(query("www.leak.example.com.", dns.TypeA), resolver); reply.Rcode != dns.RcodeSuccess {
		t.Errorf("a name that is not a test: rcode %d, want NODATA", reply.Rcode)
	}
	if reply := ns.answer(query("example.org.", dns.TypeA), resolver); reply.Rcode != dns.RcodeRefused || reply.Authoritative {
		t.Errorf("a name outside the zone: rcode %d, want REFUSED", reply.Rcode)
	}
	if len(rec.calls) != 0 {
		t.Errorf("recorded %+v, want nothing", rec.calls)
	}
}

func TestNameserverApex(t *testing.T) {
	ns := NewNameserver(testConfig(), &fakeRecorder{})

	soa := ns.answer(query("leak.example.com.", dns.TypeSOA), resolver)
	if len(soa.Answer) != 1 || soa.Answer[0].(*dns.SOA).Ns != "ns-leak.example.com." {
		t.Errorf("SOA answer %v", soa.Answer)
	}
	nsReply := ns.answer(query("leak.example.com.", dns.TypeNS), resolver)
	if len(nsReply.Answer) != 1 || nsReply.Answer[0].(*dns.NS).Ns != "ns-leak.example.com." {
		t.Errorf("NS answer %v", nsReply.Answer)
	}
}

func TestNameserverEDNSAndOpcode(t *testing.T) {
	ns := NewNameserver(testConfig(), &fakeRecorder{})

	m := query("leak.example.com.", dns.TypeSOA)
	m.SetEdns0(4096, false)
	if reply := ns.answer(m, resolver); reply.IsEdns0() == nil {
		t.Error("an EDNS query got an answer without OPT")
	}

	notify := query("leak.example.com.", dns.TypeSOA)
	notify.Opcode = dns.OpcodeNotify
	if reply := ns.answer(notify, resolver); reply.Rcode != dns.RcodeNotImplemented {
		t.Errorf("NOTIFY: rcode %d, want NOTIMP", reply.Rcode)
	}
}

func TestNameserverOverUDP(t *testing.T) {
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	rec := &fakeRecorder{}
	started := make(chan struct{})
	server := &dns.Server{PacketConn: conn, Handler: NewNameserver(testConfig(), rec), NotifyStartedFunc: func() { close(started) }}
	go server.ActivateAndServe()
	defer server.Shutdown()
	<-started

	client := &dns.Client{Net: "udp"}
	reply, _, err := client.Exchange(query("p0.0123456789abcdef.leak.example.com.", dns.TypeAAAA), conn.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	if reply.Rcode != dns.RcodeSuccess {
		t.Errorf("rcode %d", reply.Rcode)
	}
	if calls := rec.recorded(); len(calls) != 1 || calls[0].resolver != netip.MustParseAddr("127.0.0.1") {
		t.Errorf("recorded %+v, want the loopback address", calls)
	}
}
