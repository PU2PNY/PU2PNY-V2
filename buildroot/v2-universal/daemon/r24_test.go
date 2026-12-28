package main

import (
	"encoding/binary"
	"net"
	"testing"
)

func TestR24MDNSUnicastQUAndAPGuard(t *testing.T) {
	mdnsTestTimes(t)
	if !isAPIPv4(net.IPv4(10, 43, 0, 1)) {
		t.Fatal("expected 10.43.0.1 to be recognized as AP IPv4")
	}
	if isAPIPv4(net.IPv4(192, 168, 1, 50)) {
		t.Fatal("LAN IPv4 must not be treated as AP IPv4")
	}

	q := mdnsQuestion("pu2pny-v2.local")
	normal := handleMDNSQueryDetailed(q, net.IPv4(192, 168, 1, 50))
	if len(normal) != 1 || normal[0].unicast {
		t.Fatalf("expected single multicast reply, got %+v", normal)
	}

	qu := append([]byte(nil), q...)
	binary.BigEndian.PutUint16(qu[len(qu)-2:], 0x8001) // IN + QU bit (RFC 6762 §5.4)
	replies := handleMDNSQueryDetailed(qu, net.IPv4(192, 168, 1, 50))
	if len(replies) != 1 || !replies[0].unicast {
		t.Fatalf("expected single unicast QU reply, got %+v", replies)
	}
	if ans := mdnsAnswers(replies[0].pkt)["pu2pny-v2.local"]; !ans.Equal(net.IPv4(192, 168, 1, 50)) {
		t.Fatalf("unexpected A answer: %v", ans)
	}
}

func TestR24DirectActionReturnsUpdatedState(t *testing.T) {
	c := authEnv(t)("192.168.0.10")
	cfg := loadConfig()
	cfg.Callsign = "PU2AAA"
	if err := saveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	direct.mu.Lock()
	direct.node = nil
	direct.err = ""
	direct.mu.Unlock()

	code, m := c.do("POST", "/api/direct/action", `{"action":"enable","on":true}`)
	if code != 200 || m["ok"] != true {
		t.Fatalf("enable true failed: %d %v", code, m)
	}
	d, ok := m["direct"].(map[string]any)
	if !ok {
		t.Fatalf("expected direct payload in response, got %v", m)
	}
	if d["enabled"] != true || d["name"] != "PU2AAA" {
		t.Fatalf("unexpected direct state after enable: %v", d)
	}
	for _, k := range []string{"contacts", "groups", "blocked", "missed"} {
		if _, isSlice := d[k].([]any); !isSlice {
			t.Fatalf("expected %s to be a non-null JSON array, got %#v", k, d[k])
		}
	}

	code, m = c.do("POST", "/api/direct/action", `{"action":"enable","on":false}`)
	if code != 200 || m["ok"] != true {
		t.Fatalf("enable false failed: %d %v", code, m)
	}
	d, ok = m["direct"].(map[string]any)
	if !ok || d["enabled"] != false {
		t.Fatalf("unexpected direct state after disable: %v", m)
	}
}
