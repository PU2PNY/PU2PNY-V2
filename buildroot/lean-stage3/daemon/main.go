// pu2pnyd-lean — PU2PNY-V2 lean Buildroot Stage 3 panel daemon.
//
// A deliberately small port of the panel backend for the lean image, which has
// BusyBox init + hostapd + dnsmasq and NO systemd / NetworkManager. It serves the
// static V2 panel and the subset of /api the panel needs for LIVE data (telemetry
// from /proc and /sys, version, connectivity), a minimal full-report, and a WiFi
// wizard driven by wpa_supplicant/iw (single-radio AP<->client handoff).
//
// TEST build. Not approved. MMDVMHost is included; network gateways and HW validation remain pending.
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

const appVersion = "lean-stage3"

var (
	wwwDir   = envOr("PU2PNY_WWW", "/www")
	apIface  = envOr("PU2PNY_AP_IFACE", "wlan0")
	cpuPct   atomicFloat
	wifiMu   sync.Mutex
	wifiState = map[string]any{"state": "idle", "message": ""}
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

// ---- telemetry -------------------------------------------------------------

func cpuTimes() (idle, total uint64) {
	for _, line := range strings.Split(readFile("/proc/stat"), "\n") {
		if strings.HasPrefix(line, "cpu ") {
			f := strings.Fields(line)[1:]
			for i, s := range f {
				n, _ := strconv.ParseUint(s, 10, 64)
				total += n
				if i == 3 || i == 4 { // idle + iowait
					idle += n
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

func telemetry() map[string]any {
	uMB, tMB := memoryMB()
	wifi := map[string]any{}
	if link := runOut("iw dev " + apIface + " link"); strings.Contains(link, "Connected to") {
		for _, l := range strings.Split(link, "\n") {
			l = strings.TrimSpace(l)
			if strings.HasPrefix(l, "SSID:") {
				wifi["ssid"] = strings.TrimSpace(strings.TrimPrefix(l, "SSID:"))
			}
			if strings.HasPrefix(l, "signal:") {
				wifi["rssi_dbm"] = strings.TrimSpace(strings.TrimPrefix(l, "signal:"))
			}
		}
	}
	return map[string]any{
		"cpu_percent":     cpuPct.get(),
		"temperature":     temperatureC(),
		"memory_used_mb":  uMB,
		"memory_total_mb": tMB,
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

// ---- connectivity ----------------------------------------------------------

func defaultIface() string {
	out, _ := run(2*time.Second, "ip", "route", "show", "default")
	f := strings.Fields(out)
	for i, w := range f {
		if w == "dev" && i+1 < len(f) {
			return f[i+1]
		}
	}
	return ""
}

// internetUp: clock-independent reachability check (TCP to a public anycast
// DNS on :53). Works on single-radio where the client iface IS the AP iface
// name (wlan0) — we only require a default route, never that di != apIface.
func internetUp() bool {
	if defaultIface() == "" {
		return false
	}
	for _, addr := range []string{"1.1.1.1:53", "8.8.8.8:53"} {
		if conn, err := net.DialTimeout("tcp", addr, 2*time.Second); err == nil {
			conn.Close()
			return true
		}
	}
	return false
}

// syncClock: the lean image has no RTC, so the clock boots at 1970. That breaks
// the report timestamp AND OTA (HTTPS cert validation). Once a default route
// exists, set the clock via NTP (by IP, so no DNS dependency) until it's sane.
func syncClock() {
	for i := 0; i < 240; i++ {
		if time.Now().Year() >= 2024 {
			return
		}
		if defaultIface() != "" {
			_, _ = run(25*time.Second, "ntpd", "-nq",
				"-p", "216.239.35.0", "-p", "216.239.35.4", "-p", "162.159.200.1")
		}
		time.Sleep(15 * time.Second)
	}
}

func connectivity() map[string]any {
	di := defaultIface()
	online := internetUp()
	c := map[string]any{"default_interface": di, "internet": online}
	// client-mode wifi signal, if associated (not while we host the AP)
	if link, err := run(2*time.Second, "iw", "dev", apIface, "link"); err == nil && strings.Contains(link, "Connected to") {
		for _, l := range strings.Split(link, "\n") {
			l = strings.TrimSpace(l)
			if strings.HasPrefix(l, "SSID:") {
				c["wifi_ssid"] = strings.TrimSpace(strings.TrimPrefix(l, "SSID:"))
			}
			if strings.HasPrefix(l, "signal:") {
				c["wifi_signal_dbm"] = strings.TrimSpace(strings.TrimPrefix(l, "signal:"))
			}
		}
	}
	return c
}

// ---- handlers --------------------------------------------------------------

func dashboardHandler(w http.ResponseWriter, r *http.Request) {
	cfg := configAsMap()
	writeJSON(w, 200, map[string]any{
		"version":             appVersion,
		"telemetry":           telemetry(),
		"connectivity":        connectivityV3(),
		"hardware":            hardware(),
		"config":              cfg,
		"network_runtime":     map[string]any{"server_name": cfg["server_name"]},
		"display_runtime":     map[string]any{"type": "none", "state": "—"},
		"active":              nil,
		"mmdvm_baud":          modemBaud,
		"radio_active":        procAlive("MMDVM-Host"),
		"dmrgateway_active":   procAlive("DMRGateway"),
		"ysfgateway_active":   procAlive("YSFGateway"),
		"dstargateway_active": procAlive("DStarGateway"),
		"p25gateway_active":   false,
		"nxdngateway_active":  false,
		"dapnetgateway_active": false,
		"display_core_active": false,
		"mqtt_active":         procAlive("mosquitto"),
		"mdns_active":         false,
		"updated":             time.Now().UTC().Format(time.RFC3339),
	})
}

func statusHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"version": appVersion, "hostname": hostname(), "stage": "lean-stage3"})
}

func systemHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, 200, map[string]any{
			"version": appVersion, "hostname": hostname(),
			"utc": time.Now().UTC().Format(time.RFC3339), "local": time.Now().Format(time.RFC3339),
			"timezone": strings.TrimSpace(readFile("/etc/timezone")), "operational": false,
			"uptime_sec": uptimeSec(),
		})
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "GET or POST", 405)
		return
	}
	var in struct {
		Action string `json:"action"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	switch in.Action {
	case "full-report":
		writeJSON(w, 200, map[string]any{"ok": true, "report": stampedReport(), "generated": time.Now().UTC().Format(time.RFC3339)})
	case "reboot":
		go func() { time.Sleep(600 * time.Millisecond); _, _ = run(5*time.Second, "reboot") }()
		writeJSON(w, 200, map[string]any{"ok": true})
	case "poweroff":
		go func() { time.Sleep(600 * time.Millisecond); _, _ = run(5*time.Second, "poweroff") }()
		writeJSON(w, 200, map[string]any{"ok": true})
	default:
		writeJSON(w, 400, map[string]any{"ok": false, "error": "ação não disponível no Stage 2 lean"})
	}
}

func buildReport() string {
	var b strings.Builder
	t := telemetry()
	fmt.Fprintf(&b, "PU2PNY-V2 lean Stage 3 — relatório (TESTE)\n")
	fmt.Fprintf(&b, "gerado: %s\nversão: %s\nhostname: %s\nuptime_s: %d\n\n",
		time.Now().UTC().Format(time.RFC3339), appVersion, hostname(), uptimeSec())
	fmt.Fprintf(&b, "[telemetria]\ncpu_percent: %v\ntemperature_c: %v\nmemory: %v/%v MB\n\n",
		t["cpu_percent"], t["temperature"], t["memory_used_mb"], t["memory_total_mb"])
	c, _ := json.MarshalIndent(connectivity(), "", "  ")
	fmt.Fprintf(&b, "[conectividade]\n%s\n\n", c)
	for _, cmd := range [][]string{{"ip", "addr"}, {"ip", "route"}, {"iw", "dev"}} {
		out, _ := run(3*time.Second, cmd[0], cmd[1:]...)
		fmt.Fprintf(&b, "[$ %s]\n%s\n", strings.Join(cmd, " "), strings.TrimRight(out, "\n"))
	}
	fmt.Fprintf(&b, "\nNota: Stage 3 lean (MMDVMHost é iniciado após salvar a identidade; gateways DMR/YSF/D-Star continuam pendentes; HW=NOT_VERIFIED).\n")
	return b.String()
}

func liveHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"history": []any{}, "active": nil})
}
func connectivityHandler(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, connectivityV3()) }
func contactsHandler(w http.ResponseWriter, r *http.Request)     { writeJSON(w, 200, []any{}) }
func configHandler(w http.ResponseWriter, r *http.Request)       { writeJSON(w, 200, map[string]any{}) }
func updateHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"available": false, "current": appVersion, "latest": appVersion, "releases": []any{}})
}

// captive-portal: redirect only the FIRST probe to the panel (one browser tab);
// answer later probes with 204 so the OS does not open extra tabs.
var captiveMu sync.Mutex
var captiveLastByClient = map[string]time.Time{}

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

func main() {
	go sampleCPU()
	go syncClock()
	go manageEthernet()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/dashboard", dashboardHandler)
	mux.HandleFunc("/api/status", statusHandler)
	mux.HandleFunc("/api/language", languageHandler)
	mux.HandleFunc("/api/setup/complete", setupCompleteHandler)
	mux.HandleFunc("/wizard", wizardHandler)
	mux.HandleFunc("/api/system", systemHandler)
	mux.HandleFunc("/api/live", liveHandler)
	mux.HandleFunc("/api/live/events", liveHandler)
	mux.HandleFunc("/api/connectivity", connectivityHandler)
	mux.HandleFunc("/api/contacts", contactsHandler)
	mux.HandleFunc("/api/config", configHandlerV3)
	mux.HandleFunc("/api/update", otaUpdateHandler)
	mux.HandleFunc("/api/diagnostics/download", diagDownloadHandler)
	mux.HandleFunc("/api/hardware", hardwareHandler)
	mux.HandleFunc("/api/netdiag", netdiagHandler)
	mux.HandleFunc("/api/identity/apply", identityHandler)
	mux.HandleFunc("/api/protocol/apply", protocolApplyHandler)
	mux.HandleFunc("/api/protocol/profiles", protocolProfilesHandler)
	mux.HandleFunc("/api/wifi/scan", wifiScanHandler)
	mux.HandleFunc("/api/network/connect", wifiConnectHandler)
	mux.HandleFunc("/api/network/connect/status", wifiStatusHandler)
	for _, p := range []string{"/generate_204", "/gen_204", "/hotspot-detect.html",
		"/connecttest.txt", "/ncsi.txt", "/library/test/success.html", "/redirect"} {
		mux.HandleFunc(p, captiveHandler)
	}
	// static panel last (catch-all)
	mux.Handle("/", rootOrStaticHandler())
	addr := envOr("PU2PNY_ADDR", ":80")
	fmt.Printf("pu2pnyd-lean %s serving %s on %s\n", appVersion, wwwDir, addr)
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	if err := srv.ListenAndServe(); err != nil {
		fmt.Fprintln(os.Stderr, "pu2pnyd-lean:", err)
		os.Exit(1)
	}
}
