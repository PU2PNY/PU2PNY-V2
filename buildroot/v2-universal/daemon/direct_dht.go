package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"net"
	"sort"
	"strconv"
	"sync"
	"time"
)

// Direct calls without a server: two hotspots that exchanged their codes find each other in
// the public Mainline DHT (BitTorrent BEP 5). The place where they meet is made from the
// secret that only the two share and changes every 6 hours: whoever looks at the DHT sees a
// random number, not a callsign. This is a client only (BEP 43): it stores nothing for others.

var dhtBootstrap = []string{"router.bittorrent.com:6881", "dht.transmissionbt.com:6881", "router.utorrent.com:6881"}

type dhtNode struct {
	id   [20]byte
	addr *net.UDPAddr
}

type dhtReply struct {
	node   dhtNode
	token  string
	values []*net.UDPAddr
	nodes  []dhtNode
}

type dhtClient struct {
	mu    sync.Mutex
	id    [20]byte
	send  func([]byte, *net.UDPAddr)
	wait  map[string]chan dhtReply
	good  []dhtNode
	boot  []string
	tid   uint16
	turns chan struct{} // two searches at a time are enough
}

func newDHT(send func([]byte, *net.UDPAddr), boot []string) *dhtClient {
	d := &dhtClient{send: send, wait: map[string]chan dhtReply{}, boot: boot, turns: make(chan struct{}, 2)}
	_, _ = rand.Read(d.id[:])
	return d
}

func pairHash(shared []byte, at time.Time) (h [20]byte) {
	s := sha256.Sum256(append([]byte(fmt.Sprintf("PU2PNY-PAIR|%d|", at.Unix()/21600)), shared...))
	copy(h[:], s[:])
	return h
}

func bstr(s string) string { return strconv.Itoa(len(s)) + ":" + s }

func (d *dhtClient) ask(a *net.UDPAddr, q, extra string, ch chan dhtReply) string {
	d.mu.Lock()
	d.tid++
	var t [2]byte
	binary.BigEndian.PutUint16(t[:], d.tid)
	if ch != nil {
		d.wait[string(t[:])+a.String()] = ch
	}
	d.mu.Unlock()
	d.send([]byte("d1:ad2:id"+bstr(string(d.id[:]))+extra+"e1:q"+bstr(q)+"2:roi1e1:t"+bstr(string(t[:]))+"1:y1:qe"), a)
	return string(t[:]) + a.String()
}

// bdecode reads one value; it never recurses deeply nor trusts a length.
func bdecode(p []byte, depth int) (v any, rest []byte, ok bool) {
	if len(p) == 0 || depth > 8 {
		return nil, nil, false
	}
	switch c := p[0]; {
	case c == 'i':
		e := bytes.IndexByte(p, 'e')
		if e < 0 {
			return nil, nil, false
		}
		n, err := strconv.ParseInt(string(p[1:e]), 10, 64)
		return n, p[e+1:], err == nil
	case c == 'l':
		l := []any{}
		for p = p[1:]; len(p) > 0 && p[0] != 'e'; {
			if v, p, ok = bdecode(p, depth+1); !ok {
				return nil, nil, false
			}
			l = append(l, v)
		}
		if len(p) == 0 {
			return nil, nil, false
		}
		return l, p[1:], true
	case c == 'd':
		m := map[string]any{}
		for p = p[1:]; len(p) > 0 && p[0] != 'e'; {
			var k any
			if k, p, ok = bdecode(p, depth+1); !ok {
				return nil, nil, false
			}
			ks, isText := k.(string)
			if v, p, ok = bdecode(p, depth+1); !ok || !isText {
				return nil, nil, false
			}
			m[ks] = v
		}
		if len(p) == 0 {
			return nil, nil, false
		}
		return m, p[1:], true
	case c >= '0' && c <= '9':
		e := bytes.IndexByte(p, ':')
		if e < 1 || e > 5 {
			return nil, nil, false
		}
		n, err := strconv.Atoi(string(p[:e]))
		if err != nil || n < 0 || e+1+n > len(p) {
			return nil, nil, false
		}
		return string(p[e+1 : e+1+n]), p[e+1+n:], true
	}
	return nil, nil, false
}

func compactAddr(s string) *net.UDPAddr {
	if len(s) != 6 {
		return nil
	}
	a := &net.UDPAddr{IP: net.IPv4(s[0], s[1], s[2], s[3]), Port: int(s[4])<<8 | int(s[5])}
	if a.Port == 0 || a.IP.IsMulticast() || a.IP.IsUnspecified() || a.IP.Equal(net.IPv4bcast) || s[0] == 0 {
		return nil
	}
	return a
}

// handle receives what arrives from the DHT.
func (d *dhtClient) handle(p []byte, from *net.UDPAddr) {
	v, _, ok := bdecode(p, 0)
	m, isMap := v.(map[string]any)
	if !ok || !isMap || m["y"] != "r" {
		return
	}
	r, _ := m["r"].(map[string]any)
	t, _ := m["t"].(string)
	id, _ := r["id"].(string)
	key := t + from.String()
	d.mu.Lock()
	ch := d.wait[key]
	delete(d.wait, key)
	d.mu.Unlock()
	if ch == nil || len(id) != 20 {
		return
	}
	out := dhtReply{node: dhtNode{addr: from}}
	copy(out.node.id[:], id)
	out.token, _ = r["token"].(string)
	if l, _ := r["values"].([]any); l != nil {
		for _, x := range l {
			if s, _ := x.(string); compactAddr(s) != nil && len(out.values) < 16 {
				out.values = append(out.values, compactAddr(s))
			}
		}
	}
	for s, _ := r["nodes"].(string); len(s) >= 26 && len(out.nodes) < 16; s = s[26:] {
		if a := compactAddr(s[20:26]); a != nil {
			n := dhtNode{addr: a}
			copy(n.id[:], s)
			out.nodes = append(out.nodes, n)
		}
	}
	select {
	case ch <- out:
	default:
	}
}

func closer(h, a, b [20]byte) bool {
	for i := range h {
		if x, y := a[i]^h[i], b[i]^h[i]; x != y {
			return x < y
		}
	}
	return false
}

// meet looks for whoever is announced at the hash and, if asked, announces this hotspot.
// The port announced is the one that the router gave to this very socket.
func (d *dhtClient) meet(h [20]byte, announce bool, found func(*net.UDPAddr)) int {
	d.turns <- struct{}{}
	defer func() { <-d.turns }()
	d.mu.Lock()
	cand := append([]dhtNode(nil), d.good...)
	d.mu.Unlock()
	asked, seen := map[string]bool{}, map[string]bool{}
	if len(cand) < 8 {
		for _, b := range d.boot {
			if a := udpAddr(b); a != nil {
				cand = append(cand, dhtNode{addr: a})
			}
		}
	}
	ch := make(chan dhtReply, 128)
	var keys []string
	var answered []dhtReply
	take := func(r dhtReply) {
		answered = append(answered, r)
		for _, a := range r.values {
			if !seen[a.String()] {
				seen[a.String()] = true
				found(a)
			}
		}
		cand = append(cand, r.nodes...)
	}
	for round := 0; round < 12; round++ {
		sort.SliceStable(cand, func(i, j int) bool { return closer(h, cand[i].id, cand[j].id) })
		if len(cand) > 200 {
			cand = cand[:200]
		}
		sent := 0
		for i, c := range cand {
			if sent >= 8 || (i >= 16 && round > 3) {
				break
			}
			if k := c.addr.String(); !asked[k] {
				asked[k] = true
				keys = append(keys, d.ask(c.addr, "get_peers", "9:info_hash"+bstr(string(h[:])), ch))
				sent++
			}
		}
		if sent == 0 && len(ch) == 0 {
			break
		}
		limit := time.After(900 * time.Millisecond)
	collect:
		for got := 0; got < max(1, sent); got++ {
			select {
			case r := <-ch:
				take(r)
			case <-limit:
				break collect
			}
		}
	}
	d.mu.Lock()
	for _, k := range keys {
		delete(d.wait, k)
	}
	sort.SliceStable(answered, func(i, j int) bool { return closer(h, answered[i].node.id, answered[j].node.id) })
	d.good = nil
	for i, r := range answered {
		if i < 60 {
			d.good = append(d.good, r.node)
		}
	}
	d.mu.Unlock()
	if announce {
		n := 0
		for _, r := range answered {
			if r.token != "" && n < 8 {
				n++
				d.ask(r.node.addr, "announce_peer", "12:implied_porti1e9:info_hash"+bstr(string(h[:]))+"4:porti1e5:token"+bstr(r.token), nil)
			}
		}
	}
	return len(answered)
}
