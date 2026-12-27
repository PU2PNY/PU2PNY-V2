package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func resetLive(t *testing.T) {
	t.Helper()
	clear := func() {
		liveMu.Lock()
		liveActive, liveHistory = nil, nil
		liveMu.Unlock()
		resetGatewayLinks()
	}
	clear()
	t.Cleanup(clear)
}

func TestR12RadioIDListSemicolonFormat(t *testing.T) {
	setupTestEnv(t)
	_ = os.MkdirAll(hostsDataDir(), 0o755)
	// Same layout the public list has today, saved by an older version as DMRIds.dat.
	legacy := "310;N0AAA;\n1023007;VA3BOC;\n2080001;F1AAA;\n7240001;PY2ABC;\n7241465;PU2PNY;\n7247088;PU2XYZ;\n9990001;ZZ9ZZ;\n"
	_ = os.WriteFile(displayIDsPath(), []byte(legacy), 0o644)
	migrateLegacyIDList()
	for id, want := range map[string]string{"1023007": "VA3BOC", "7241465": "PU2PNY", "7247088": "PU2XYZ", "9990001": "ZZ9ZZ", "2080001": "F1AAA", "7241466": "", "99999999": ""} {
		if got := lookupLocalDMRCall(id); got != want {
			t.Errorf("lookupLocalDMRCall(%s) = %q, want %q", id, got, want)
		}
	}
	changed, usable := buildDisplayIDs(Config{DMRID: "7241465"})
	out := readFile(displayIDsPath())
	if !changed || usable || strings.Contains(out, ";") || !strings.Contains(out, "7241465,PU2PNY,") {
		t.Fatalf("changed=%v usable=%v list=%q", changed, usable, out)
	}
	if changed, usable = buildDisplayIDs(Config{DMRID: "7241465"}); changed || !usable {
		t.Fatalf("second run must be a no-op, got changed=%v usable=%v", changed, usable)
	}
}

func TestR12OperatorLookupPhotoAndRadioIDRules(t *testing.T) {
	setupTestEnv(t)
	resetLive(t)
	var api, photoDown atomic.Int32
	png := append([]byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}, make([]byte, 80)...)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/api"):
			api.Add(1)
			_, _ = w.Write([]byte(`{"results":[{"id":7241465,"callsign":"PU2PNY","fname":"Dario","surname":"","city":"Santa Isabel","state":"Sao Paulo","country":"Brazil"}]}`))
		case photoDown.Load() == 1:
			http.Error(w, "down", 502)
		case r.URL.Query().Get("image") == "1":
			_, _ = w.Write(png)
		default:
			_, _ = w.Write([]byte(`{"ok":true,"photo":true}`))
		}
	}))
	defer srv.Close()
	oldAPI, oldXLX, oldDir, oldQRZ, oldHam := radioIDAPIURL, xlxQRZBaseURL, photoCacheDir, qrzDBURL, hamqthURL
	radioIDAPIURL, xlxQRZBaseURL, photoCacheDir = srv.URL+"/api/", srv.URL+"/photo", filepath.Join(t.TempDir(), "ph")
	qrzDBURL, hamqthURL = srv.URL+"/photo/", srv.URL+"/photo/"
	defer func() {
		resetOperatorLookups()
		radioIDAPIURL, xlxQRZBaseURL, photoCacheDir, qrzDBURL, hamqthURL = oldAPI, oldXLX, oldDir, oldQRZ, oldHam
	}()

	// A network failure must not be remembered as "this station has no photo".
	photoDown.Store(1)
	_ = fetchQRZPhoto(t.Context(), "PU2PNY")
	if m := readPhotoMeta("PU2PNY"); m != nil {
		t.Fatalf("failure stored as negative: %+v", m)
	}
	photoDown.Store(0)

	recordMQTTMessage("host/json", []byte(`{"DMR":{"source":"network","action":"start","slot":2,"src_id":7241465,"dst_id":6,"group":"yes","src_info":"7241465"}}`))
	deadline := time.Now().Add(5 * time.Second)
	var ev LiveEvent
	for time.Now().Before(deadline) {
		ev, _ = liveSnapshot()["active"].(LiveEvent)
		if ev.Name != "" && ev.PhotoURL != "" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if ev.Callsign != "PU2PNY" || ev.Name != "Dario" || ev.City != "Santa Isabel" || ev.CountryCode != "BR" || ev.PhotoURL == "" || ev.PhotoState != "ok" {
		t.Fatalf("live event not completed: %+v", ev)
	}
	// Asked once; later calls (also by callsign, also after a restart) use the saved record.
	saveOperatorStore()
	resetOperatorLookups()
	if p := lookupOperator(t.Context(), "PU2PNY", nil); p == nil || p.Name != "Dario" || api.Load() != 1 {
		t.Fatalf("p=%+v api calls=%d, want 1", p, api.Load())
	}
}

func TestR12CallNeverStaysStuck(t *testing.T) {
	setupTestEnv(t)
	resetLive(t)
	start := []byte(`{"DMR":{"source":"network","action":"start","slot":2,"src_id":1,"dst_id":6,"group":"yes","src_info":"PU2PNY"}}`)
	for _, end := range []string{
		`{"MMDVM":{"mode":"idle"}}`,
		`{"MMDVM":{"message":"MMDVM-Host is starting"}}`,
		`{"DMR":{"action":"timeout","slot":2}}`,
	} {
		recordMQTTMessage("host/json", start)
		recordMQTTMessage("host/json", []byte(end))
		if a := liveSnapshot()["active"]; a != nil {
			t.Fatalf("still active after %s", end)
		}
	}
	// The other slot ending must not close this call, nor a mode change to DMR.
	recordMQTTMessage("host/json", start)
	recordMQTTMessage("host/json", []byte(`{"DMR":{"action":"end","slot":1,"duration":1}}`))
	recordMQTTMessage("host/json", []byte(`{"MMDVM":{"mode":"DMR"}}`))
	if liveSnapshot()["active"] == nil {
		t.Fatal("call closed by an unrelated event")
	}
}

func TestR12GatewayLinkState(t *testing.T) {
	setupTestEnv(t)
	resetLive(t)
	ysf := Config{Protocol: "YSF", NetworkKind: "YSF", ServerName: "BR-XLX026"}
	step := func(topic, msg string, c Config, want, module string) {
		t.Helper()
		recordGatewayMQTT(topic, []byte(msg))
		if l, _ := gatewayLinkFor(c); l.State != want || l.Module != module {
			t.Fatalf("%s -> %+v, want %s/%s", msg, l, want, module)
		}
	}
	step("ysf-gateway/json", `{"link":{"action":"linking","reason":"startup","reflector":"BR-XLX026       ","protocol":"ysf"}}`, ysf, linkConnecting, "")
	step("ysf-gateway/json", `{"link":{"action":"linking","reason":"established","reflector":"BR-XLX026       ","protocol":"ysf"}}`, ysf, linkConnected, "")
	step("ysf-gateway/json", `{"link":{"action":"failed","reason":"timer","reflector":"BR-XLX026"}}`, ysf, linkDisconnected, "")
	dmr := Config{Protocol: "DMR", NetworkKind: "XLX", ServerName: "XLX026"}
	step("dmr-gateway/json", `{"link":{"action":"linking","reason":"network","network":"XLX026","module":"C"}}`, dmr, linkConnected, "C")
	step("dmr-gateway/json", `{"link":{"action":"unlinked","reason":"network","network":"XLX026"}}`, dmr, linkDisconnected, "")

	log := "[INFO] DCS link to DCS026 D established\n"
	if l, n := dstarLinkFromLog(log); l.State != linkConnected || l.Module != "D" || n != "DCS026" {
		t.Fatalf("dstar: %+v %q", l, n)
	}
	if l, _ := dstarLinkFromLog(log + "[INFO] DCS link to DCS026 D has failed (poll inactivity)\n"); l.State != linkDisconnected {
		t.Fatalf("dstar failed: %+v", l)
	}
	if l, _ := dstarLinkFromLog(""); l.State != linkConnecting {
		t.Fatalf("dstar empty: %+v", l)
	}
}

func TestR12DisplayStaticAndYSFWithoutDNS(t *testing.T) {
	setupTestEnv(t)
	// A display.json saved by R11 has scroll=true and must become still by itself.
	_ = writeSetupState("display.json", []byte(`{"type":"oled","enabled":true,"scroll":true,"logo_saver":true}`))
	if err := writeDisplayConfigsWithConfig(loadDisplayConfig(), Config{}); err != nil {
		t.Fatal(err)
	}
	if ini := readFile(filepath.Join(mmdvmDir, "MMDVM-Display.ini")); !strings.Contains(ini, "\nScroll=0\n") || !strings.Contains(ini, "\nLogoScreensaver=1\n") {
		t.Fatalf("OLED not static:\n%s", ini)
	}
	fcs := func(name string) string {
		_ = writeYSFGatewayINI(Config{Callsign: "PU2PNY", DMRID: "7241465", ServerName: name})
		_, s, _ := strings.Cut(readFile(filepath.Join(mmdvmDir, "YSFGateway.ini")), "[FCS Network]\n")
		return strings.SplitN(s, "\n", 2)[0]
	}
	if fcs("BR-XLX026") != "Enable=0" || fcs("FCS00190") != "Enable=1" {
		t.Fatalf("FCS flag wrong: %s / %s", fcs("BR-XLX026"), fcs("FCS00190"))
	}
}

func TestR12SanitizeCallAndSSELatest(t *testing.T) {
	for in, want := range map[string]string{"PU2PNY-ND": "PU2PNY", "pu2pny/dar": "PU2PNY", "CT7/PU2PNY": "PU2PNY", "PY2KCT B": "PY2KCT", "7241465": "7241465", "": ""} {
		if got := sanitizeCallBase(in); got != want {
			t.Errorf("sanitizeCallBase(%q)=%q want %q", in, got, want)
		}
	}
	ch := make(chan []byte, 1)
	for _, v := range []string{"a", "b", "c"} {
		pushLatest(ch, []byte(v))
	}
	if string(<-ch) != "c" {
		t.Error("slow client must end on the newest state")
	}
	var v map[string]any
	if json.Unmarshal([]byte(marshalCompact(linkSnapshot(Config{}, true))), &v) != nil || v["reason"] != "not_configured" {
		t.Errorf("link snapshot: %v", v)
	}
}
