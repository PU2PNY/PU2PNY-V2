package main

import (
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func r34Setup(t *testing.T) {
	t.Helper()
	setupTestEnv(t)
	oldHist, oldFree := hist, histFreeMB
	hist = newHistStore()
	histFreeMB = func(string) int { return 500 }
	t.Cleanup(func() { hist, histFreeMB = oldHist, oldFree })
}

func r34Ev(call, mode string, ago time.Duration) LiveEvent {
	return LiveEvent{Timestamp: histTime(time.Now().Add(-ago)), Mode: mode, Callsign: call, Direction: "Network", Gateway: "XLX026", Module: "C", Duration: 3}
}

func r34Rows(m map[string]any) string {
	var s []string
	for _, r := range m["rows"].([]histRow) {
		s = append(s, fmt.Sprintf("%s:%d", r.Key, r.Count))
	}
	return strings.Join(s, " ")
}

func r34Restart() { hist = newHistStore(); hist.load() }

func TestR34HistorySurvivesRestartAndDayIsSeparate(t *testing.T) {
	r34Setup(t)
	hist.add(r34Ev("PU2OLD", "DMR", 72*time.Hour))
	hist.add(r34Ev("PU2MIZ", "D-Star", 3*time.Hour))
	hist.add(r34Ev("PU2MIZ/ND", "DMR", 2*time.Hour))
	hist.add(r34Ev("ON4AP", "D-Star", time.Hour))
	if err := hist.flush(); err != nil {
		t.Fatal(err)
	}
	hist.add(r34Ev("PU2MIZ", "D-Star", time.Minute)) // still only in memory
	check := func(when string) {
		t.Helper()
		if got := r34Rows(hist.list(false, "", "", 50)); got != "PU2MIZ:3 ON4AP:1 PU2OLD:1" {
			t.Fatalf("%s all: %s", when, got)
		}
		if got := r34Rows(hist.list(true, "", "", 50)); got != "PU2MIZ:3 ON4AP:1" {
			t.Fatalf("%s day: %s", when, got)
		}
		if got := r34Rows(hist.list(false, "DMR", "", 50)); got != "PU2MIZ:1 PU2OLD:1" {
			t.Fatalf("%s DMR: %s", when, got)
		}
		if got := r34Rows(hist.list(false, "", "on4", 50)); got != "ON4AP:1" {
			t.Fatalf("%s search: %s", when, got)
		}
		evs, more := hist.station(false, "PU2MIZ", "", 50)
		if len(evs) != 3 || more || evs[0].Timestamp < evs[1].Timestamp || evs[1].Timestamp < evs[2].Timestamp {
			t.Fatalf("%s events: %v %+v", when, more, evs)
		}
		if evs, more = hist.station(false, "PU2MIZ", "", 2); len(evs) != 2 || !more {
			t.Fatalf("%s limit: %d %v", when, len(evs), more)
		}
	}
	check("before")
	_ = hist.flush()
	r34Restart()
	check("after")
}

func TestR34ClearKeepsOnlyTheDayOfAoVivo(t *testing.T) {
	r34Setup(t)
	hist.add(r34Ev("PU2OLD", "DMR", 72*time.Hour))
	hist.add(r34Ev("PU2MIZ", "DMR", time.Hour))
	_ = hist.flush()
	if err := hist.clear(true); err != nil {
		t.Fatal(err)
	}
	for _, when := range []string{"now", "after restart"} {
		if got := r34Rows(hist.list(false, "", "", 50)); got != "" {
			t.Fatalf("%s: history kept %s", when, got)
		}
		if evs, _ := hist.station(false, "PU2MIZ", "", 50); len(evs) != 0 {
			t.Fatalf("%s: events kept", when)
		}
		if got := r34Rows(hist.list(true, "", "", 50)); got != "PU2MIZ:1" {
			t.Fatalf("%s: day %s", when, got)
		}
		r34Restart()
	}
	hist.add(r34Ev("PU2MIZ", "DMR", 0))
	_ = hist.flush()
	r34Restart()
	if evs, _ := hist.station(false, "PU2MIZ", "", 50); len(evs) != 1 {
		t.Fatalf("after clear: %d events", len(evs))
	}
	_ = hist.clear(false)
	if _, err := os.Stat(histDir()); !os.IsNotExist(err) || r34Rows(hist.list(true, "", "", 50)) != "" {
		t.Fatal("factory reset left history")
	}
}

func TestR34PowerCutLeavesTheRestReadable(t *testing.T) {
	r34Setup(t)
	hist.add(r34Ev("PU2AAA", "DMR", time.Hour))
	_ = hist.flush()
	f, _ := os.OpenFile(histSegPath(1), os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.WriteString(`{"k":"PU2BBB","t":"20`)
	_ = f.Close()
	r34Restart()
	hist.add(r34Ev("PU2CCC", "DMR", 0))
	_ = hist.flush()
	r34Restart()
	if got := r34Rows(hist.list(false, "", "", 50)); got != "PU2CCC:1 PU2AAA:1" {
		t.Fatal(got)
	}
}

func TestR34FullCardDropsTheOldest(t *testing.T) {
	r34Setup(t)
	for i := 0; i < 24000; i++ {
		call := "PU2NEW"
		if i < 1000 {
			call = "PU2OLD"
		}
		hist.add(r34Ev(call, "DMR", time.Duration(24000-i)*time.Minute))
		if i%500 == 499 {
			_ = hist.flush()
		}
	}
	files := len(hist.segs)
	if files < 4 {
		t.Fatalf("only %d files", files)
	}
	histFreeMB = func(string) int { return histReserveMB - 1 }
	hist.makeRoom()
	var size int64
	for _, s := range hist.segs {
		size += s.size
	}
	if len(hist.segs) >= files || size > histKeepMin {
		t.Fatalf("%d files, %d bytes", len(hist.segs), size)
	}
	list := hist.list(false, "", "", 50)
	evs, _ := hist.station(false, "PU2NEW", "", 1000000)
	if r34Rows(list) != fmt.Sprintf("PU2NEW:%d", len(evs)) || len(evs) == 0 {
		t.Fatalf("index %s, card %d", r34Rows(list), len(evs))
	}
}

func TestR34TimeFixedWhenTheClockArrives(t *testing.T) {
	r34Setup(t)
	ev := r34Ev("PU2AAA", "DMR", 0)
	ev.Timestamp = "1970-01-01T00:01:00Z"
	hist.add(ev)
	if evs, _ := hist.station(true, "PU2AAA", "", 5); len(evs) != 1 || evs[0].Timestamp < histTime(time.Now().Add(-time.Minute)) {
		t.Fatalf("%+v", evs)
	}
}

func TestR34ClearNeedsThePassword(t *testing.T) {
	need, _ := panelProtected(httptest.NewRequest("POST", "/api/history/clear", nil))
	if !need {
		t.Fatal("anyone could erase the history")
	}
	if need, _ = panelProtected(httptest.NewRequest("GET", "/api/history/stations", nil)); need {
		t.Fatal("reading the history asks for the password")
	}
}

func TestR34FiveWifiNetworks(t *testing.T) {
	setupTestEnv(t)
	_ = writeSetupState("wifi-profiles.json", []byte(`{"primary":{"ssid":"A","password":"a"},"secondary":{"ssid":"B","password":"b"},"country":"BR"}`))
	for slot, ssid := range map[int]string{3: "C", 4: "D", 5: "E"} {
		if code, _ := postTo(t, "/api/network/wifi/profiles", fmt.Sprintf(`{"action":"save-backup","slot":%d,"ssid":"%s","password":"%s"}`, slot, ssid, strings.ToLower(ssid))); code != 200 {
			t.Fatal(slot, code)
		}
	}
	for _, slot := range []string{"1", "6", "-1"} {
		if code, _ := postTo(t, "/api/network/wifi/profiles", `{"action":"save-backup","slot":`+slot+`,"ssid":"X"}`); code != 400 {
			t.Fatal("slot accepted", slot)
		}
	}
	order := func(nets []wifiSaved) string {
		s := ""
		for _, n := range nets {
			s += n.SSID + n.Password
		}
		return s
	}
	st := loadWifiProfiles()
	if got := order(st.saved()); got != "AaBbCcDdEe" {
		t.Fatal(got)
	}
	if got := order(nearFirst(st.saved(), []ScannedNet{{SSID: "E"}, {SSID: "C"}})); got != "CcEeAaBbDd" {
		t.Fatal(got)
	}
	_, _ = postTo(t, "/api/network/wifi/profiles", `{"action":"remove-backup","slot":3}`)
	_, _ = postTo(t, "/api/network/wifi/profiles", `{"action":"set-label","slot":5,"label":"Sítio"}`)
	st = loadWifiProfiles()
	if got := order(st.saved()); got != "AaBbDdEe" || st.Extra[2].Label != "Sítio" {
		t.Fatal(got)
	}
}

func TestR34NoCarrier(t *testing.T) {
	d := t.TempDir()
	put := func(i, v string) {
		_ = os.MkdirAll(d+"/"+i, 0o755)
		_ = os.WriteFile(d+"/"+i+"/carrier", []byte(v+"\n"), 0o644)
	}
	if noCarrier(d) {
		t.Fatal("nothing known is not a loss")
	}
	put("lo", "1")
	put("eth0", "0")
	if !noCarrier(d) {
		t.Fatal("cable out not seen")
	}
	put("wlan0", "1")
	if noCarrier(d) {
		t.Fatal("Wi-Fi is on")
	}
}
