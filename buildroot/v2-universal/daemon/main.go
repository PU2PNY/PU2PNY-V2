// pu2pnyd — PU2PNY-V2 Universal Buildroot daemon (32-bit ARMv6hf userland for 32/64-bit RPi kernels).
// Zero external dependencies, low RAM/CPU footprint, single source of truth for network,
// MMDVM-Host + gateways, displays, MQTT live traffic, APRS, Direct, and safe OTA with rollback.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

const appVersion = "local"

var (
	wwwDir   = envOr("PU2PNY_WWW", "/www")
	apIface  = envOr("PU2PNY_AP_IFACE", "wlan0")
	dataDir  = envOr("PU2PNY_DATA_DIR", "/var/lib/pu2pny")
	mmdvmDir = envOr("PU2PNY_MMDVM_DIR", "/etc/mmdvmhost")
	cpuPct   atomicFloat
)

type atomicFloat struct {
	mu sync.Mutex
	v  float64
}

func (a *atomicFloat) set(v float64) { a.mu.Lock(); a.v = v; a.mu.Unlock() }
func (a *atomicFloat) get() float64  { a.mu.Lock(); defer a.mu.Unlock(); return a.v }

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func readFile(p string) string { b, _ := os.ReadFile(p); return string(b) }

func run(timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	return string(out), err
}

func runOut(cmdline string) string { out, _ := run(3*time.Second, "sh", "-c", cmdline); return out }

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func requireOrigin(w http.ResponseWriter, r *http.Request) bool {
	if !sameSetupOrigin(r) {
		writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "origem da requisição rejeitada"})
		return false
	}
	return true
}

// ---- telemetry -------------------------------------------------------------

func cpuTimes() (idle, total uint64) {
	for _, line := range strings.Split(readFile("/proc/stat"), "\n") {
		if strings.HasPrefix(line, "cpu ") {
			f := strings.Fields(line)[1:]
			for i, s := range f {
				n, _ := strconv.ParseUint(s, 10, 10)
				_ = n
				u, _ := strconv.ParseUint(s, 10, 64)
				total += u
				if i == 3 || i == 4 {
					idle += u
				}
			}
			return
		}
	}
	return
}

func sampleCPU() {
	pi, pt := cpuTimes()
	for {
		time.Sleep(2 * time.Second)
		i, t := cpuTimes()
		di, dt := float64(i-pi), float64(t-pt)
		pi, pt = i, t
		if dt > 0 {
			cpuPct.set(roundTo((1.0-di/dt)*100, 1))
		}
	}
}

func roundTo(v float64, dp int) float64 {
	p := 1.0
	for i := 0; i < dp; i++ {
		p *= 10
	}
	if v < 0 {
		return float64(int(v*p-0.5)) / p
	}
	return float64(int(v*p+0.5)) / p
}

func temperatureC() float64 {
	raw := strings.TrimSpace(readFile("/sys/class/thermal/thermal_zone0/temp"))
	if raw == "" {
		return -1
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return -1
	}
	return roundTo(float64(n)/1000.0, 1)
}

func memoryMB() (usedMB, totalMB int) {
	var total, avail int
	for _, line := range strings.Split(readFile("/proc/meminfo"), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		kb, _ := strconv.Atoi(f[1])
		switch f[0] {
		case "MemTotal:":
			total = kb
		case "MemAvailable:":
			avail = kb
		}
	}
	return (total - avail) / 1024, total / 1024
}

func parseRSSIdBm(line string) (int, bool) {
	// Handles "signal: -55 dBm" -> -55 (numeric so UI never prints "-55 dBm dBm")
	s := strings.TrimSpace(strings.TrimPrefix(line, "signal:"))
	f := strings.Fields(s)
	if len(f) == 0 {
		return 0, false
	}
	v, err := strconv.ParseFloat(f[0], 64)
	if err != nil {
		return 0, false
	}
	return int(roundTo(v, 0)), true
}

func rssiToPercent(dbm int) int {
	if dbm <= -95 {
		return 5
	}
	if dbm >= -45 {
		return 100
	}
	return (dbm + 95) * 100 / 50
}

func wifiLinkMetrics() (ssid string, rssi int, hasRSSI bool, connected bool) {
	link, err := run(2*time.Second, "iw", "dev", apIface, "link")
	if err != nil || !strings.Contains(link, "Connected to") {
		return "", 0, false, false
	}
	connected = true
	for _, l := range strings.Split(link, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "SSID:") {
			ssid = strings.TrimSpace(strings.TrimPrefix(l, "SSID:"))
		}
		if strings.HasPrefix(l, "signal:") {
			if v, ok := parseRSSIdBm(l); ok {
				rssi, hasRSSI = v, true
			}
		}
	}
	return ssid, rssi, hasRSSI, connected
}

func telemetry() map[string]any {
	uMB, tMB := memoryMB()
	memPct := 0.0
	if tMB > 0 {
		memPct = roundTo(float64(uMB)/float64(tMB)*100.0, 1)
	}
	wifi := map[string]any{}
	if ssid, rssi, hasRSSI, ok := wifiLinkMetrics(); ok {
		wifi["ssid"] = ssid
		if hasRSSI {
			wifi["rssi_dbm"] = rssi
			wifi["signal_percent"] = rssiToPercent(rssi)
		}
	}
	return map[string]any{
		"cpu_percent":     cpuPct.get(),
		"temperature":     temperatureC(),
		"memory_used_mb":  uMB,
		"memory_total_mb": tMB,
		"memory_percent":  memPct,
		"kernel":          strings.TrimSpace(readFile("/proc/sys/kernel/osrelease")),
		"arch":            strings.TrimSpace(runOut("uname -m")),
		"network":         map[string]any{"wifi": wifi, "ethernet": ethernet()},
	}
}

func hostname() string { return strings.TrimSpace(readFile("/proc/sys/kernel/hostname")) }

func uptimeSec() int {
	f := strings.Fields(readFile("/proc/uptime"))
	if len(f) == 0 {
		return 0
	}
	s, _ := strconv.ParseFloat(f[0], 64)
	return int(s)
}

// ---- clock sync ------------------------------------------------------------

func syncClock() {
	for {
		if time.Now().Year() >= 2025 {
			return
		}
		if defaultIface() != "" {
			_, _ = run(20*time.Second, "ntpd", "-nq",
				"-p", "216.239.35.0", "-p", "216.239.35.4", "-p", "162.159.200.1")
		}
		time.Sleep(15 * time.Second)
	}
}

// ---- handlers --------------------------------------------------------------

func dashboardHandler(w http.ResponseWriter, r *http.Request) {
	cfg := configAsMap()
	disp := loadDisplayConfig()
	liveSnap := liveSnapshot()
	conn := connectivityV3()
	online, _ := conn["internet"].(bool)
	link := linkSnapshot(loadConfig(), online)
	writeJSON(w, 200, map[string]any{
		"version":              currentVersion(),
		"device_id":            deviceID(),
		"hosts_sync":           hostsSyncStatus(),
		"run_id":               runID,
		"restarting":           pendingRestart(),
		"telemetry":            telemetry(),
		"connectivity":         conn,
		"hardware":             hardware(),
		"board":                boardName(raspberryModel()),
		"config":               cfg,
		"link":                 link,
		"direct":               directSummary(),
		"uptime_sec":           uptimeSec(),
		"wifi_configured":      wifiConfigured(),
		"network_runtime":      map[string]any{"server_name": cfg["server_name"], "protocol": cfg["protocol"], "linked": link["state"] == linkConnected, "linked_to": link["server"]},
		"display_runtime":      displayRuntimeMap(disp),
		"active":               liveSnap["active"],
		"mmdvm_baud":           modemBaud,
		"radio_active":         procAlive("MMDVM-Host"),
		"dmrgateway_active":    procAlive("DMRGateway"),
		"ysfgateway_active":    procAlive("YSFGateway") || procAlive("DGIdGateway"),
		"dstargateway_active":  procAlive("dstargateway"),
		"p25gateway_active":    procAlive("P25Gateway"),
		"nxdngateway_active":   procAlive("NXDNGateway"),
		"dapnetgateway_active": procAlive("DAPNETGateway"),
		"m17gateway_active":    procAlive("M17Gateway"),
		"fmgateway_active":     procAlive("FMGateway"),
		"aprsgateway_active":   procAlive("APRSGateway"),
		"display_core_active":  procAlive("MMDVM-Display") || procAlive("NextionDriver-pu2pny"),
		"mqtt_active":          procAlive("mosquitto"),
		"mdns_active":          mdnsRunning.Load(),
		"ber_auto":             autoBERSnapshot(),
		"net_quality":          netQualitySnapshot(),
		"hosts_last_sync":      hostsLastSync(),
		"audio_enabled":        true,
		"hourly_time_enabled":  true,
		"updated":              time.Now().UTC().Format(time.RFC3339),
	})
}

func statusHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{
		"version":  currentVersion(),
		"hostname": hostname(),
		"stage":    "pu2pny-v2",
		"arch":     strings.TrimSpace(runOut("uname -m")),
	})
}

func systemHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		tz := strings.TrimSpace(readFile(timezoneFile))
		if tz == "" {
			tz = "UTC"
		}
		writeJSON(w, 200, map[string]any{
			"version":      currentVersion(),
			"hostname":     hostname(),
			"utc":          time.Now().UTC().Format(time.RFC3339),
			"local":        time.Now().Format(time.RFC3339),
			"timezone":     tz,
			"timezone_set": timezoneSet(),
			"ssh_active":   procAlive("dropbear"),
			"operational":  procAlive("MMDVM-Host"),
			"uptime_sec":   uptimeSec(),
			"arch":         strings.TrimSpace(runOut("uname -m")),
		})
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "GET or POST", http.StatusMethodNotAllowed)
		return
	}
	if !requireOrigin(w, r) {
		return
	}
	var in struct {
		Action   string `json:"action"`
		Timezone string `json:"timezone"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in)

	switch in.Action {
	case "full-report":
		writeJSON(w, 200, map[string]any{
			"ok":           true,
			"report":       stampedReport(),
			"download_url": "/api/diagnostics/download",
			"generated":    time.Now().UTC().Format(time.RFC3339),
		})
	case "operational-off":
		tuneAbort()
		direct.abandon() // or the end of the call would turn the radio on again
		endActiveCall("radio off")
		resetGatewayLinks()
		radioOff.Store(true)
		modemMu.Lock()
		out, err := run(20*time.Second, radioScript, "stop")
		modemMu.Unlock()
		if err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": "não foi possível desligar o rádio", "detail": strings.TrimSpace(out)})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "operational": false, "message": "Placa MMDVM desligada. O hotspot continua ligado."})
	case "operational-on":
		c := loadConfig()
		if err := writeAllRadioConfigs(c); err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": "falha ao gerar configurações de rádio: " + err.Error()})
			return
		}
		radioBusy.Add(1)
		defer radioBusy.Add(-1)
		resetGatewayLinks()
		if !bringRadioUp() {
			writeJSON(w, 500, map[string]any{"ok": false, "error": "não foi possível ligar o rádio", "detail": radioLastError()})
			return
		}
		screenAfterRadio()
		writeJSON(w, 200, map[string]any{"ok": true, "operational": procAlive("MMDVM-Host"), "message": "Rádio ligado."})
	case "factory-reset":
		out, err := run(20*time.Second, "/usr/bin/python3", "/usr/local/sbin/2pny-config-tool", "reset")
		if err != nil {
			// Fallback: clean state dir directly if helper unavailable
			_ = factoryResetFallback()
		}
		_ = hist.clear(false)
		_ = out
		writeJSON(w, 200, map[string]any{
			"ok":              true,
			"reboot_required": true,
			"message":         "Configuração restaurada ao padrão de fábrica. Reinicie para voltar ao assistente.",
		})
	case "timezone":
		tz := strings.TrimSpace(in.Timezone)
		if !saveTimezone(tz) {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "fuso horário inválido"})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "timezone": tz, "message": "Fuso horário salvo."})
	case "ssh-on":
		_ = writeSetupState("ssh-enabled", []byte("1\n"))
		_, _ = run(5*time.Second, "dropbear", "-R", "-p", "22")
		writeJSON(w, 200, map[string]any{"ok": true, "ssh_active": procAlive("dropbear"), "message": "Acesso remoto SSH ativado."})
	case "ssh-off":
		_ = os.Remove(setupStatePath("ssh-enabled"))
		_, _ = run(5*time.Second, "killall", "dropbear")
		writeJSON(w, 200, map[string]any{"ok": true, "ssh_active": false, "message": "Acesso remoto SSH desativado."})
	case "reboot":
		reason := "reboot"
		if !setupIsComplete() {
			reason = "setup" // after a factory reset it comes back on its own Wi-Fi network
		}
		clearPowerCount()
		go func() {
			announceRestart(reason)
			saveOperatorStore()
			_ = hist.flush()
			flushActivity()
			_, _ = run(4*time.Second, "sync")
			_, _ = run(5*time.Second, "reboot")
		}()
		writeJSON(w, 200, map[string]any{"ok": true, "message": "Reiniciando hotspot..."})
	case "poweroff":
		clearPowerCount()
		go func() {
			time.Sleep(600 * time.Millisecond)
			saveOperatorStore()
			_ = hist.flush()
			flushActivity()
			_, _ = run(4*time.Second, "sync")
			_, _ = run(5*time.Second, "poweroff")
		}()
		writeJSON(w, 200, map[string]any{"ok": true, "message": "Desligando hotspot..."})
	default:
		writeJSON(w, 400, map[string]any{"ok": false, "error": "ação desconhecida: " + in.Action})
	}
}

func factoryResetFallback() error {
	for _, f := range []string{"config.json", "profiles.json", "wifi-profiles.json", "display.json", "aprs-settings.json", "direct.json", "direct-identity.json", "direct-name", "direct-chat.json", "auth.json", "panel-mode", "panel-devices.json", "activity.log", "setup-complete", "language", "voice.json", "memories.json"} {
		_ = os.Remove(setupStatePath(f))
	}
	return nil
}

func buildReport() string {
	var b strings.Builder
	t := telemetry()
	fmt.Fprintf(&b, "PU2PNY-V2 — relatório de diagnóstico\n")
	fmt.Fprintf(&b, "gerado: %s\nversão: %s\nhostname: %s\narch: %v\nkernel: %v\nuptime_s: %d\n\n",
		time.Now().UTC().Format(time.RFC3339), currentVersion(), hostname(), t["arch"], t["kernel"], uptimeSec())
	fmt.Fprintf(&b, "[telemetria]\ncpu_percent: %v\ntemperature_c: %v\nmemory: %v/%v MB\n\n",
		t["cpu_percent"], t["temperature"], t["memory_used_mb"], t["memory_total_mb"])
	c, _ := json.MarshalIndent(connectivityV3(), "", "  ")
	fmt.Fprintf(&b, "[conectividade]\n%s\n\n", c)
	md, _ := json.Marshal(mdnsDiagMap())
	fmt.Fprintf(&b, "[mdns]\n%s\n\n", md)
	hw, _ := json.MarshalIndent(hardware(), "", "  ")
	fmt.Fprintf(&b, "[hardware]\n%s\n\n", hw)
	for _, cmd := range [][]string{{"ip", "addr"}, {"ip", "route"}, {"iw", "dev"}, {"iw", "dev", apIface, "link"}} {
		out, _ := run(3*time.Second, cmd[0], cmd[1:]...)
		fmt.Fprintf(&b, "[$ %s]\n%s\n", strings.Join(cmd, " "), strings.TrimRight(out, "\n"))
	}
	return b.String()
}

// ---- captive portal deduplication per client -------------------------------

var (
	captiveMu           sync.Mutex
	captiveLastByClient = map[string]time.Time{}
)

func captiveClientKey(r *http.Request) string {
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil && host != "" {
		return host
	}
	if r.RemoteAddr != "" {
		return r.RemoteAddr
	}
	return "unknown"
}

func captiveHandler(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	key := captiveClientKey(r)
	captiveMu.Lock()
	last, seen := captiveLastByClient[key]
	first := !seen || now.Sub(last) > 12*time.Second
	if first {
		captiveLastByClient[key] = now
	}
	for client, at := range captiveLastByClient {
		if now.Sub(at) > time.Minute {
			delete(captiveLastByClient, client)
		}
	}
	captiveMu.Unlock()
	if first {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func buildMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", healthzHandler)
	mux.HandleFunc("/api/dashboard", dashboardHandler)
	mux.HandleFunc("/api/status", statusHandler)
	mux.HandleFunc("/api/language", languageHandler)
	mux.HandleFunc("/api/auth", panelAuthHandler)
	mux.HandleFunc("/api/voice", voiceHandler)
	mux.HandleFunc("/api/rf/commands", rfCommandsHandler)
	mux.HandleFunc("/api/brandmeister", brandmeisterHandler)
	mux.HandleFunc("/api/setup/complete", setupCompleteHandler)
	mux.HandleFunc("/wizard", wizardHandler)
	mux.HandleFunc("/api/system", systemHandler)
	mux.HandleFunc("/api/live", liveHandler)
	mux.HandleFunc("/api/live/events", liveEventsHandler)
	mux.HandleFunc("/api/operator/lookup", operatorLookupHandler)
	mux.HandleFunc("/api/operator/photo/", operatorPhotoHandler)
	mux.HandleFunc("/api/qrz-photo", qrzPhotoAPIHandler)
	mux.HandleFunc("/api/qrz-photo.php", qrzPhotoAPIHandler)
	mux.HandleFunc("/api/expert/qrz", qrzCredsHandler)
	mux.HandleFunc("/api/expert/terminal", expertTerminalHandler)
	mux.HandleFunc("/api/history/summary", historySummaryHandler)
	mux.HandleFunc("/api/history/stations", historyStationsHandler)
	mux.HandleFunc("/api/history/events", historyEventsHandler)
	mux.HandleFunc("/api/history/clear", historyClearHandler)
	mux.HandleFunc("/api/connectivity", connectivityHandler)
	mux.HandleFunc("/api/contacts", contactsHandler)
	mux.HandleFunc("/api/config", configHandler)
	mux.HandleFunc("/api/config/export", configExportHandler)
	mux.HandleFunc("/api/config/import", configImportHandler)
	mux.HandleFunc("/api/update", otaUpdateHandler)
	mux.HandleFunc("/api/diagnostics/download", diagDownloadHandler)
	mux.HandleFunc("/api/hardware", hardwareHandler)
	mux.HandleFunc("/api/hardware/status", hardwareHandler)
	mux.HandleFunc("/api/hardware/scan", hardwareScanHandler)
	mux.HandleFunc("/api/display/detection", displayDetectionHandler)
	mux.HandleFunc("/api/display/override", displayOverrideHandler)
	mux.HandleFunc("/api/display/test", displayTestHandler)
	mux.HandleFunc("/api/display/screen-on", screenTimeHandler)
	mux.HandleFunc("/api/aprs", aprsHandler)
	mux.HandleFunc("/api/aprs/message", aprsMessageHandler)
	mux.HandleFunc("/api/aprs/stations", aprsStationsHandler)
	mux.HandleFunc("/api/direct", directHandler)
	mux.HandleFunc("/api/direct/action", directActionHandler)
	mux.HandleFunc("/api/direct/chat", directChatHandler)
	mux.HandleFunc("/api/direct/file", directFileHandler)
	mux.HandleFunc("/api/netdiag", netdiagHandler)
	mux.HandleFunc("/api/identity/apply", identityHandler)
	mux.HandleFunc("/api/servers", serversHandler)
	mux.HandleFunc("/api/protocol/status", protocolStatusHandler)
	mux.HandleFunc("/api/protocol/apply", protocolApplyHandler)
	mux.HandleFunc("/api/protocol/profiles", protocolProfilesHandler)
	mux.HandleFunc("/api/rf/ber-calibration", berCalibrationHandler)
	mux.HandleFunc("/api/rf/ber-auto", berAutoHandler)
	mux.HandleFunc("/api/wifi/scan", wifiScanHandler)
	mux.HandleFunc("/api/network/connect", wifiConnectHandler)
	mux.HandleFunc("/api/network/connect/status", wifiStatusHandler)
	mux.HandleFunc("/api/network/wifi/profiles", wifiProfilesHandler)
	for _, p := range []string{"/generate_204", "/gen_204", "/hotspot-detect.html",
		"/connecttest.txt", "/ncsi.txt", "/library/test/success.html", "/redirect"} {
		mux.HandleFunc(p, captiveHandler)
	}
	mux.Handle("/", rootOrStaticHandler())
	return mux
}

func main() {
	go watchPasswordRecovery()
	ensureHostsSeeded()
	go finishUpdateLog(90 * time.Second)
	go sampleCPU()
	go syncClock()
	go manageEthernet()
	go startMDNS()
	go bootNetworkManager()
	go startHistory()
	go startMQTTLiveSubscriber()
	go startAutoHostSync()
	go startUpdateWatch()
	go superviseGateways()
	go watchLink()
	go direct.supervise()
	go superviseLive()
	go superviseRadio()
	go watchActivity()
	go startOperatorSaver()
	go startHourlyVoiceAnnouncer()
	go startNetQualitySampler()
	go autoDetectDisplay()
	go superviseScreen()
	go func() {
		// Start radio stack once boot settles if already configured.
		// Probe modem hardware FIRST (before MMDVM-Host holds UART) so Simplex vs Dual is known.
		time.Sleep(3 * time.Second)
		hardwareScan(true)
		brandScreen()
		c := loadConfig()
		if c.Callsign != "" {
			_ = writeAllRadioConfigs(c)
			restartRadio()
			time.Sleep(2 * time.Second)
			publishDisplayInfoMQTT()
		}
	}()

	addr := envOr("PU2PNY_ADDR", ":80")
	fmt.Printf("pu2pnyd %s serving %s on %s\n", currentVersion(), wwwDir, addr)
	srv := &http.Server{Addr: addr, Handler: securePanel(buildMux()), ReadHeaderTimeout: 5 * time.Second}
	if err := srv.ListenAndServe(); err != nil {
		fmt.Fprintln(os.Stderr, "pu2pnyd:", err)
		os.Exit(1)
	}
}
