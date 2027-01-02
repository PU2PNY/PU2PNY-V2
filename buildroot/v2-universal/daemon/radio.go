package main

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Radio lifecycle, real MMDVM hardware probe (zero serial contention),
// fixed Ethernet bring-up (brings eth0 UP before reading carrier), and connectivity.

var (
	hwMu             sync.Mutex
	hwCache          map[string]any
	hwCacheAt        time.Time
	modemFWCacheFile = "/run/pu2pny/modem-fw.txt"
	netProbeAddrs    = envOr("PU2PNY_NET_PROBE", "1.1.1.1:53,8.8.8.8:53")
)

func classifyModemFirmware(raw string) (cleanModel string, variant string, duplexCapable bool, boardLabel string) {
	clean := strings.TrimSpace(raw)
	if idx := strings.Index(clean, "description:"); idx >= 0 {
		clean = strings.TrimSpace(clean[idx+len("description:"):])
	}
	clean = strings.Trim(clean, "\x00\r\n ")
	low := strings.ToLower(clean)
	switch {
	case strings.Contains(low, "dual_hat") || strings.Contains(low, "dual hat") ||
		strings.Contains(low, "dual-hat") || strings.Contains(low, "dual adf7021") ||
		strings.Contains(low, "duplex") || strings.Contains(low, "mmdvm_rpt") ||
		strings.Contains(low, "repeater"):
		return clean, "duplex", true, "MMDVM Dual (Simplex / Duplex 2 Slots)"
	case strings.Contains(low, "mmdvm_hs") || strings.Contains(low, "zumspot") ||
		strings.Contains(low, "nano_hotspot") || strings.Contains(low, "nano_dv") ||
		strings.Contains(low, "dvmega") || strings.Contains(low, "skybridge") ||
		strings.Contains(low, "simplex"):
		return clean, "simplex", false, "MMDVM Simplex"
	default:
		return clean, "auto", true, "MMDVM"
	}
}

func saveModemFWCache(fw string) {
	fw = strings.TrimSpace(fw)
	if fw == "" {
		return
	}
	_ = os.MkdirAll("/run/pu2pny", 0o755)
	_ = os.WriteFile(modemFWCacheFile, []byte(fw+"\n"), 0o644)
}

func detectedModemVariant() (variant string, duplexCapable bool, boardLabel string) {
	hwMu.Lock()
	if hwCache != nil {
		if m, ok := hwCache["mmdvm"].(map[string]any); ok {
			v, _ := m["variant"].(string)
			dc, hasDC := m["duplex_capable"].(bool)
			lbl, _ := m["board_label"].(string)
			if v != "" && v != "auto" && hasDC {
				hwMu.Unlock()
				return v, dc, lbl
			}
		}
	}
	hwMu.Unlock()

	if cached := strings.TrimSpace(readFile(modemFWCacheFile)); cached != "" {
		_, v, dc, lbl := classifyModemFirmware(cached)
		return v, dc, lbl
	}
	logText := readFile("/var/log/mmdvmhost.log")
	for _, line := range strings.Split(logText, "\n") {
		if strings.Contains(line, "MMDVM protocol version:") || strings.Contains(line, "MMDVM_HS") || strings.Contains(line, "ZUMspot") {
			_, v, dc, lbl := classifyModemFirmware(line)
			return v, dc, lbl
		}
	}
	return "auto", true, "MMDVM"
}

var (
	procMu    sync.Mutex
	procNames map[string]bool
	procAt    time.Time
)

// procAlive reads /proc once per second instead of forking pidof for each name: the
// panel asks for ~20 processes per refresh, too much forking for a Pi Zero.
func procAlive(name string) bool {
	procMu.Lock()
	defer procMu.Unlock()
	if procNames == nil || time.Since(procAt) > time.Second {
		names := map[string]bool{}
		ents, _ := os.ReadDir("/proc")
		for _, e := range ents {
			if n := e.Name(); n[0] < '0' || n[0] > '9' {
				continue
			}
			argv0, _, _ := strings.Cut(readFile("/proc/"+e.Name()+"/cmdline"), "\x00")
			if argv0 == "" {
				continue // kernel thread or zombie
			}
			names[argv0[strings.LastIndexByte(argv0, '/')+1:]] = true
			names[readTrim("/proc/"+e.Name()+"/comm")] = true
		}
		procNames, procAt = names, time.Now()
	}
	return procNames[name]
}

func restartRadio() {
	tuneAbort()      // a change of configuration ends the guided tuning
	direct.abandon() // and the Direct call
	radioBusy.Add(1)
	defer radioBusy.Add(-1)
	broadcastEvent(map[string]any{"reason": "radio", "run_id": runID})
	resetGatewayLinks()
	forgetRFDestinations() // the new server was not asked for the old TG
	refusals.clear()
	endActiveCall("restart")
	screenWake()
	if bringRadioUp() {
		screenAfterRadio()
	}
}

func raspberryModel() string {
	for _, p := range []string{boardModelFile, "/sys/firmware/devicetree/base/model"} {
		if b, err := os.ReadFile(p); err == nil {
			return strings.TrimRight(string(b), "\x00\n ")
		}
	}
	return ""
}

var modemPortCacheFile = "/run/pu2pny/modem-port.txt"

func detectModemPortPath() string {
	if cached := strings.TrimSpace(readFile(modemPortCacheFile)); cached != "" {
		if _, err := os.Stat(cached); err == nil {
			return cached
		}
	}
	prof := currentBoardProfile()
	for _, p := range prof.ModemCandidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	for _, p := range []string{"/dev/serial0", "/dev/ttyAMA0", "/dev/ttyS1", "/dev/ttyS2", "/dev/ttyS5", "/dev/ttyACM0", "/dev/ttyUSB0"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if prof.DefaultModemPort != "" {
		return prof.DefaultModemPort
	}
	return "/dev/ttyAMA0"
}

// readModemFrame reads one whole answer. The port gives it in pieces, and half of the name
// "MMDVM_HS_Dual_Hat" was taken for a simplex board.
func readModemFrame(r io.Reader) []byte {
	var out []byte
	buf := make([]byte, 128)
	for i := 0; i < 20; i++ {
		n, err := r.Read(buf)
		out = append(out, buf[:n]...)
		if len(out) >= 2 && out[0] == 0xE0 && len(out) >= int(out[1]) {
			return out[:max(int(out[1]), 2)]
		}
		if err != nil || n == 0 {
			break
		}
	}
	return out
}

// probeModemVersion performs a real MMDVM GET_VERSION (0xE0 0x03 0x00) handshake
// ONLY when MMDVM-Host is NOT actively holding the serial port (zero contention).
func probeModemVersion(port string) (detected bool, fw string, note string) {
	if _, err := os.Stat(port); err != nil {
		return false, "", "porta serial ausente"
	}
	free := modemMu.TryLock()
	if free {
		defer modemMu.Unlock()
	}
	if !free || procAlive("MMDVM-Host") {
		// Never compete with active MMDVM-Host on the UART!
		// Check recent MMDVM-Host log for verified modem firmware string.
		logText := readFile("/var/log/mmdvmhost.log")
		for _, line := range strings.Split(logText, "\n") {
			if strings.Contains(line, "MMDVM protocol version:") || strings.Contains(line, "MMDVM_HS") || strings.Contains(line, "ZUMspot") {
				clean := strings.TrimSpace(line)
				saveModemFWCache(clean)
				return true, clean, "confirmado pelo MMDVM-Host ativo"
			}
		}
		if cached := strings.TrimSpace(readFile(modemFWCacheFile)); cached != "" {
			return true, cached, "confirmado pelo cache do modem"
		}
		return true, "MMDVM-Host ativo em " + port, "porta em uso pelo MMDVM-Host"
	}
	// Configure UART 115200 8N1 raw and send MMDVM GET_VERSION frame (0xE0 0x03 0x00)
	_, _ = run(2*time.Second, "stty", "-F", port, "115200", "cs8", "-cstopb", "-parenb", "raw", "-echo", "min", "0", "time", "5")
	f, err := os.OpenFile(port, os.O_RDWR, 0)
	if err != nil {
		return false, "", "não foi possível abrir " + port
	}
	defer f.Close()
	_, _ = f.Write([]byte{0xE0, 0x03, 0x00})
	_ = f.SetReadDeadline(time.Now().Add(700 * time.Millisecond))
	buf := readModemFrame(f)
	n := len(buf)
	if n >= 5 && buf[0] == 0xE0 && buf[2] == 0x00 {
		// Reply format: 0xE0 <len> 0x00 <proto_ver> <ascii description...>
		desc := strings.TrimRight(string(buf[4:n]), "\x00\r\n ")
		if desc == "" {
			desc = "MMDVM (UART confirmado)"
		}
		saveModemFWCache(desc)
		return true, desc, "handshake MMDVM confirmado"
	}
	return false, "", "nenhuma resposta MMDVM em " + port + " (verifique HAT/jumper/baud)"
}

func hardwareScan(force bool) map[string]any {
	hwMu.Lock()
	if !force && hwCache != nil && time.Since(hwCacheAt) < 15*time.Second {
		cp := hwCache
		hwMu.Unlock()
		return cp
	}
	hwMu.Unlock()

	prof := currentBoardProfile()
	port := detectModemPortPath()
	detected, fw, note := probeModemVersion(port)
	// On NanoPi (UART1 pins 8/10 vs UART2 STM32-DVM-NanoPi) and USB modems, probe secondary
	// board candidates automatically when MMDVM-Host is idle and primary port did not reply.
	if !detected && !procAlive("MMDVM-Host") {
		for _, cand := range prof.ModemCandidates {
			if cand == port || cand == "/dev/serial0" {
				continue
			}
			if _, err := os.Stat(cand); err != nil {
				continue
			}
			if ok, cfw, cnote := probeModemVersion(cand); ok {
				port, detected, fw, note = cand, ok, cfw, cnote
				_ = os.MkdirAll("/run/pu2pny", 0o755)
				_ = os.WriteFile(modemPortCacheFile, []byte(cand+"\n"), 0o644)
				break
			}
		}
	}
	cleanModel, variant, duplexCapable, boardLabel := classifyModemFirmware(fw)
	disp := displaysNow(false)
	model := nonEmpty(raspberryModel(), prof.Label)
	res := map[string]any{
		"raspberry_model": model,
		"model":           model,
		"board_id":        prof.ID,
		"board_family":    prof.Family,
		"arch":            strings.TrimSpace(runOut("uname -m")),
		"kernel":          strings.TrimSpace(readFile("/proc/sys/kernel/osrelease")),
		"mmdvm": map[string]any{
			"detected":       detected,
			"port":           port,
			"baud":           modemBaud,
			"model":          fw,
			"clean_model":    cleanModel,
			"variant":        variant,
			"duplex_capable": duplexCapable,
			"board_label":    boardLabel,
			"note":           note,
		},
		"displays": disp,
		"scanned":  time.Now().UTC().Format(time.RFC3339),
	}

	hwMu.Lock()
	hwCache = res
	hwCacheAt = time.Now()
	hwMu.Unlock()
	return res
}

func hardware() map[string]any { return hardwareScan(false) }

// ---- Ethernet (FIXED: brings eth0 UP before reading /sys/class/net/eth0/carrier) ----

func readTrim(p string) string { b, _ := os.ReadFile(p); return strings.TrimSpace(string(b)) }

func ethernet() map[string]any {
	const ifc = "eth0"
	base := "/sys/class/net/" + ifc
	if _, err := os.Stat(base); err != nil {
		return map[string]any{"interface": ifc, "present": false, "carrier": false}
	}
	carrier := readTrim(base+"/carrier") == "1"
	spd, _ := strconv.Atoi(readTrim(base + "/speed"))
	m := map[string]any{
		"interface": ifc,
		"present":   true,
		"carrier":   carrier,
		"operstate": readTrim(base + "/operstate"),
		"duplex":    readTrim(base + "/duplex"),
		"ipv4":      ipv4Of(ifc),
	}
	if spd > 0 {
		m["speed_mbps"] = spd
	}
	return m
}

func ipv4Of(ifc string) []string {
	ifi, err := net.InterfaceByName(ifc)
	if err != nil {
		return nil
	}
	addrs, err := ifi.Addrs()
	if err != nil {
		return nil
	}
	var ips []string
	for _, a := range addrs {
		if ipnet, ok := a.(*net.IPNet); ok {
			if ip4 := ipnet.IP.To4(); ip4 != nil && !ip4.IsLoopback() {
				ips = append(ips, ip4.String())
			}
		}
	}
	return ips
}

func manageEthernet() {
	for {
		base := "/sys/class/net/eth0"
		if _, err := os.Stat(base); err == nil {
			// Ensure interface is administratively UP so kernel reports real carrier state!
			if readTrim(base+"/operstate") == "down" {
				_, _ = run(5*time.Second, "ip", "link", "set", "eth0", "up")
			}
			if readTrim(base+"/carrier") == "1" && len(ipv4Of("eth0")) == 0 {
				// Launch persistent udhcpc if not already running for eth0
				if _, err := run(2*time.Second, "pgrep", "-f", "udhcpc.*eth0"); err != nil {
					_, _ = run(5*time.Second, "start-stop-daemon", "-S", "-b", "-m",
						"-p", "/run/pu2pny/udhcpc-eth0.pid", "-x", "/usr/local/sbin/pu2pny-dhcp", "--", "eth0")
				}
			}
		}
		time.Sleep(10 * time.Second)
	}
}

// ---- Connectivity ----------------------------------------------------------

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

var (
	netUpMu sync.Mutex
	netUpAt time.Time
	netUpV  bool
	netHint atomic.Bool
)

// internetHint never waits: it returns the last known answer and refreshes it aside.
func internetHint() bool {
	if netUpMu.TryLock() {
		stale := time.Since(netUpAt) > 2*time.Second
		netUpMu.Unlock()
		if stale {
			go internetUpWithin(2 * time.Second)
		}
	}
	return netHint.Load()
}

// internetUp remembers the answer for a few seconds: while offline each probe can take
// 4 s, and the panel, the supervisors and the sync all ask.
func internetUp() bool { return internetUpWithin(5 * time.Second) }

func internetUpWithin(age time.Duration) bool {
	netUpMu.Lock()
	defer netUpMu.Unlock()
	if time.Since(netUpAt) > age {
		netUpV = probeInternet()
		if netHint.Swap(netUpV) != netUpV {
			linkChanged() // the open pages know at once
		}
		netUpAt = time.Now()
	}
	return netUpV
}

func probeInternet() bool {
	if defaultIface() == "" {
		return false
	}
	// All addresses at the same time: without internet the answer takes 2 s, not 2 s each.
	addrs := strings.Split(netProbeAddrs, ",")
	ok := make(chan bool, len(addrs))
	for i, addr := range addrs {
		go func() {
			time.Sleep(time.Duration(i) * 300 * time.Millisecond) // the next ones only if the first is slow
			if i > 0 && len(ok) > 0 {
				ok <- false
				return
			}
			conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
			if err == nil {
				conn.Close()
			}
			ok <- err == nil
		}()
	}
	for range addrs {
		if <-ok {
			return true
		}
	}
	return false
}

// noCarrier is true when no cable and no Wi-Fi is attached: there is nothing to ask the
// internet, so the warning does not wait for the probe.
func noCarrier(root string) bool {
	files, _ := filepath.Glob(filepath.Join(root, "*", "carrier"))
	for _, f := range files {
		if filepath.Base(filepath.Dir(f)) != "lo" && readTrim(f) == "1" {
			return false
		}
	}
	return len(files) > 0
}

func connectivityV3() map[string]any {
	di := defaultIface()
	eth := ethernet()
	ethIPs := ipv4Of("eth0")
	ethUp := false
	if c, _ := eth["carrier"].(bool); c && len(ethIPs) > 0 {
		ethUp = true
	}
	ssid, rssi, hasRSSI, staUp := wifiLinkMetrics()
	apActive := procAlive("hostapd")

	client := ""
	if ethUp {
		client = "eth0"
	} else if staUp {
		client = apIface
	}
	online := internetUp()
	c := map[string]any{
		"default_interface":  di,
		"client_interface":   client,
		"internet":           online,
		"internet_quality":   qual(online),
		"ethernet":           ethUp,
		"ethernet_interface": "eth0",
		"wifi":               staUp,
		"ap_active":          apActive,
		"ap_ssid":            "PU2PNY-V2",
		"mdns_host":          mdnsHost(),
	}
	if client != "" {
		c["ipv4"] = ipv4Of(client)
	} else if apActive {
		c["ipv4"] = []string{"10.43.0.1"}
	}
	if staUp {
		c["wifi_ssid"] = ssid
		if hasRSSI {
			pct := rssiToPercent(rssi)
			c["wifi_signal"] = pct
			c["wifi_rssi_dbm"] = rssi
			c["wifi_quality"] = wifiQualityLabel(pct)
		}
	}
	return c
}

func wifiQualityLabel(pct int) string {
	switch {
	case pct >= 75:
		return "Excelente"
	case pct >= 50:
		return "Bom"
	case pct >= 30:
		return "Regular"
	default:
		return "Fraco"
	}
}

func qual(online bool) string {
	if online {
		return "Conectada"
	}
	return "Offline"
}

// ---- HTTP handlers ---------------------------------------------------------

func connectivityHandler(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, connectivityV3()) }
func hardwareHandler(w http.ResponseWriter, r *http.Request)     { writeJSON(w, 200, hardware()) }

func hardwareScanHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost && !requireOrigin(w, r) {
		return
	}
	writeJSON(w, 200, hardwareScan(true))
}

func parsePingStats(out string) (avgMs float64, lossPct int, jitterMs float64, ok bool) {
	lossPct = -1
	for _, line := range strings.Split(out, "\n") {
		l := strings.TrimSpace(line)
		if idx := strings.Index(l, "% packet loss"); idx > 0 {
			fields := strings.Fields(l[:idx])
			if len(fields) > 0 {
				if v, err := strconv.ParseFloat(strings.TrimSuffix(fields[len(fields)-1], "%"), 64); err == nil {
					lossPct = int(v + 0.5)
				}
			}
		}
		// Matches both BusyBox ("round-trip min/avg/max = 4.1/5.2/6.3 ms")
		// and iputils ("rtt min/avg/max/mdev = 4.1/5.2/6.3/0.4 ms")
		if strings.Contains(l, "min/avg/max") {
			if eq := strings.IndexByte(l, '='); eq >= 0 {
				valPart := strings.Fields(strings.TrimSpace(l[eq+1:]))
				if len(valPart) > 0 {
					nums := strings.Split(valPart[0], "/")
					if len(nums) >= 3 {
						mn, e1 := strconv.ParseFloat(nums[0], 64)
						av, e2 := strconv.ParseFloat(nums[1], 64)
						mx, e3 := strconv.ParseFloat(nums[2], 64)
						if e1 == nil && e2 == nil && e3 == nil {
							avgMs = av
							if len(nums) >= 4 {
								if mdev, err := strconv.ParseFloat(nums[3], 64); err == nil {
									jitterMs = mdev
								} else {
									jitterMs = mx - mn
								}
							} else {
								jitterMs = mx - mn
							}
							ok = true
						}
					}
				}
			}
		}
	}
	if lossPct < 0 && ok {
		lossPct = 0
	}
	return avgMs, lossPct, jitterMs, ok
}

func netdiagHandler(w http.ResponseWriter, r *http.Request) {
	gw := ""
	f := strings.Fields(runOut("ip route show default"))
	for i, t := range f {
		if t == "via" && i+1 < len(f) {
			gw = f[i+1]
		}
	}
	out, _ := run(5*time.Second, "ping", "-c", "3", "-W", "1", "1.1.1.1")
	avgMs, lossPct, jitterMs, ok := parsePingStats(out)
	metrics := map[string]any{}
	health := "terrible"
	if !ok {
		// Fallback: measure real TCP handshake RTT to 1.1.1.1:53 if ICMP is filtered
		t0 := time.Now()
		if conn, err := net.DialTimeout("tcp", "1.1.1.1:53", 2*time.Second); err == nil {
			conn.Close()
			avgMs = float64(time.Since(t0).Microseconds()) / 1000.0
			lossPct = 0
			jitterMs = 0
			ok = true
		}
	}
	if ok {
		metrics["latency_ms"] = roundTo(avgMs, 1)
		metrics["loss_pct"] = lossPct
		metrics["jitter_ms"] = roundTo(jitterMs, 1)
		switch {
		case lossPct >= 30:
			health = "terrible"
		case avgMs < 40 && lossPct == 0:
			health = "best"
		case avgMs < 120 && lossPct < 10:
			health = "good"
		default:
			health = "poor"
		}
	}
	dns := []string{}
	for _, l := range strings.Split(readFile("/etc/resolv.conf"), "\n") {
		if strings.HasPrefix(l, "nameserver ") {
			val := strings.Fields(strings.TrimPrefix(l, "nameserver "))
			if len(val) > 0 {
				dns = append(dns, val[0])
			}
		}
	}
	qualLabel := map[string]string{"best": "Excelente", "good": "Bom", "poor": "Regular", "terrible": "Offline / Ruim"}[health]
	recordNetQualitySample(avgMs, lossPct, jitterMs, ok, health, qualLabel)
	writeJSON(w, 200, map[string]any{
		"health":        health,
		"quality_label": qualLabel,
		"metrics":       metrics,
		"gateway":       gw,
		"target":        "1.1.1.1",
		"dns_servers":   dns,
		"updated":       time.Now().UTC().Format(time.RFC3339),
	})
}

type NetQualitySample struct {
	Timestamp  string  `json:"ts"`
	LatencyMs  float64 `json:"latency_ms"`
	LossPct    int     `json:"loss_pct"`
	JitterMs   float64 `json:"jitter_ms"`
	WifiSignal int     `json:"wifi_signal"`
	WifiRSSI   int     `json:"wifi_rssi_dbm"`
	Online     bool    `json:"online"`
}

var (
	netQualMu     sync.Mutex
	netQualHist   []NetQualitySample
	netQualHealth = "monitoring"
	netQualLabel  = "Medindo..."
)

func recordNetQualitySample(avgMs float64, lossPct int, jitterMs float64, ok bool, health, label string) {
	_, rssi, hasRSSI, staUp := wifiLinkMetrics()
	wifiPct := 0
	if staUp && hasRSSI {
		wifiPct = rssiToPercent(rssi)
	}
	if !ok {
		lossPct = 100
		avgMs = 0
		jitterMs = 0
	}
	s := NetQualitySample{
		Timestamp:  time.Now().UTC().Format(time.RFC3339),
		LatencyMs:  roundTo(avgMs, 1),
		LossPct:    lossPct,
		JitterMs:   roundTo(jitterMs, 1),
		WifiSignal: wifiPct,
		WifiRSSI:   rssi,
		Online:     ok,
	}
	netQualMu.Lock()
	netQualHist = append(netQualHist, s)
	if len(netQualHist) > 24 {
		netQualHist = netQualHist[len(netQualHist)-24:]
	}
	netQualHealth = health
	netQualLabel = label
	netQualMu.Unlock()
}

func sampleNetQualityOnce() {
	out, _ := run(4*time.Second, "ping", "-c", "2", "-W", "1", "1.1.1.1")
	avgMs, lossPct, jitterMs, ok := parsePingStats(out)
	if !ok {
		t0 := time.Now()
		if conn, err := net.DialTimeout("tcp", "1.1.1.1:53", 2*time.Second); err == nil {
			conn.Close()
			avgMs = float64(time.Since(t0).Microseconds()) / 1000.0
			lossPct = 0
			jitterMs = 0
			ok = true
		}
	}
	health := "terrible"
	if ok {
		switch {
		case lossPct >= 30:
			health = "terrible"
		case avgMs < 40 && lossPct == 0:
			health = "best"
		case avgMs < 120 && lossPct < 10:
			health = "good"
		default:
			health = "poor"
		}
	}
	label := map[string]string{"best": "Excelente", "good": "Bom", "poor": "Regular", "terrible": "Offline / Ruim"}[health]
	recordNetQualitySample(avgMs, lossPct, jitterMs, ok, health, label)
}

func startNetQualitySampler() {
	time.Sleep(4 * time.Second)
	for {
		sampleNetQualityOnce()
		time.Sleep(20 * time.Second)
	}
}

func netQualitySnapshot() map[string]any {
	netQualMu.Lock()
	defer netQualMu.Unlock()
	hist := make([]NetQualitySample, len(netQualHist))
	copy(hist, netQualHist)
	var cur any
	if len(hist) > 0 {
		cur = hist[len(hist)-1]
	}
	return map[string]any{
		"health":        netQualHealth,
		"quality_label": netQualLabel,
		"current":       cur,
		"history":       hist,
	}
}

func marshalCompact(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
