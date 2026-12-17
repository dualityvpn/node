// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Duality VPN

package dnsleak

import (
	"net"
	"net/netip"
	"strings"

	"github.com/miekg/dns"
)

const (
	// recordTTL is the TTL of the zone's own records (SOA, NS).
	recordTTL = 300
	// negativeTTL is the SOA minimum: how long a resolver may cache "no such record". Every
	// test name is new, so there is nothing to gain from caching.
	negativeTTL = 0
	// ednsBufferSize is the UDP payload size the server advertises (the DNS flag day value).
	ednsBufferSize = 1232
)

// Recorder notes the resolver that asked for a name of a test.
type Recorder interface {
	Record(id string, resolver netip.Addr)
}

// Nameserver answers for the zone with authority. A name <label>.<id>.<zone> or <id>.<zone>
// counts the asking resolver for test <id>. Such names have no records: the answer is NODATA,
// so a browser that looks one up makes no connection anywhere.
type Nameserver struct {
	zone        string // fully qualified, lowercase
	nameservers []string
	soa         *dns.SOA
	recorder    Recorder
}

// NewNameserver returns the name server of cfg's zone that reports to recorder.
func NewNameserver(cfg *Config, recorder Recorder) *Nameserver {
	zone := dns.Fqdn(cfg.Zone)
	nameservers := make([]string, len(cfg.Nameservers))
	for i, ns := range cfg.Nameservers {
		nameservers[i] = dns.Fqdn(ns)
	}
	return &Nameserver{
		zone:        zone,
		nameservers: nameservers,
		soa: &dns.SOA{
			Hdr:     dns.RR_Header{Name: zone, Rrtype: dns.TypeSOA, Class: dns.ClassINET, Ttl: recordTTL},
			Ns:      nameservers[0],
			Mbox:    dns.Fqdn(cfg.Hostmaster),
			Serial:  1,
			Refresh: 3600,
			Retry:   600,
			Expire:  86400,
			Minttl:  negativeTTL,
		},
		recorder: recorder,
	}
}

// ServeDNS implements dns.Handler.
func (n *Nameserver) ServeDNS(w dns.ResponseWriter, r *dns.Msg) {
	reply := n.answer(r, remoteAddr(w.RemoteAddr()))
	_ = w.WriteMsg(reply)
}

func (n *Nameserver) answer(r *dns.Msg, resolver netip.Addr) *dns.Msg {
	m := new(dns.Msg)
	m.SetReply(r)
	if r.IsEdns0() != nil {
		m.SetEdns0(ednsBufferSize, false)
	}
	if r.Opcode != dns.OpcodeQuery {
		m.Rcode = dns.RcodeNotImplemented
		return m
	}
	if len(r.Question) != 1 {
		m.Rcode = dns.RcodeFormatError
		return m
	}

	q := r.Question[0]
	name := strings.ToLower(q.Name)
	if q.Qclass != dns.ClassINET || !dns.IsSubDomain(n.zone, name) {
		m.Rcode = dns.RcodeRefused
		return m
	}
	m.Authoritative = true

	if name == n.zone {
		switch q.Qtype {
		case dns.TypeSOA:
			m.Answer = []dns.RR{n.soa}
		case dns.TypeNS:
			m.Answer = n.nsRecords()
		default:
			m.Ns = []dns.RR{n.soa}
		}
		return m
	}

	if id, ok := n.testID(name); ok && resolver.IsValid() {
		n.recorder.Record(id, resolver)
	}
	m.Ns = []dns.RR{n.soa}
	return m
}

// testID is the label of name just below the zone, when it has the form of a test id.
func (n *Nameserver) testID(name string) (string, bool) {
	rest := strings.TrimSuffix(name, "."+n.zone)
	id := rest[strings.LastIndexByte(rest, '.')+1:]
	return id, validID(id)
}

func (n *Nameserver) nsRecords() []dns.RR {
	records := make([]dns.RR, len(n.nameservers))
	for i, ns := range n.nameservers {
		records[i] = &dns.NS{
			Hdr: dns.RR_Header{Name: n.zone, Rrtype: dns.TypeNS, Class: dns.ClassINET, Ttl: recordTTL},
			Ns:  ns,
		}
	}
	return records
}

// remoteAddr is the IP address of a UDP or TCP peer, IPv4 addresses in their 4-byte form.
func remoteAddr(addr net.Addr) netip.Addr {
	switch a := addr.(type) {
	case *net.UDPAddr:
		return a.AddrPort().Addr().Unmap()
	case *net.TCPAddr:
		return a.AddrPort().Addr().Unmap()
	default:
		return netip.Addr{}
	}
}
