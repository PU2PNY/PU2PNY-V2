package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func postTo(t *testing.T, path, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest("POST", "http://pu2pny.local"+path, strings.NewReader(body))
	req.Header.Set("Origin", "http://pu2pny.local")
	rec := httptest.NewRecorder()
	buildMux().ServeHTTP(rec, req)
	var m map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &m)
	return rec.Code, m
}

func TestR13APRSSettingsAreSaved(t *testing.T) {
	setupTestEnv(t)
	c := defaultConfig()
	c.Callsign = "PU2PNY"
	_ = saveConfig(c)
	code, m := postTo(t, "/api/aprs", `{"enabled":true,"position_enabled":true,"ssid":"7","server":"soam.aprs2.net","port":"14580","latitude":"-23,3155","longitude":"-46.2214","beacon_interval_min":"20","comment":"Casa","passcode":"123"}`)
	if code != 200 {
		t.Fatalf("%d %v", code, m)
	}
	var saved map[string]any
	if err := json.Unmarshal([]byte(readFile(aprsSettingsPath())), &saved); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"enabled": true, "callsign": "PU2PNY", "ssid": 7.0, "port": 14580.0, "latitude": -23.3155, "longitude": -46.2214, "beacon_interval_min": 20.0, "comment": "Casa", "aprs_comment": "Casa"}
	for k, v := range want {
		if saved[k] != v {
			t.Errorf("%s = %v, want %v", k, saved[k], v)
		}
	}
	if saved["passcode"] != nil {
		t.Error("passcode must not be stored")
	}
	// An emptied SSID used to crash the helper; bad values must be refused, keeping the file.
	if code, _ = postTo(t, "/api/aprs", `{"ssid":""}`); code != 200 {
		t.Errorf("empty ssid: %d", code)
	}
	if code, _ = postTo(t, "/api/aprs", `{"latitude":"abc"}`); code != 400 {
		t.Errorf("bad latitude: %d", code)
	}
	// Changing the operator's callsign must reach APRS on the next save.
	c = loadConfig()
	c.Callsign = "PU2XYZ"
	_ = saveConfig(c)
	if _, m = postTo(t, "/api/aprs", `{}`); m["settings"].(map[string]any)["callsign"] != "PU2XYZ" {
		t.Errorf("stale callsign: %v", m)
	}
}

func TestR13WifiLabels(t *testing.T) {
	setupTestEnv(t)
	// File written by R12 has no labels; the password must survive every edit.
	_ = writeSetupState("wifi-profiles.json", []byte(`{"primary":{"ssid":"A","password":"secret-a"},"country":"BR"}`))
	if code, _ := postTo(t, "/api/network/wifi/profiles", `{"action":"set-label","slot":2,"label":"x"}`); code != 400 {
		t.Errorf("label on empty slot: %d", code)
	}
	_, _ = postTo(t, "/api/network/wifi/profiles", `{"action":"save-secondary","ssid":"B","password":"secret-b","label":"Móvel"}`)
	if code, _ := postTo(t, "/api/network/wifi/profiles", `{"action":"set-label","slot":1,"label":"  Casa  "}`); code != 200 {
		t.Errorf("set-label: %d", code)
	}
	st := loadWifiProfiles()
	if st.Primary.Label != "Casa" || st.Primary.Password != "secret-a" || st.Secondary.Label != "Móvel" || st.Secondary.Password != "secret-b" {
		t.Fatalf("%+v %+v", st.Primary, st.Secondary)
	}
	if c := renderWPAConf(*st.Primary, "BR"); strings.Contains(c, "Casa") {
		t.Error("label must not reach wpa_supplicant")
	}
}
