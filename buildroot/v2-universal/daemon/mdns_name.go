package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// Two hotspots in the same house cannot share pu2pny-v2.local: the browser would jump from
// one to the other. The first keeps the name and the others become pu2pny-v2-2.local,
// pu2pny-v2-3.local... When the first is off, another one also answers for the main name,
// so pu2pny-v2.local always opens a hotspot.

const mdnsLast = 9

type mdnsNaming struct {
	mu     sync.Mutex
	n      int  // 0: not chosen yet, 1: main name, 2..9: numbered
	borrow bool // numbered, but answering for the main name while its owner is away
	other  map[string]mdnsSeen
	since  time.Time // of a dispute for the main name
	quiet  time.Time // last time that another hotspot answered for the main name
}

type mdnsSeen struct {
	ip string
	at time.Time
}

var (
	mdnsName      mdnsNaming
	mdnsSame      = sameHotspot
	mdnsProbeWait = 700 * time.Millisecond
	mdnsPatience  = 20 * time.Second
	mdnsAway      = 100 * time.Second
)

func mdnsNumbered(n int) string {
	if n < 2 {
		return mdnsHosts[0]
	}
	return fmt.Sprintf("pu2pny-v2-%d.local", n)
}

// names lists what this hotspot answers for; the first is the one shown in the panel.
func (m *mdnsNaming) names() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.n < 2 {
		return mdnsHosts
	}
	out := []string{mdnsNumbered(m.n)}
	if m.borrow {
		out = append(out, mdnsHosts...)
	}
	return out
}

func mdnsHost() string { return mdnsName.names()[0] }

func ownIPv4(ip net.IP) bool {
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.Equal(ip) {
			return true
		}
	}
	return false
}

// heard notes which other addresses answer for names of this family.
func (m *mdnsNaming) heard(pkt []byte) {
	for name, ip := range mdnsAnswers(pkt) {
		if !ip.IsPrivate() && !ip.IsLinkLocalUnicast() || ownIPv4(ip) {
			continue
		}
		m.mu.Lock()
		if m.other == nil {
			m.other = map[string]mdnsSeen{}
		}
		m.other[name] = mdnsSeen{ip.String(), time.Now()}
		m.mu.Unlock()
	}
}

// mdnsAnswers reads the A records of our names from a response.
func mdnsAnswers(pkt []byte) map[string]net.IP {
	if len(pkt) < 12 || pkt[2]&0x80 == 0 {
		return nil
	}
	off := 12
	for i := int(binary.BigEndian.Uint16(pkt[4:6])); i > 0; i-- {
		_, next, ok := decodeDNSName(pkt, off)
		if !ok || next+4 > len(pkt) {
			return nil
		}
		off = next + 4
	}
	out := map[string]net.IP{}
	for i := int(binary.BigEndian.Uint16(pkt[6:8])); i > 0; i-- {
		name, next, ok := decodeDNSName(pkt, off)
		if !ok || next+10 > len(pkt) {
			break
		}
		size := int(binary.BigEndian.Uint16(pkt[next+8:]))
		data := next + 10
		if data+size > len(pkt) {
			break
		}
		if binary.BigEndian.Uint16(pkt[next:]) == 1 && size == 4 && binary.BigEndian.Uint32(pkt[next+4:]) > 0 {
			for k := 1; k <= mdnsLast; k++ {
				if name == mdnsNumbered(k) {
					out[name] = net.IP(append([]byte(nil), pkt[data:data+4]...))
				}
			}
		}
		off = data + size
	}
	return out
}

// sameHotspot asks the address who it is. Only another PU2PNY-V2 counts: a router that
// repeats old answers does not take the name away.
func sameHotspot(ip string) (another bool) {
	c := http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := c.Get("http://" + ip + "/healthz")
	if err != nil {
		return false
	}
	defer r.Body.Close()
	var d struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&d)
	return d.ID != "" && d.ID != deviceID()
}

// rival returns the address of another hotspot that answered for the name after t.
func (m *mdnsNaming) rival(name string, t time.Time) string {
	m.mu.Lock()
	s, ok := m.other[name]
	m.mu.Unlock()
	if !ok || s.at.Before(t) || !mdnsSame(s.ip) {
		return ""
	}
	return s.ip
}

func mdnsQuestion(name string) []byte {
	q := make([]byte, 12)
	binary.BigEndian.PutUint16(q[4:6], 1)
	return append(append(q, encodeDNSName(name)...), 0, 1, 0, 1)
}

// probe asks the network if the name is taken by another hotspot.
func (m *mdnsNaming) probe(name string, ask func([]byte)) string {
	begin := time.Now()
	for i := 0; i < 3; i++ {
		ask(mdnsQuestion(name))
		time.Sleep(mdnsProbeWait)
		if ip := m.rival(name, begin); ip != "" {
			return ip
		}
	}
	return ""
}

func (m *mdnsNaming) set(n int, borrow bool) {
	m.mu.Lock()
	changed := n != m.n
	m.n, m.borrow, m.since, m.quiet = n, borrow, time.Time{}, time.Now()
	m.mu.Unlock()
	if changed {
		_ = writeSetupState("mdns-name", []byte(strconv.Itoa(n)+"\n"))
		netLog("nome do painel na rede: http://%s", mdnsNumbered(n))
	}
}

// yield leaves the main name to another hotspot and takes the first free number.
func (m *mdnsNaming) yield(ask func([]byte)) {
	for n := 2; n <= mdnsLast; n++ {
		if n == mdnsLast || m.probe(mdnsNumbered(n), ask) == "" {
			m.set(n, false)
			return
		}
	}
}

// choose runs when the hotspot enters a network.
func (m *mdnsNaming) choose(ask func([]byte)) {
	m.mu.Lock()
	m.other, m.borrow, m.since = nil, false, time.Time{}
	m.mu.Unlock()
	saved, _ := strconv.Atoi(readTrim(setupStatePath("mdns-name")))
	switch {
	case saved == 1: // it already was the owner: who is only borrowing gives it back
		m.set(1, false)
	case saved >= 2 && saved <= mdnsLast && m.probe(mdnsNumbered(saved), ask) == "":
		m.mu.Lock()
		m.n, m.quiet = saved, time.Now()
		m.mu.Unlock()
	case m.probe(mdnsHosts[0], ask) == "":
		m.set(1, false)
	default:
		m.yield(ask)
	}
}

func lowerIPv4(mine net.IP, other string) bool {
	a, b := mine.To4(), net.ParseIP(other).To4()
	return a != nil && b != nil && binary.BigEndian.Uint32(a) < binary.BigEndian.Uint32(b)
}

// review runs every few seconds with the answers heard in the meantime.
func (m *mdnsNaming) review(mine net.IP, ask func([]byte)) {
	main := mdnsHosts[0]
	m.mu.Lock()
	n, borrow, since, quiet := m.n, m.borrow, m.since, m.quiet
	seen := m.other[main].at
	m.mu.Unlock()
	if n >= 2 { // two hotspots may have taken the same number at the same moment
		if ip := m.rival(mdnsNumbered(n), time.Now().Add(-mdnsPatience/2)); ip != "" && !lowerIPv4(mine, ip) {
			m.yield(ask)
			return
		}
	}
	switch {
	case n == 1:
		ip := m.rival(main, time.Now().Add(-mdnsPatience/2))
		if ip == "" {
			return
		}
		if since.IsZero() {
			m.mu.Lock()
			m.since = time.Now()
			m.mu.Unlock()
			if lowerIPv4(mine, ip) {
				ask(mdnsQuestion(main))
				return // the other one should leave; if it is an old version, it will not
			}
		} else if time.Since(since) < mdnsPatience {
			ask(mdnsQuestion(main))
			return
		}
		if time.Since(since) > 10*mdnsPatience && !since.IsZero() {
			m.mu.Lock()
			m.since = time.Time{} // an old dispute, already over
			m.mu.Unlock()
			return
		}
		m.yield(ask)
	case n >= 2 && borrow:
		ip := m.rival(main, time.Now().Add(-mdnsPatience/2))
		switch {
		case ip == "":
			if !since.IsZero() {
				m.mu.Lock()
				m.since = time.Time{}
				m.mu.Unlock()
			}
		case !lowerIPv4(mine, ip) || (!since.IsZero() && time.Since(since) > mdnsPatience):
			m.set(n, false) // the owner is back, or another borrower stays
		case since.IsZero():
			// If it is only borrowing too, it leaves at once and somebody keeps answering.
			m.mu.Lock()
			m.since = time.Now()
			m.mu.Unlock()
		}
	case n >= 2:
		if seen.After(quiet) {
			m.mu.Lock()
			m.quiet = seen
			m.mu.Unlock()
			return
		}
		if time.Since(quiet) > mdnsAway && m.probe(main, ask) == "" {
			m.set(n, true)
		}
	}
}
