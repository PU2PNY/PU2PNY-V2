package main

import (
	"net"
	"strings"
	"testing"
	"time"
)

func mdnsTestTimes(t *testing.T) {
	setupTestEnv(t)
	a, b, c, d := mdnsProbeWait, mdnsPatience, mdnsAway, mdnsSame
	mdnsProbeWait, mdnsPatience, mdnsAway = 5*time.Millisecond, 200*time.Millisecond, 150*time.Millisecond
	mdnsSame = func(ip string) bool { return ip != "192.168.0.99" } // .99: a router repeating old answers
	t.Cleanup(func() { mdnsProbeWait, mdnsPatience, mdnsAway, mdnsSame = a, b, c, d })
}

// house answers like other hotspots of the same network.
func house(m *mdnsNaming, taken map[string]string) func([]byte) {
	return func(q []byte) {
		name, _, _ := decodeDNSName(q, 12)
		if ip := taken[name]; ip != "" {
			m.heard(buildMDNSResponse(0, name, net.ParseIP(ip)))
		}
	}
}

func TestR23TwoHotspotsTwoNames(t *testing.T) {
	mdnsTestTimes(t)
	main, two := "pu2pny-v2.local", "pu2pny-v2-2.local"
	mine := net.IPv4(192, 168, 0, 20)
	m := &mdnsNaming{}
	m.choose(house(m, map[string]string{main: "192.168.0.99"}))
	if m.n != 1 {
		t.Fatal("quem não é hotspot tirou o nome", m.n)
	}
	// Old version on the other side, which never leaves: after some time this one leaves.
	other := house(m, map[string]string{main: "192.168.0.30"})
	for end := time.Now().Add(3 * time.Second); m.n == 1 && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		other(mdnsQuestion(main))
		m.review(mine, other)
	}
	if m.n != 2 || strings.Join(m.names(), " ") != two {
		t.Fatal(m.names())
	}
	// Restart: keeps its number, even with the other one turned off.
	m = &mdnsNaming{}
	nobody := func([]byte) {}
	m.choose(nobody)
	if m.names()[0] != two {
		t.Fatal(m.names())
	}
	time.Sleep(200 * time.Millisecond)
	m.review(mine, nobody)
	if !m.borrow || m.names()[0] != two || m.names()[1] != main {
		t.Fatal("ninguém responde pelo nome principal", m.names())
	}
	other = house(m, map[string]string{main: "192.168.0.30"}) // the owner is back
	for end := time.Now().Add(3 * time.Second); m.borrow && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		other(mdnsQuestion(main))
		m.review(mine, other)
	}
	if m.borrow {
		t.Fatal("não devolveu o nome")
	}
	// Third hotspot, first time in this house.
	_ = writeSetupState("mdns-name", []byte(""))
	m = &mdnsNaming{}
	m.choose(house(m, map[string]string{main: "192.168.0.30", two: "192.168.0.31"}))
	if m.names()[0] != "pu2pny-v2-3.local" {
		t.Fatal(m.names())
	}
	// Both owners: the higher address leaves at once.
	_ = writeSetupState("mdns-name", []byte("1"))
	m = &mdnsNaming{}
	m.choose(nobody)
	other = house(m, map[string]string{main: "192.168.0.5"})
	other(mdnsQuestion(main))
	m.review(mine, other)
	if m.n != 2 {
		t.Fatal(m.n)
	}
}

func TestR23MDNSWire(t *testing.T) {
	mdnsTestTimes(t)
	q := append(mdnsQuestion("pu2pny-v2.local")[:0:0], mdnsQuestion("pu2pny-v2.local")...)
	q[len(q)-3] = 28 // AAAA
	r := handleMDNSQuery(q, net.IPv4(192, 168, 0, 9))
	if len(r) != 1 || len(mdnsAnswers(r[0])) != 0 {
		t.Fatal("AAAA", r)
	}
	q = mdnsQuestion("pu2pny-v2.local")
	q[0] = 7
	l := legacyMDNS(q, handleMDNSQuery(q, net.IPv4(192, 168, 0, 9))[0])
	if l[0] != 7 || l[5] != 1 || !mdnsAnswers(l)["pu2pny-v2.local"].Equal(net.IPv4(192, 168, 0, 9)) {
		t.Fatal(l)
	}
	for i := range l {
		mdnsAnswers(l[:i]) // must not panic
	}
}

func TestR23DirectReadyWithoutReload(t *testing.T) {
	c := authEnv(t)("192.168.0.10")
	cfg := loadConfig()
	cfg.Callsign = "PU2AAA"
	if err := saveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	direct.node = nil
	_ = editDirectStore(func(d *directStore) error { d.Enabled = true; return nil })
	_, m := c.do("GET", "/api/direct", "")
	if m["name"] != "PU2AAA" || m["available"] != false || m["enabled"] != true {
		t.Fatal(m)
	}
}

// Two new hotspots enter together: both took number 2, and both answer for the owner who
// went away. Each conflict must leave exactly one of them.
func TestR23SameMoment(t *testing.T) {
	mdnsTestTimes(t)
	ip := []net.IP{net.IPv4(192, 168, 0, 20), net.IPv4(192, 168, 0, 21)}
	m := []*mdnsNaming{{n: 2, borrow: true}, {n: 2, borrow: true}}
	ask := func(me int) func([]byte) {
		return func(q []byte) {
			name, _, _ := decodeDNSName(q, 12)
			for _, x := range m[1-me].names() {
				if x == name {
					m[me].heard(buildMDNSResponse(0, name, ip[1-me]))
				}
			}
		}
	}
	for k := 0; k < 12; k++ {
		for i := range m {
			ask(i)(mdnsQuestion(mdnsHosts[0]))
			ask(i)(mdnsQuestion("pu2pny-v2-2.local"))
		}
		for i := range m {
			m[i].review(ip[i], ask(i))
		}
		if !m[0].borrow && !m[1].borrow {
			t.Fatal("ninguém ficou com o nome principal")
		}
		time.Sleep(40 * time.Millisecond)
	}
	if m[0].n != 2 || m[1].n != 3 || !m[0].borrow || m[1].borrow {
		t.Fatal(m[0].names(), m[1].names())
	}
}
