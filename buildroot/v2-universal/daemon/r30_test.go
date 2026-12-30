package main

import (
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// Chosen busy: the contacts see it, the call does not ring and is told once as missed.
func TestDirectChosenBusy(t *testing.T) {
	srv := directServerForTest(t)
	ha, hb := &fakeHost{proto: "DMR"}, &fakeHost{proto: "DSTAR", modes: []string{"DMR"}, policy: "busy"}
	a, b := station(t, srv, "PU2AAA", ha), station(t, srv, "PU2BBB", hb)
	available(t, a, b)
	on, busy, proto := a.status("PU2BBB")
	if !on || !busy || proto != "DSTAR" {
		t.Fatal(on, busy, proto)
	}
	_ = a.Call([]string{"PU2BBB"}, "")
	until(t, "recusar", func() bool { return a.Snapshot()["state"] == "idle" })
	if s := a.Snapshot()["last"].(string); !strings.Contains(s, "ocupado") {
		t.Fatal(s)
	}
	if b.Snapshot()["state"] != "idle" {
		t.Fatal("tocou")
	}
	time.Sleep(50 * time.Millisecond)
	hb.mu.Lock()
	defer hb.mu.Unlock()
	if n := strings.Count(strings.Join(hb.events, " "), "missed"); n != 1 {
		t.Fatal("chamada perdida", n, hb.events)
	}
}

func TestDirectPresenceAPI(t *testing.T) {
	c := authEnv(t)("192.168.0.10")
	get := func() any { _, m := c.do("GET", "/api/direct", ""); return m["presence"] }
	if get() != "off" {
		t.Fatal(get())
	}
	_ = editDirectStore(func(d *directStore) error {
		d.Enabled, d.Busy, d.Contacts = true, true, []directContact{{Callsign: "PY2ABC"}}
		return nil
	})
	if get() != "busy" || direct.Policy("PY2ABC", directInvite{}) != "busy" {
		t.Fatal(get())
	}
	_, _ = c.do("POST", "/api/direct/action", `{"action":"enable","on":false}`)
	if d := loadDirectStore(); d.Enabled || d.Busy || len(d.Contacts) != 1 {
		t.Fatal("desconectar tem que guardar os contatos", d)
	}
}

func TestKnownMode(t *testing.T) {
	if knownMode("dstar") != "DSTAR" || knownMode("<b>") != "" {
		t.Fatal("modo")
	}
}

func TestAprsStations(t *testing.T) {
	old := aprsStationsPath
	aprsStationsPath = t.TempDir() + "/s.json"
	defer func() { aprsStationsPath = old }()
	get := func() string {
		w := httptest.NewRecorder()
		aprsStationsHandler(w, httptest.NewRequest("GET", "/api/aprs/stations", nil))
		return w.Body.String()
	}
	if s := get(); !strings.Contains(s, `"stations":[]`) {
		t.Fatal(s)
	}
	_ = os.WriteFile(aprsStationsPath, []byte(`{"listening":true,"stations":[{"call":"PU2AAA-9"}]}`), 0o600)
	if s := get(); !strings.Contains(s, "PU2AAA-9") || !strings.Contains(s, `"now":`) {
		t.Fatal(s)
	}
	m := map[string]any{"map_range_km": "9999"}
	if normalizeAPRS(m) == nil {
		t.Fatal("raio")
	}
}
