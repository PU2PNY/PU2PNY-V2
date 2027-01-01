package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func setupTestEnv(t *testing.T) (tmp string) {
	t.Helper()
	aside.Wait()
	feedPause = 0
	resetOperatorLookups()
	t.Cleanup(resetOperatorLookups)
	t.Cleanup(aside.Wait)
	tmp = t.TempDir()
	setupDataDir = filepath.Join(tmp, "data")
	dataDir = setupDataDir
	mmdvmDir = filepath.Join(tmp, "mmdvm")
	otaBackupDir = filepath.Join(tmp, "ota-backup")
	otaVersionFile = filepath.Join(tmp, "etc", "pu2pny", "version")
	wwwDir = filepath.Join(tmp, "www")
	_ = os.MkdirAll(wwwDir, 0o755)
	_ = os.WriteFile(filepath.Join(wwwDir, "index.html"), []byte("<html>panel</html>"), 0o644)
	_ = os.WriteFile(filepath.Join(wwwDir, "wizard.html"), []byte("<html>wizard</html>"), 0o644)
	return tmp
}

func TestMMDVMHostINIMatchesUpstreamSchema(t *testing.T) {
	setupTestEnv(t)
	c := defaultConfig()
	c.Callsign = "PU2PNY"
	c.DMRID = "7241234"
	c.Protocol = "DMR"
	c.RXHz = 433500000
	c.TXHz = 433500000
	c.UseMode = "hotspot"
	c.ColorCode = 1
	c.DMRSlot = "2"
	c.ServerAddress = "7242.master.brandmeister.network"
	c.ServerPort = 62031
	c.ModemPort = "/dev/serial0"

	ini := renderMMDVMHostINI(c)
	// Upstream g4klx/MMDVM-Host keys (must be present!)
	for _, want := range []string{
		"UARTPort=/dev/serial0",
		"UARTSpeed=115200",
		"RXFrequency=433500000",
		"TXFrequency=433500000",
		"MQTTLevel=1",
		"Name=host",
		"GatewayAddress=127.0.0.1",
		"GatewayPort=62031",
		"LocalAddress=127.0.0.1",
		"LocalPort=62032",
		"Slot1=0",
		"Slot2=1",
	} {
		if !strings.Contains(ini, want) {
			t.Fatalf("MMDVM-Host.ini missing required upstream key %q\n%s", want, ini)
		}
	}
	// Broken legacy keys that caused MMDVM-Host to ignore modem/frequencies/DMR network
	for _, forbidden := range []string{
		"\nPort=/dev/serial0",
		"\nSpeed=115200",
		"\n[Info]\n",
		"\nDisplay=None",
		"\nFileRoot=MMDVM",
		"\nLocal=62032",
	} {
		if strings.Contains(ini, forbidden) {
			t.Fatalf("MMDVM-Host.ini contains broken legacy key %q", forbidden)
		}
	}
}

func TestAllProtocolsGenerateGatewayConfigs(t *testing.T) {
	setupTestEnv(t)
	cases := []struct {
		proto    string
		flagFile string
		cfgFile  string
	}{
		{"DMR", "enable.dmr", "DMRGateway.ini"},
		{"YSF", "enable.ysf", "YSFGateway.ini"},
		{"DSTAR", "enable.dstar", "dstargateway.cfg"},
		{"P25", "enable.p25", "P25Gateway.ini"},
		{"NXDN", "enable.nxdn", "NXDNGateway.ini"},
		{"POCSAG", "enable.pocsag", "DAPNETGateway.ini"},
		{"M17", "enable.m17", "M17Gateway.ini"},
		{"FM", "enable.fm", "FMGateway.ini"},
	}
	for _, tc := range cases {
		c := defaultConfig()
		c.Callsign = "PU2PNY"
		c.DMRID = "7241234"
		c.Protocol = tc.proto
		c.RXHz = 433500000
		c.TXHz = 433500000
		c.ServerName = "TEST-REF"
		c.ServerAddress = "127.0.0.1"
		c.ServerPort = 62031
		if err := writeAllRadioConfigs(c); err != nil {
			t.Fatalf("protocol %s failed: %v", tc.proto, err)
		}
		if _, err := os.Stat(filepath.Join(mmdvmDir, tc.flagFile)); err != nil {
			t.Fatalf("protocol %s missing flag %s", tc.proto, tc.flagFile)
		}
		if _, err := os.Stat(filepath.Join(mmdvmDir, tc.cfgFile)); err != nil {
			t.Fatalf("protocol %s missing config %s", tc.proto, tc.cfgFile)
		}
	}
}

func TestOTARollbackPreservesExecutePermissions(t *testing.T) {
	tmp := setupTestEnv(t)
	rootPrefix := filepath.Join(tmp, "fake-root")
	binPath := filepath.Join(rootPrefix, "usr", "local", "bin", "pu2pnyd")
	initPath := filepath.Join(rootPrefix, "etc", "init.d", "S50pu2pny")
	htmlPath := filepath.Join(rootPrefix, "www", "index.html")
	_ = os.MkdirAll(filepath.Dir(binPath), 0o755)
	_ = os.MkdirAll(filepath.Dir(initPath), 0o755)
	_ = os.MkdirAll(filepath.Dir(htmlPath), 0o755)
	_ = os.WriteFile(binPath, []byte("old-bin"), 0o755)
	_ = os.WriteFile(initPath, []byte("old-init"), 0o755)
	_ = os.WriteFile(htmlPath, []byte("old-html"), 0o644)

	files := []otaFile{
		{target: "/usr/local/bin/pu2pnyd", data: []byte("new-bin"), mode: 0o755},
		{target: "/etc/init.d/S50pu2pny", data: []byte("new-init"), mode: 0o755},
		{target: "/www/index.html", data: []byte("new-html"), mode: 0o644},
	}
	bdir, err := backupAndApply(files, "v2.0.1", rootPrefix)
	if err != nil {
		t.Fatalf("backupAndApply failed: %v", err)
	}
	if b, _ := os.ReadFile(binPath); string(b) != "new-bin" {
		t.Fatalf("expected new-bin, got %q", string(b))
	}

	// Rollback must restore content AND preserve 0755 execute bits (never 0644 brick!)
	if err := restoreBackupAt(filepath.Base(bdir), rootPrefix); err != nil {
		t.Fatalf("restoreBackupAt failed: %v", err)
	}
	for _, p := range []string{binPath, initPath} {
		st, err := os.Stat(p)
		if err != nil {
			t.Fatalf("stat %s: %v", p, err)
		}
		if st.Mode().Perm()&0o111 == 0 {
			t.Fatalf("CRITICAL REGRESSION: %s lost execute bit after OTA rollback (mode=%o)", p, st.Mode().Perm())
		}
	}
	if b, _ := os.ReadFile(binPath); string(b) != "old-bin" {
		t.Fatalf("expected old-bin after rollback, got %q", string(b))
	}
}

func TestDisplaySingleOwnerSerialPortArbitration(t *testing.T) {
	setupTestEnv(t)
	// Nextion on modem UART must NEVER enable NextionDriver (would fight MMDVM-Host for /dev/serial0!)
	d := defaultDisplayConfig()
	d.Type = "nextion"
	d.Connection = "modem"
	d.Port = "/dev/serial0"
	d.Layout = 2
	d.UseNextionDrv = true
	if err := writeDisplayConfigs(d); err != nil {
		t.Fatalf("writeDisplayConfigs failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(mmdvmDir, "enable.nextiondriver")); err == nil {
		t.Fatalf("NextionDriver must NOT be enabled when Nextion is attached to modem UART")
	}
	ini := readFile(filepath.Join(mmdvmDir, "MMDVM-Display.ini"))
	if !strings.Contains(ini, "Port=modem") {
		t.Fatalf("expected Port=modem in MMDVM-Display.ini, got:\n%s", ini)
	}

	// Nextion on separate USB-TTL with ON7LDS uses NextionDriver PTY (single owner per port!)
	d.Connection = "usb"
	d.Port = "/dev/ttyUSB0"
	if err := writeDisplayConfigs(d); err != nil {
		t.Fatalf("writeDisplayConfigs USB failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(mmdvmDir, "enable.nextiondriver")); err != nil {
		t.Fatalf("expected enable.nextiondriver for USB ON7LDS")
	}
	ini = readFile(filepath.Join(mmdvmDir, "MMDVM-Display.ini"))
	if !strings.Contains(ini, "Port=/run/2pny-nextiondriver/ttyNextionDriver") {
		t.Fatalf("expected PTY link in MMDVM-Display.ini, got:\n%s", ini)
	}
}

func TestWifiScanParsingAndBackupProfilesAPI(t *testing.T) {
	setupTestEnv(t)
	sample := `BSS aa:bb:cc:dd:ee:01(on wlan0)
	freq: 2437
	signal: -52.00 dBm
	SSID: Casa_WiFi
BSS aa:bb:cc:dd:ee:02(on wlan0)
	freq: 2412
	signal: -74.00 dBm
	SSID: Backup_4G
`
	nets := parseIWScan(sample)
	if len(nets) != 2 || nets[0].SSID != "Casa_WiFi" || nets[0].Channel != 6 || nets[0].RSSIdBm != -52 {
		t.Fatalf("unexpected parseIWScan result: %+v", nets)
	}

	// Test numeric RSSI parser prevents "-55 dBm dBm" bug
	if v, ok := parseRSSIdBm("signal: -55 dBm"); !ok || v != -55 {
		t.Fatalf("parseRSSIdBm failed: %d %v", v, ok)
	}

	// Test saving secondary (backup) Wi-Fi profile via API
	mux := buildMux()
	req := httptest.NewRequest(http.MethodPost, "/api/network/wifi/profiles",
		strings.NewReader(`{"action":"save-secondary","ssid":"Backup_4G","password":"secret"}`))
	req.Host = "10.43.0.1"
	req.Header.Set("Origin", "http://10.43.0.1")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("save-secondary returned %d: %s", rec.Code, rec.Body.String())
	}

	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/api/network/wifi/profiles", nil))
	var resp map[string]any
	_ = json.Unmarshal(rec2.Body.Bytes(), &resp)
	sec, _ := resp["secondary"].(map[string]any)
	if sec["ssid"] != "Backup_4G" {
		t.Fatalf("expected secondary Backup_4G, got %+v", resp)
	}
}

func TestMDNSRespondsForBothHostnames(t *testing.T) {
	for _, host := range []string{"pu2pny.local", "pu2pny-v2.local"} {
		q := make([]byte, 12)
		binary.BigEndian.PutUint16(q[0:2], 0x1234)
		binary.BigEndian.PutUint16(q[4:6], 1)
		q = append(q, encodeDNSName(host)...)
		q = append(q, 0x00, 0x01, 0x00, 0x01) // QTYPE=A, QCLASS=IN

		replies := handleMDNSQuery(q, net.IPv4(192, 168, 1, 50))
		if len(replies) != 1 {
			t.Fatalf("expected 1 mDNS reply for %s, got %d", host, len(replies))
		}
		if !bytes.HasSuffix(replies[0], []byte{192, 168, 1, 50}) {
			t.Fatalf("reply for %s did not end with expected IPv4", host)
		}
	}
}

func TestMQTTLiveAndHistoryEndpoints(t *testing.T) {
	setupTestEnv(t)
	liveMu.Lock()
	liveActive = nil
	liveHistory = nil
	liveMu.Unlock()

	recordMQTTMessage("host/json", []byte(`{"DMR":{"action":"start","source":"rf","source_info":"PU2PNY","destination_info":"724","slot":2,"talker_alias":"Dario"}}`))
	snap := liveSnapshot()
	if snap["active"] == nil {
		t.Fatalf("expected active QSO")
	}
	recordMQTTMessage("host/json", []byte(`{"DMR":{"action":"end","source":"rf","source_info":"PU2PNY","destination_info":"724","slot":2,"ber":0.4,"rssi":-82,"duration":12.5}}`))
	snap = liveSnapshot()
	if snap["active"] != nil {
		t.Fatalf("expected active QSO cleared on end")
	}
	hist := snap["history"].([]LiveEvent)
	if len(hist) != 1 || hist[0].Callsign != "PU2PNY" || hist[0].TalkerAlias != "Dario" {
		t.Fatalf("unexpected history: %+v", hist)
	}
}

func TestCSRFOriginRejectedOnMutatingEndpoints(t *testing.T) {
	setupTestEnv(t)
	mux := buildMux()
	for _, ep := range []string{"/api/system", "/api/update", "/api/network/connect", "/api/identity/apply", "/api/aprs"} {
		req := httptest.NewRequest(http.MethodPost, ep, strings.NewReader(`{}`))
		req.Host = "pu2pny.local"
		req.Header.Set("Origin", "http://evil.example")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("endpoint %s allowed cross-origin POST (code=%d)", ep, rec.Code)
		}
	}
}

func TestWizardAndCaptiveDeduplication(t *testing.T) {
	setupTestEnv(t)
	mux := buildMux()

	// Root redirects to /wizard before setup-complete
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/wizard" {
		t.Fatalf("expected redirect to /wizard, got %d %s", rec.Code, rec.Header().Get("Location"))
	}

	// Captive portal deduplicates per client IP
	captiveMu.Lock()
	captiveLastByClient = map[string]time.Time{}
	captiveMu.Unlock()
	r1 := httptest.NewRequest(http.MethodGet, "/generate_204", nil)
	r1.RemoteAddr = "10.43.0.50:12345"
	w1 := httptest.NewRecorder()
	mux.ServeHTTP(w1, r1)
	if w1.Code != http.StatusFound {
		t.Fatalf("first probe should redirect, got %d", w1.Code)
	}
	w2 := httptest.NewRecorder()
	mux.ServeHTTP(w2, r1)
	if w2.Code != http.StatusNoContent {
		t.Fatalf("second probe from same client should be 204, got %d", w2.Code)
	}
}

func TestRootRedirectsToProtocolsUntilRadioConfigured(t *testing.T) {
	setupTestEnv(t)
	_ = os.WriteFile(filepath.Join(wwwDir, "hotspot.html"), []byte("<html>hotspot</html>"), 0o644)
	setWifi("idle", "", nil)
	mux := buildMux()

	// 1. Before Wi-Fi & setup-complete -> /wizard
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/wizard" {
		t.Fatalf("expected /wizard before Wi-Fi/setup, got %d %s", rec.Code, rec.Header().Get("Location"))
	}

	// 2. After Wi-Fi connected (even without setup-complete), NO protocol yet -> /protocols (NEVER Ao Vivo!)
	setWifi("connected", "ok", map[string]any{"ssid": "PU2PNY_800MB", "ip": "192.168.68.109"})
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec2.Code != http.StatusFound || rec2.Header().Get("Location") != "/protocols" {
		t.Fatalf("expected /protocols after Wi-Fi connected without protocol, got %d %s", rec2.Code, rec2.Header().Get("Location"))
	}

	// 3. After configuring identity + protocol via MHz string -> / serves Ao Vivo (200 OK)
	req := httptest.NewRequest(http.MethodPost, "/api/protocol/profiles", strings.NewReader(
		`{"action":"apply","activate":true,"protocol":"DMR","callsign":"PU2PNY","dmr_id":"7241234","rx":"438.800","use_mode":"hotspot","network_kind":"BrandMeister","server_name":"BM_7242_Brazil","server_address":"7242.master.brandmeister.network","server_port":62031,"server_password":"secret","color_code":1,"dmr_slot":"2"}`))
	req.Host = "pu2pny.local"
	req.Header.Set("Origin", "http://pu2pny.local")
	wSave := httptest.NewRecorder()
	mux.ServeHTTP(wSave, req)
	if wSave.Code != 200 {
		t.Fatalf("protocol save failed: %d %s", wSave.Code, wSave.Body.String())
	}

	rec3 := httptest.NewRecorder()
	mux.ServeHTTP(rec3, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec3.Code != 200 {
		t.Fatalf("expected 200 Ao Vivo once protocol configured, got %d %s", rec3.Code, rec3.Header().Get("Location"))
	}
	setWifi("idle", "", nil)
}

func TestServerCatalogAllProtocolsAndDStarZeroPort(t *testing.T) {
	setupTestEnv(t)
	mux := buildMux()

	// /healthz returns 200 with CORS header
	hw := httptest.NewRecorder()
	mux.ServeHTTP(hw, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if hw.Code != 200 || hw.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("unexpected /healthz response: %d %v", hw.Code, hw.Header())
	}

	// /api/servers returns non-empty catalog for ALL 8 protocols + APRS
	for _, proto := range []string{"DMR", "DSTAR", "YSF", "P25", "NXDN", "POCSAG", "M17", "FM", "APRS"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/servers?protocol="+proto, nil))
		if rec.Code != 200 {
			t.Fatalf("GET /api/servers?protocol=%s returned %d", proto, rec.Code)
		}
		var body struct {
			Servers []ServerEntry `json:"servers"`
			Total   int           `json:"total"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Total == 0 || len(body.Servers) == 0 {
			t.Fatalf("protocol %s returned empty catalog: %s", proto, rec.Body.String())
		}
	}

	// D-Star XLX with port 0 (managed by DStarGateway) must be accepted cleanly
	req := httptest.NewRequest(http.MethodPost, "/api/protocol/profiles", strings.NewReader(
		`{"action":"apply","activate":true,"protocol":"DSTAR","callsign":"PU2PNY","rx":"438.800","use_mode":"hotspot","network_kind":"XLX","server_name":"XLX026","server_address":"82.152.175.30","server_port":0,"module":"D","dstar_local_module":"B"}`))
	req.Host = "pu2pny.local"
	req.Header.Set("Origin", "http://pu2pny.local")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("D-Star XLX port 0 save failed: %d %s", rec.Code, rec.Body.String())
	}
	cfgText := readFile(filepath.Join(mmdvmDir, "dstargateway.cfg"))
	if !strings.Contains(cfgText, "reflector=XLX026 D") || !strings.Contains(cfgText, "band=B") {
		t.Fatalf("dstargateway.cfg missing expected reflector/band:\n%s", cfgText)
	}

	// /api/protocol/status and /api/rf/ber-calibration
	sw := httptest.NewRecorder()
	mux.ServeHTTP(sw, httptest.NewRequest(http.MethodGet, "/api/protocol/status", nil))
	if sw.Code != 200 || !strings.Contains(sw.Body.String(), `"DSTAR"`) {
		t.Fatalf("unexpected /api/protocol/status: %d %s", sw.Code, sw.Body.String())
	}

	bw := httptest.NewRecorder()
	breq := httptest.NewRequest(http.MethodPost, "/api/rf/ber-calibration", strings.NewReader(`{"action":"save","rx_offset_hz":-300}`))
	breq.Host = "pu2pny.local"
	breq.Header.Set("Origin", "http://pu2pny.local")
	mux.ServeHTTP(bw, breq)
	if bw.Code != 200 || !strings.Contains(bw.Body.String(), `-300`) {
		t.Fatalf("unexpected /api/rf/ber-calibration POST: %d %s", bw.Code, bw.Body.String())
	}
}

func TestBusyBoxPingParserAndExpertTerminal(t *testing.T) {
	setupTestEnv(t)
	busyboxOut := `PING 1.1.1.1 (1.1.1.1): 56 data bytes
64 bytes from 1.1.1.1: seq=0 ttl=58 time=5.123 ms
64 bytes from 1.1.1.1: seq=1 ttl=58 time=6.456 ms
--- 1.1.1.1 ping statistics ---
2 packets transmitted, 2 packets received, 0% packet loss
round-trip min/avg/max = 5.123/5.789/6.456 ms`
	avg, loss, jit, ok := parsePingStats(busyboxOut)
	if !ok || loss != 0 || avg < 5.7 || avg > 5.8 || jit < 1.3 {
		t.Fatalf("BusyBox ping parse failed: avg=%v loss=%d jit=%v ok=%v", avg, loss, jit, ok)
	}

	mux := buildMux()
	req := httptest.NewRequest(http.MethodPost, "/api/expert/terminal", strings.NewReader(`{"command":"echo PU2PNY_TERM_OK","cwd":"/tmp"}`))
	req.Host = "pu2pny.local"
	req.Header.Set("Origin", "http://pu2pny.local")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "PU2PNY_TERM_OK") {
		t.Fatalf("expert terminal failed: %d %s", rec.Code, rec.Body.String())
	}
}

func TestR6AllProtocolStabilityAndDualOLED(t *testing.T) {
	tmp := t.TempDir()
	oldMmdvm, oldData := mmdvmDir, dataDir
	mmdvmDir = filepath.Join(tmp, "mmdvm")
	dataDir = filepath.Join(tmp, "data")
	t.Cleanup(func() { mmdvmDir = oldMmdvm; dataDir = oldData })

	// 1. P25 must NOT collide LocalPort=42020 with [Network] Port
	c := defaultConfig()
	c.Callsign, c.DMRID, c.Protocol = "PU2PNY", "7241234", "P25"
	c.ServerName, c.ServerAddress, c.ServerPort = "10200", "p25.reflector.ampr.org", 41000
	if err := writeAllRadioConfigs(c); err != nil {
		t.Fatalf("P25 writeAllRadioConfigs: %v", err)
	}
	p25b, _ := os.ReadFile(filepath.Join(mmdvmDir, "P25Gateway.ini"))
	if !strings.Contains(string(p25b), "LocalPort=42020") || !strings.Contains(string(p25b), "Port=42010") {
		t.Fatalf("P25 port separation missing:\n%s", string(p25b))
	}

	// 2. M17 must enable [M17] and [M17 Network] in MMDVM-Host.ini
	c.Protocol, c.ServerName, c.ServerAddress, c.ServerPort = "M17", "M17-M17", "ref.m17.link", 17000
	if err := writeAllRadioConfigs(c); err != nil {
		t.Fatalf("M17 writeAllRadioConfigs: %v", err)
	}
	mmdvmB, _ := os.ReadFile(filepath.Join(mmdvmDir, "MMDVM-Host.ini"))
	if !strings.Contains(string(mmdvmB), "[M17]\nEnable=1") || !strings.Contains(string(mmdvmB), "[M17 Network]\nEnable=1") {
		t.Fatalf("M17 missing from MMDVM-Host.ini:\n%s", string(mmdvmB))
	}

	// 3. 9-digit DMR ID must NOT double-append ESSID
	c.Protocol, c.DMRID, c.ESSID = "DMR", "724123401", "01"
	c.ServerName, c.ServerAddress, c.ServerPort = "BM_7242_Brazil", "7242.master.brandmeister.network", 62031
	if err := writeAllRadioConfigs(c); err != nil {
		t.Fatalf("DMR writeAllRadioConfigs: %v", err)
	}
	dmrB, _ := os.ReadFile(filepath.Join(mmdvmDir, "DMRGateway.ini"))
	if strings.Contains(string(dmrB), "Id=72412340101") || !strings.Contains(string(dmrB), "Id=724123401\n") {
		t.Fatalf("9-digit DMR ID double-appended ESSID:\n%s", string(dmrB))
	}

	// 4. Dual Nextion + OLED I2C via MQTT
	d := defaultDisplayConfig()
	d.Type, d.Connection, d.Port, d.Layout, d.DualOLED = "nextion", "modem", "modem", 3, true
	if err := writeDisplayConfigs(d); err != nil {
		t.Fatalf("writeDisplayConfigs dual OLED: %v", err)
	}
	if _, err := os.Stat(filepath.Join(mmdvmDir, "enable.display")); err != nil {
		t.Fatalf("missing enable.display for Nextion")
	}
	if _, err := os.Stat(filepath.Join(mmdvmDir, "enable.display-oled")); err != nil {
		t.Fatalf("missing enable.display-oled for simultaneous OLED")
	}
	oledIni, _ := os.ReadFile(filepath.Join(mmdvmDir, "MMDVM-Display-OLED.ini"))
	if !strings.Contains(string(oledIni), "Display=OLED") || !strings.Contains(string(oledIni), "Name=display-oled") {
		t.Fatalf("invalid MMDVM-Display-OLED.ini:\n%s", string(oledIni))
	}
}

func TestR7MQTTParserXLXAndAutoBER(t *testing.T) {
	tmp := t.TempDir()
	oldMmdvm, oldData := mmdvmDir, dataDir
	mmdvmDir = filepath.Join(tmp, "mmdvm")
	dataDir = filepath.Join(tmp, "data")
	t.Cleanup(func() {
		mmdvmDir = oldMmdvm
		dataDir = oldData
		autoBERMu.Lock()
		autoBERCache = nil
		autoBERMu.Unlock()
	})

	// 1. formatAnyID must never produce scientific notation
	if got := formatAnyID(float64(7241465)); got != "7241465" {
		t.Fatalf("formatAnyID(7241465) = %q, want 7241465", got)
	}

	// 2. DMRGateway XLX026 must enable [XLX Network] + [General] Id + [Voice] Enabled=0
	c := defaultConfig()
	c.Callsign, c.DMRID, c.Protocol = "PU2PNY", "7241465", "DMR"
	c.NetworkKind, c.ServerName, c.Module = "XLX", "XLX026", "D"
	if err := writeAllRadioConfigs(c); err != nil {
		t.Fatalf("XLX writeAllRadioConfigs: %v", err)
	}
	dmrB, _ := os.ReadFile(filepath.Join(mmdvmDir, "DMRGateway.ini"))
	dmrS := string(dmrB)
	for _, want := range []string{"Id=7241465", "RptPort=62032", "LocalPort=62031", "[Voice]\nEnabled=1", "[XLX Network]\nEnabled=1", "Startup=026", "Module=D", "[DMR Network 1]\nEnabled=0"} {
		if !strings.Contains(dmrS, want) {
			t.Fatalf("DMRGateway.ini missing %q:\n%s", want, dmrS)
		}
	}

	// 3. Upstream g4klx/MMDVMHost DMR JSON must parse real Callsign, RF direction, TG 9, integer DMR ID, and nested RSSI object
	liveMu.Lock()
	liveActive = nil
	liveHistory = nil
	liveMu.Unlock()
	recordMQTTMessage("host/json", []byte(`{"DMR":{"timestamp":"2026-12-26T14:00:00Z","source":"rf","action":"start","slot":2,"src_id":7241465,"dst_id":9,"group":"yes","src_info":"PU2PNY"}}`))
	recordMQTTMessage("host/json", []byte(`{"DMR":{"timestamp":"2026-12-26T14:00:05Z","action":"end","slot":2,"duration":4.8,"ber":1.9,"rssi":{"min":-80,"max":-72,"ave":-75}}}`))
	liveMu.Lock()
	if len(liveHistory) != 1 {
		liveMu.Unlock()
		t.Fatalf("expected 1 history item, got %d", len(liveHistory))
	}
	ev := liveHistory[0]
	liveMu.Unlock()
	if ev.Callsign != "PU2PNY" || ev.Direction != "RF" || ev.Target != "TG 9" || ev.DMRID != "7241465" || ev.RSSI != -75 {
		t.Fatalf("bad parsed LiveEvent: %+v", ev)
	}

	// 4. Auto-BER detects 3 high-BER RF samples and recommends an offset WITHOUT altering RXOffset or restarting the radio
	autoBERMu.Lock()
	autoBERCache = nil
	autoBERMu.Unlock()
	_ = saveConfig(c)
	recordRFBERSample("PU2PNY", 2.1)
	recordRFBERSample("PU2PNY", 1.8)
	recordRFBERSample("PU2PNY", 2.4)
	updated := loadConfig()
	if updated.RXOffset != 0 {
		t.Fatalf("Auto-BER must NOT change RXOffset automatically, got %d", updated.RXOffset)
	}
	snap := autoBERSnapshot()
	if snap["status"] != "tuning" || snap["suggested_offset"] == 0 {
		t.Fatalf("expected Auto-BER to suggest non-zero offset in tuning status, got %v", snap)
	}
}

func TestR8NextionDisplayAndOTACache(t *testing.T) {
	// 1. Default display config must stay "none" (never coerced to "oled")
	d := defaultDisplayConfig()
	normalizeDisplayConfig(&d)
	if d.Type != "none" || d.ScreenType != "none" {
		t.Fatalf("expected default display type/screen_type 'none', got %q / %q", d.Type, d.ScreenType)
	}

	// 2. buildCPUInfoJSON must emit frequency in kHz (>=100000) and load in 0..1 fraction
	cpuPct.set(25.0)
	var cpuPayload struct {
		CPU struct {
			Frequency float64 `json:"frequency"`
			Load      float64 `json:"load"`
		} `json:"CPU"`
	}
	if err := json.Unmarshal(buildCPUInfoJSON(), &cpuPayload); err != nil {
		t.Fatalf("invalid CPU JSON: %v", err)
	}
	if cpuPayload.CPU.Frequency < 100000 {
		t.Fatalf("expected CPU frequency in kHz for Nextion.cpp (/1000.0F), got %v", cpuPayload.CPU.Frequency)
	}
	if cpuPayload.CPU.Load < 0.2 || cpuPayload.CPU.Load > 0.3 {
		t.Fatalf("expected CPU load fraction ~0.25 for Nextion.cpp (*100.0F), got %v", cpuPayload.CPU.Load)
	}

	// 3. OTA backupAndApply must prune stale /www/assets/* and restoreBackupAt must restore them
	tmpRoot := t.TempDir()
	origBackup := otaBackupDir
	origVer := otaVersionFile
	otaBackupDir = filepath.Join(tmpRoot, "backups")
	otaVersionFile = "/etc/pu2pny/version"
	t.Cleanup(func() { otaBackupDir = origBackup; otaVersionFile = origVer })

	oldAsset := filepath.Join(tmpRoot, "www", "assets", "app-OLD123.js")
	if err := os.MkdirAll(filepath.Dir(oldAsset), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldAsset, []byte("old-js"), 0o644); err != nil {
		t.Fatal(err)
	}
	files := []otaFile{
		{target: "/www/index.html", data: []byte("<html>new</html>"), mode: 0o644},
		{target: "/www/assets/app-NEW456.js", data: []byte("new-js"), mode: 0o644},
	}
	bdir, err := backupAndApply(files, "v2-universal-r8test", tmpRoot)
	if err != nil {
		t.Fatalf("backupAndApply failed: %v", err)
	}
	if _, err := os.Stat(oldAsset); !os.IsNotExist(err) {
		t.Fatalf("expected stale asset %s to be pruned after OTA", oldAsset)
	}
	if err := restoreBackupAt(filepath.Base(bdir), tmpRoot); err != nil {
		t.Fatalf("restoreBackupAt failed: %v", err)
	}
	if got, err := os.ReadFile(oldAsset); err != nil || string(got) != "old-js" {
		t.Fatalf("expected rollback to restore %s, got %q err=%v", oldAsset, string(got), err)
	}

	// 4. HTML routes (/, /index.html, /expert) must send Cache-Control: no-store
	tmpWww := t.TempDir()
	_ = os.WriteFile(filepath.Join(tmpWww, "index.html"), []byte("<!doctype html>"), 0o644)
	origWww := wwwDir
	origData := setupDataDir
	wwwDir = tmpWww
	setupDataDir = t.TempDir()
	t.Cleanup(func() { resetOperatorLookups(); wwwDir = origWww; setupDataDir = origData })
	_ = writeSetupState("setup-complete", []byte("complete\n"))
	_ = saveConfig(Config{Callsign: "PU2PNY", Protocol: "DMR", RXHz: 439125000})

	h := rootOrStaticHandler()
	for _, route := range []string{"/index.html", "/expert"} {
		req := httptest.NewRequest(http.MethodGet, route, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		cc := rec.Header().Get("Cache-Control")
		if !strings.Contains(cc, "no-store") {
			t.Fatalf("expected Cache-Control no-store on %s, got %q", route, cc)
		}
	}
}

func TestR9YSFJsonVoicesRFPoweroffAndNextionL3(t *testing.T) {
	setupTestEnv(t)

	// 1. YSFGateway.ini must point to YSFHosts.json (valid JSON array of reflectors) and [MQTT] Address=127.0.0.1
	c := defaultConfig()
	c.Callsign = "PU2PNY"
	c.DMRID = "7241465"
	c.Protocol = "YSF"
	c.NetworkKind = "YSF"
	c.ServerName = "BR-XLX026"
	c.ServerAddress = "82.152.175.30"
	c.ServerPort = 42000
	c.RXHz = 439925000
	c.TXHz = 439925000
	if err := writeAllRadioConfigs(c); err != nil {
		t.Fatalf("writeAllRadioConfigs YSF failed: %v", err)
	}
	ysfINI := readFile(filepath.Join(mmdvmDir, "YSFGateway.ini"))
	for _, want := range []string{"Hosts=", "YSFHosts.json", "Address=127.0.0.1", "Startup=BR-XLX026", "Reconnect=1"} {
		if !strings.Contains(ysfINI, want) {
			t.Fatalf("YSFGateway.ini missing %q:\n%s", want, ysfINI)
		}
	}
	var ysfJSON struct {
		Reflectors []ysfJSONReflector `json:"reflectors"`
	}
	if err := json.Unmarshal([]byte(readFile(filepath.Join(hostsDataDir(), "YSFHosts.json"))), &ysfJSON); err != nil {
		t.Fatalf("invalid YSFHosts.json: %v", err)
	}
	foundXLX := false
	for _, r := range ysfJSON.Reflectors {
		if r.Country == "BR" && r.Name == "XLX026" && r.Port == 42000 && r.IPv4 != nil && *r.IPv4 == "82.152.175.30" {
			foundXLX = true
		}
	}
	if !foundXLX {
		t.Fatalf("YSFHosts.json missing BR-XLX026 entry: %+v", ysfJSON.Reflectors)
	}

	// 2. DMRGateway.ini must enable [Voice] Enabled=1 with /etc/pu2pny/audio/dmr
	c.Protocol = "DMR"
	c.NetworkKind = "XLX"
	c.ServerName = "XLX026"
	if err := writeAllRadioConfigs(c); err != nil {
		t.Fatalf("writeAllRadioConfigs DMR failed: %v", err)
	}
	dmrINI := readFile(filepath.Join(mmdvmDir, "DMRGateway.ini"))
	if !strings.Contains(dmrINI, "Enabled=1\nLanguage=pt_PT\nDirectory=/etc/pu2pny/audio/dmr") {
		t.Fatalf("DMRGateway.ini missing Portuguese [Voice] config:\n%s", dmrINI)
	}

	// 3. Nextion ON7LDS L3 (PD0DIB) on modem uses NextionDriver TransparentData (Port=modem, SendFrameType=1)
	d := defaultDisplayConfig()
	d.Type = "nextion"
	d.Connection = "modem"
	d.Port = "modem"
	d.Layout = 3
	if err := saveDisplayConfig(d); err != nil {
		t.Fatalf("saveDisplayConfig L3 modem failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(mmdvmDir, "enable.nextiondriver")); err != nil {
		t.Fatalf("expected enable.nextiondriver for ON7LDS L3 modem")
	}
	nxINI := readFile(filepath.Join(mmdvmDir, "NextionDriver.ini"))
	for _, want := range []string{"[Transparent Data]", "Enable=1", "SendFrameType=1", "Port=modem", "ScreenLayout=3"} {
		if !strings.Contains(nxINI, want) {
			t.Fatalf("NextionDriver.ini missing %q:\n%s", want, nxINI)
		}
	}
	hostINI := renderMMDVMHostINI(c)
	if !strings.Contains(hostINI, "[Transparent Data]\nEnable=1\nRemoteAddress=127.0.0.1\nRemotePort=40094\nLocalPort=40095\nSendFrameType=1") {
		t.Fatalf("MMDVM-Host.ini missing enabled Transparent Data for Nextion L3:\n%s", hostINI)
	}

	// 4. D-Star and YSF upstream MQTT JSON must parse real src_callsign, dst_callsign, reflector, dg-id
	liveMu.Lock()
	liveActive = nil
	liveHistory = nil
	liveMu.Unlock()
	recordMQTTMessage("host/json", []byte(`{"YSF":{"source":"rf","action":"start","src_callsign":"PU2PNY","dg-id":0,"reflector":"BR-XLX026"}}`))
	liveMu.Lock()
	if liveActive == nil || liveActive.Callsign != "PU2PNY" || liveActive.Mode != "YSF" || liveActive.Target != "BR-XLX026" {
		liveMu.Unlock()
		t.Fatalf("bad YSF liveActive: %+v", liveActive)
	}
	liveMu.Unlock()
	recordMQTTMessage("host/json", []byte(`{"D-Star":{"source":"network","action":"start","src_callsign":"PU2PLR","src_ext":"ID51","dst_callsign":"CQCQCQ","reflector":"XLX026 D"}}`))
	liveMu.Lock()
	if liveActive == nil || liveActive.Callsign != "PU2PLR" || liveActive.Mode != "DSTAR" || !strings.Contains(liveActive.Target, "XLX026 D") {
		liveMu.Unlock()
		t.Fatalf("bad D-Star liveActive: %+v", liveActive)
	}
	liveMu.Unlock()

	// 5. RF poweroff must ONLY authorize owner RF transmissions, NEVER network or strangers
	if !isAuthorizedRFPoweroff(c, "RF", "PU2PNY", "7241465", "TG 9999999", "9999999", "") {
		t.Fatalf("expected owner RF DMR 9999999 to authorize poweroff")
	}
	if !isAuthorizedRFPoweroff(c, "RF", "PU2PNY", "", "POWEROFF", "POWEROFF", "") {
		t.Fatalf("expected owner RF D-Star POWEROFF to authorize poweroff")
	}
	if isAuthorizedRFPoweroff(c, "Network", "PU2PNY", "7241465", "POWEROFF", "POWEROFF", "") {
		t.Fatalf("Network transmission must NEVER authorize RF poweroff")
	}
	if isAuthorizedRFPoweroff(c, "RF", "PY9ZZZ", "7249999", "POWEROFF", "POWEROFF", "99") {
		t.Fatalf("Stranger RF transmission must NEVER authorize RF poweroff")
	}
	if w := hourWords("en_GB", 15); len(w) != 4 || w[1] != "three" || w[3] != "PM" {
		t.Fatalf("unexpected hourWords(15): %v", w)
	}
}

func TestR10PublicQRZYSFBufferGatewayAndNetQuality(t *testing.T) {
	resetOperatorLookups()
	tmp := t.TempDir()
	oldData, oldSetup, oldMMDVM, oldPhoto := dataDir, setupDataDir, mmdvmDir, photoCacheDir
	dataDir, setupDataDir, mmdvmDir, photoCacheDir = tmp, tmp, filepath.Join(tmp, "mmdvm"), filepath.Join(tmp, "photos")
	defer func() {
		resetOperatorLookups()
		dataDir, setupDataDir, mmdvmDir, photoCacheDir = oldData, oldSetup, oldMMDVM, oldPhoto
	}()

	// 1. Public QRZ photo URL extraction (XLX-Modern-Dashboard pattern — no login!)
	htmlSample := `<meta property="og:image" content="https://cdn-bio.qrz.com/y/pu2pny/foto.jpg?v=123">`
	if got := extractQRZPublicImageURL(htmlSample); got != "https://cdn-bio.qrz.com/y/pu2pny/foto.jpg?v=123" {
		t.Fatalf("expected cdn-bio.qrz.com photo URL, got %q", got)
	}
	if bad := extractQRZPublicImageURL(`<meta property="og:image" content="https://evil.example.com/a.jpg">`); bad != "" {
		t.Fatalf("expected non-QRZ host to be rejected, got %q", bad)
	}
	// /api/expert/qrz must report public 7-day cache mode (no login)
	req := httptest.NewRequest(http.MethodGet, "http://pu2pny.local/api/expert/qrz", nil)
	rec := httptest.NewRecorder()
	buildMux().ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"public_qrz_7d"`) {
		t.Fatalf("expected public_qrz_7d mode, got %d %s", rec.Code, rec.Body.String())
	}

	// 2. YSF XLX026 must enable WiresXCommandPassthrough=1, Suffix=ND, Revert=1, InactivityTimeout=10
	c := defaultConfig()
	c.Callsign = "PU2PNY"
	c.DMRID = "7241465"
	c.Protocol = "YSF"
	c.ServerName = "BR-XLX026"
	c.ServerAddress = "82.152.175.30"
	c.ServerPort = 42000
	c.RXHz = 439925000
	c.TXHz = 439925000
	c.DMRJitter = 480
	if err := saveConfig(c); err != nil {
		t.Fatalf("saveConfig: %v", err)
	}
	ysfINI := readFile(filepath.Join(mmdvmDir, "YSFGateway.ini"))
	for _, want := range []string{"Suffix=ND", "WiresXCommandPassthrough=1", "Startup=BR-XLX026", "InactivityTimeout=10", "Revert=1"} {
		if !strings.Contains(ysfINI, want) {
			t.Fatalf("YSFGateway.ini missing %q:\n%s", want, ysfINI)
		}
	}
	// Configurable DMRJitter anti-drop buffer rendered in MMDVM-Host.ini
	hostINI := readFile(filepath.Join(mmdvmDir, "MMDVM-Host.ini"))
	if !strings.Contains(hostINI, "Jitter=480") {
		t.Fatalf("MMDVM-Host.ini missing Jitter=480")
	}

	// 3. Nextion default layout must be ON7LDS L3 (3) so CPU temp & DMR names work out of the box
	if d := defaultDisplayConfig(); d.Layout != 3 || !d.UseNextionDrv {
		t.Fatalf("expected default Nextion Layout=3 + UseNextionDrv=true, got %+v", d)
	}

	// 4. MQTT live event must populate Gateway, Suffix, and XLX Module from DG-ID 12 -> C (DG-12)
	liveMu.Lock()
	liveActive = nil
	liveHistory = nil
	liveMu.Unlock()
	recordMQTTMessage("host/json", []byte(`{"YSF":{"source":"rf","action":"start","src_callsign":"PU2PNY","dg-id":12,"ber":0.8}}`))
	liveMu.Lock()
	if liveActive == nil || liveActive.Module != "C (DG-12)" || liveActive.Gateway != "PU2PNY B" || liveActive.Suffix != "YSF" {
		liveMu.Unlock()
		t.Fatalf("unexpected YSF LiveEvent enrichment: %+v", liveActive)
	}
	liveMu.Unlock()
	// Remote repeater/gateway distinct from operator callsign
	recordMQTTMessage("host/json", []byte(`{"D-Star":{"source":"network","action":"start","src_callsign":"PY2KCT","src_ext":"AMBE","rpt1":"PY2KCT B","dst_callsign":"CQCQCQ","reflector":"XLX026 C"}}`))
	liveMu.Lock()
	if liveActive == nil || liveActive.Gateway != "PY2KCT B" || liveActive.Suffix != "AMBE" {
		liveMu.Unlock()
		t.Fatalf("unexpected D-Star gateway/suffix: %+v", liveActive)
	}
	liveMu.Unlock()

	// 5. Net quality ring buffer returns bounded history and latest metrics
	recordNetQualitySample(22.4, 0, 1.2, true, "best", "Excelente")
	nq := netQualitySnapshot()
	if nq["health"] != "best" || nq["quality_label"] != "Excelente" {
		t.Fatalf("unexpected netQualitySnapshot: %+v", nq)
	}
}

func TestR11ModemDetectDMRPerSlotQRZPhotoAndAtomicSync(t *testing.T) {
	resetOperatorLookups()
	tmp := t.TempDir()
	origData, origMmdvm, origCache, origXLX, origFW := setupDataDir, mmdvmDir, photoCacheDir, xlxQRZBaseURL, modemFWCacheFile
	defer func() {
		resetOperatorLookups()
		setupDataDir, mmdvmDir, photoCacheDir, xlxQRZBaseURL, modemFWCacheFile = origData, origMmdvm, origCache, origXLX, origFW
		hwMu.Lock()
		hwCache = nil
		hwMu.Unlock()
	}()
	setupDataDir = tmp
	mmdvmDir = filepath.Join(tmp, "mmdvm")
	photoCacheDir = filepath.Join(tmp, "qrz-photos")
	modemFWCacheFile = filepath.Join(tmp, "modem-fw.txt")

	// 1. Modem firmware classification (Dual vs Simplex)
	_, vDual, dcDual, _ := classifyModemFirmware("I: 1970-01-01 00:00:09.547 MMDVM protocol version: 1, description: MMDVM_HS_Dual_Hat-v1.5.2 20201108 14.7456MHz dual ADF7021 FW by CA6JAU GitID #89daa20")
	if vDual != "duplex" || !dcDual {
		t.Fatalf("expected dual hat duplex=true, got variant=%q duplex=%v", vDual, dcDual)
	}
	_, vSimp, dcSimp, _ := classifyModemFirmware("MMDVM_HS_Hat-v1.4.17 20190529 14.7456MHz ADF7021 FW")
	if vSimp != "simplex" || dcSimp {
		t.Fatalf("expected simplex hat duplex=false, got variant=%q duplex=%v", vSimp, dcSimp)
	}

	// 2. Simplex hardware guard forces Duplex=0 + Slot1=0/Slot2=1 even if profile requested repeater + TS1
	hwMu.Lock()
	hwCache = map[string]any{"mmdvm": map[string]any{"variant": "simplex", "duplex_capable": false, "board_label": "MMDVM Simplex"}}
	hwMu.Unlock()
	cSimp := Config{
		Callsign: "PU2PNY", DMRID: "7241465", Protocol: "DMR",
		NetworkKind: "BrandMeister", ServerName: "BM_7242_Brazil",
		ServerAddress: "7242.master.brandmeister.network", ServerPort: 62031, ServerPassword: "secret",
		UseMode: "repeater", RXHz: 434000000, TXHz: 439000000, ColorCode: 1, DMRSlot: "1",
		DMRSlot1TGs: "724, 7242", Public: true,
	}
	hostSimp := renderMMDVMHostINI(cSimp)
	for _, want := range []string{"Duplex=0", "Slot1=0", "Slot2=1", "Slot2TGWhiteList=724,7242"} {
		if !strings.Contains(hostSimp, want) {
			t.Fatalf("simplex host INI missing %q:\n%s", want, hostSimp)
		}
	}
	if err := writeAllRadioConfigs(cSimp); err != nil {
		t.Fatalf("writeAllRadioConfigs simplex failed: %v", err)
	}
	gwSimp := readFile(filepath.Join(mmdvmDir, "DMRGateway.ini"))
	for _, want := range []string{"Address=127.0.0.1", "[Dynamic TG Control]", "TGRewrite0=2,1,1,1,9999998", "SrcRewrite0=1,1,2,1,9999998"} {
		if !strings.Contains(gwSimp, want) {
			t.Fatalf("simplex DMRGateway.ini missing %q:\n%s", want, gwSimp)
		}
	}

	// 3. Dual Hat with independent BrandMeister (TS2) + FreeDMR (TS1) and per-slot TGs
	hwMu.Lock()
	hwCache = map[string]any{"mmdvm": map[string]any{"variant": "duplex", "duplex_capable": true, "board_label": "MMDVM Dual (Simplex / Duplex 2 Slots)"}}
	hwMu.Unlock()
	cDual := Config{
		Callsign: "PU2PNY", DMRID: "7241465", Protocol: "DMR",
		NetworkKind: "BrandMeister", ServerName: "BM_7242_Brazil",
		ServerAddress: "7242.master.brandmeister.network", ServerPort: 62031, ServerPassword: "bmpw",
		UseMode: "repeater", RXHz: 434000000, TXHz: 439000000, ColorCode: 1, DMRSlot: "both",
		DMRSlot1TGs: "724,91", DMRSlot2TGs: "724942",
		DMRNet2Enabled: true, DMRNet2Kind: "FreeDMR", DMRNet2Name: "FreeDMR_Brasil",
		DMRNet2Address: "br.freedmr.uk", DMRNet2Port: 62031, DMRNet2Pass: "fdpw",
		Public: true,
	}
	hostDual := renderMMDVMHostINI(cDual)
	for _, want := range []string{"Duplex=1", "Slot1=1", "Slot2=1", "Slot1TGWhiteList=724,91", "Slot2TGWhiteList=724942"} {
		if !strings.Contains(hostDual, want) {
			t.Fatalf("dual host INI missing %q:\n%s", want, hostDual)
		}
	}
	if err := writeAllRadioConfigs(cDual); err != nil {
		t.Fatalf("writeAllRadioConfigs dual failed: %v", err)
	}
	gwDual := readFile(filepath.Join(mmdvmDir, "DMRGateway.ini"))
	for _, want := range []string{
		"[DMR Network 1]", "Id=724146502", "Local=62033", "PassAllTG=2",
		"[DMR Network 2]", "Name=FreeDMR_Brasil", "Id=724146501", "Local=62034", "Options=TS1_1=724;TS1_2=91;", "PassAllTG=1",
	} {
		if !strings.Contains(gwDual, want) {
			t.Fatalf("dual DMRGateway.ini missing %q:\n%s", want, gwDual)
		}
	}
	// Never emit RPTO Options= on BrandMeister network 1
	bmBlock := strings.Split(gwDual, "[DMR Network 2]")[0]
	if strings.Contains(bmBlock, "Options=") {
		t.Fatalf("BrandMeister section must not contain Options=:\n%s", bmBlock)
	}

	// 4. XLX026-compatible /api/qrz-photo JSON & image=1 handler (mocked upstream)
	pngBytes := append([]byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}, make([]byte, 80)...)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("image") == "1" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"callsign":"PU2PNY","photo":true,"url":"/api/qrz-photo.php?callsign=PU2PNY&image=1&v=1","cache":"hit"}`))
	}))
	defer srv.Close()
	xlxQRZBaseURL = srv.URL

	rec := httptest.NewRecorder()
	qrzPhotoAPIHandler(rec, httptest.NewRequest(http.MethodGet, "/api/qrz-photo?callsign=PU2PNY", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"photo":true`) || !strings.Contains(rec.Body.String(), "/api/qrz-photo?callsign=PU2PNY") {
		t.Fatalf("unexpected /api/qrz-photo JSON response: %d %s", rec.Code, rec.Body.String())
	}
	recImg := httptest.NewRecorder()
	qrzPhotoAPIHandler(recImg, httptest.NewRequest(http.MethodGet, "/api/qrz-photo?callsign=PU2PNY&image=1", nil))
	if recImg.Code != 200 || !strings.Contains(recImg.Header().Get("Cache-Control"), "max-age=604800") || len(recImg.Body.Bytes()) != len(pngBytes) {
		t.Fatalf("unexpected /api/qrz-photo image response: code=%d cc=%q len=%d", recImg.Code, recImg.Header().Get("Cache-Control"), len(recImg.Body.Bytes()))
	}

	// 5. writeFileAtomicSync persists data cleanly without leaving .tmp
	target := filepath.Join(tmp, "atomic.json")
	if err := writeFileAtomicSync(target, []byte(`{"ok":true}`), 0o600); err != nil {
		t.Fatalf("writeFileAtomicSync failed: %v", err)
	}
	if _, err := os.Stat(target + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("stale .tmp file left behind after writeFileAtomicSync")
	}
	if got := strings.TrimSpace(readFile(target)); got != `{"ok":true}` {
		t.Fatalf("unexpected atomic content: %q", got)
	}

	// 6. renderWPAConf omits BSSID pin so mesh/dual-band routers reconnect after power cut
	wpa := renderWPAConf(WifiProfile{SSID: "PU2PNY_800MB", Password: "pw", BSSID: "AA:BB:CC:DD:EE:FF"}, "BR")
	if strings.Contains(wpa, "bssid=") {
		t.Fatalf("renderWPAConf must not pin bssid:\n%s", wpa)
	}
}





