package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Wi-Fi manager for PU2PNY-V2 Universal:
// - Persistent primary + 4 backup Wi-Fi profiles (/var/lib/pu2pny/wifi-profiles.json)
// - Fast boot connect: primary -> backup -> automatic recovery AP (PU2PNY-V2)
// - Background watchdog: auto-failover to backup or recovery AP on sustained disconnect
// - Exact panel compatibility for both wizard.html and internet.html

type WifiProfile struct {
	SSID     string `json:"ssid"`
	Label    string `json:"label,omitempty"` // name given by the operator: Casa, Móvel...
	Password string `json:"password,omitempty"`
	BSSID    string `json:"bssid,omitempty"`
	Country  string `json:"country,omitempty"`
}

type WifiProfilesStore struct {
	Primary   *WifiProfile `json:"primary,omitempty"`
	Secondary *WifiProfile `json:"secondary,omitempty"`
	// Networks 3 to 5. Older versions ignore this field and go on with the first two.
	Extra   []*WifiProfile `json:"extra,omitempty"`
	Country string         `json:"country,omitempty"`
}

const wifiSlots = 5 // network 1 is the main one, 2 to 5 are backups

func (st *WifiProfilesStore) slot(n int) **WifiProfile {
	switch {
	case n == 1:
		return &st.Primary
	case n == 2:
		return &st.Secondary
	case n > 2 && n <= wifiSlots:
		for len(st.Extra) < wifiSlots-2 {
			st.Extra = append(st.Extra, nil)
		}
		return &st.Extra[n-3]
	}
	return nil
}

type wifiSaved struct {
	WifiProfile
	slot int
}

// saved lists the networks in the order they are tried.
func (st *WifiProfilesStore) saved() []wifiSaved {
	var out []wifiSaved
	for n := 1; n <= wifiSlots; n++ {
		if p := *st.slot(n); p != nil && strings.TrimSpace(p.SSID) != "" {
			out = append(out, wifiSaved{*p, n})
		}
	}
	return out
}

// nearFirst puts first the networks that are in range, so that a hotspot carried
// elsewhere does not wait for the ones left at home.
func nearFirst(nets []wifiSaved, seen []ScannedNet) []wifiSaved {
	near := map[string]bool{}
	for _, n := range seen {
		near[n.SSID] = true
	}
	out := append([]wifiSaved(nil), nets...)
	sort.SliceStable(out, func(i, j int) bool { return near[out[i].SSID] && !near[out[j].SSID] })
	return out
}

var (
	wifiMu         sync.Mutex
	wifiConnectMu  sync.Mutex
	wifiState      = map[string]any{"state": "idle", "message": ""}
	wifiConnecting bool
)

func cleanWifiLabel(s string) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) > 24 {
		r = r[:24]
	}
	return string(r)
}

func wifiProfilesPath() string { return setupStatePath("wifi-profiles.json") }

func loadWifiProfiles() WifiProfilesStore {
	var st WifiProfilesStore
	if b, err := os.ReadFile(wifiProfilesPath()); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	if st.Country == "" {
		st.Country = "BR"
	}
	return st
}

// wifiConfigured tells a hotspot still in first setup from one that should be online.
func wifiConfigured() bool { return loadWifiProfiles().Primary != nil }

func saveWifiProfiles(st WifiProfilesStore) error {
	if st.Country == "" {
		st.Country = "BR"
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return writeSetupState("wifi-profiles.json", b)
}

func setWifi(state, msg string, extra map[string]any) {
	switch {
	case state == "recovery_ap" && !procAlive("hostapd"):
		netLog("sem Wi-Fi, e a rede própria PU2PNY-V2 não abriu")
	case state != "connecting":
		netLog("%s", msg)
	}
	wifiMu.Lock()
	defer wifiMu.Unlock()
	wifiState = map[string]any{"state": state, "message": msg, "updated": time.Now().UTC().Format(time.RFC3339)}
	for k, v := range extra {
		wifiState[k] = v
	}
}

func getWifi() map[string]any {
	wifiMu.Lock()
	defer wifiMu.Unlock()
	cp := map[string]any{}
	for k, v := range wifiState {
		cp[k] = v
	}
	return cp
}

func wpaEscape(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "\"", "\\\"")
	return s
}

func renderWPAConf(p WifiProfile, country string) string {
	if country == "" {
		country = "BR"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "ctrl_interface=DIR=/var/run/wpa_supplicant\n")
	fmt.Fprintf(&b, "update_config=0\n")
	fmt.Fprintf(&b, "country=%s\n", strings.ToUpper(country))
	fmt.Fprintf(&b, "network={\n")
	fmt.Fprintf(&b, "\tssid=\"%s\"\n", wpaEscape(p.SSID))
	if strings.TrimSpace(p.Password) == "" {
		fmt.Fprintf(&b, "\tkey_mgmt=NONE\n")
	} else {
		fmt.Fprintf(&b, "\tpsk=\"%s\"\n", wpaEscape(p.Password))
		fmt.Fprintf(&b, "\tkey_mgmt=WPA-PSK\n")
	}
	fmt.Fprintf(&b, "\tscan_ssid=1\n")
	fmt.Fprintf(&b, "}\n")
	return b.String()
}

// wifiFailure turns the answer of pu2pny-net into something the person can act on.
// last has the states seen by wpa_supplicant and the networks it heard.
func wifiFailure(out, ssid, last string) string {
	switch {
	case strings.Contains(out, "dhcp_timeout"):
		return "o roteador não deu endereço ao hotspot"
	case strings.Contains(out, "iface_missing"), strings.Contains(out, "link_up"):
		return "o Wi-Fi desta placa não ligou"
	case !strings.Contains(out, "auth_timeout"):
		return out
	case strings.Contains(last, "4WAY_HANDSHAKE"):
		return "a senha não foi aceita"
	}
	nets := parseWPAScan(last)
	if len(nets) == 0 {
		return "nenhuma rede Wi-Fi foi encontrada"
	}
	for _, n := range nets {
		if n.SSID == ssid || strings.Contains(n.SSID, `\x`) { // wpa_cli writes accents as \xNN
			return "o roteador não respondeu"
		}
	}
	return "essa rede não apareceu na busca: confira o nome e se ela é de 2,4 GHz"
}

func connectProfile(p WifiProfile, country string, timeoutSec int) (string, error) {
	if strings.TrimSpace(p.SSID) == "" {
		return "", fmt.Errorf("SSID vazio")
	}
	confPath := filepath.Join("/run/pu2pny", "wpa-active.conf")
	_ = os.MkdirAll("/run/pu2pny", 0o755)
	if err := os.WriteFile(confPath, []byte(renderWPAConf(p, country)), 0o600); err != nil {
		return "", err
	}
	out, err := run(time.Duration(timeoutSec+25)*time.Second, "/usr/local/sbin/pu2pny-net", "connect", confPath, strconv.Itoa(timeoutSec))
	out = strings.TrimSpace(out)
	if err != nil || !strings.HasPrefix(out, "OK:") {
		if out == "" && err != nil {
			out = err.Error()
		}
		return "", fmt.Errorf("%s", wifiFailure(out, p.SSID, readFile("/run/pu2pny/wifi-last.txt")))
	}
	ip := strings.TrimSpace(strings.TrimPrefix(out, "OK:"))
	if ip == "" {
		return "", fmt.Errorf("sem IPv4 via DHCP")
	}
	return ip, nil
}

// bootNetworkManager: fast boot Wi-Fi bring-up:
// 1. Try primary saved Wi-Fi
// 2. If primary fails, try the backups, the ones in range first
// 3. If neither succeeds (or none saved), start recovery AP PU2PNY-V2
// 4. Periodically watch Wi-Fi health and failover/recover automatically
func bootNetworkManager() {
	trySavedOrAP := func(isBoot bool) {
		wifiConnectMu.Lock()
		defer wifiConnectMu.Unlock()
		st := loadWifiProfiles()
		nets := st.saved()
		rounds := 1
		if isBoot && len(nets) > 0 {
			// After a power outage, routers often take 1-3 minutes longer than the Pi.
			// Stay in STA-only mode to avoid AP<->STA toggling that can wedge brcmfmac.
			rounds = 6
		}
		began := time.Now()
		for round := 1; round <= rounds; round++ {
			if round > 1 && time.Since(began) > 4*time.Minute {
				break // with many networks saved, the own network must not take longer to open
			}
			order := nets
			if len(nets) > 1 && !procAlive("hostapd") {
				_, _ = run(3*time.Second, "ip", "link", "set", apIface, "up")
				if seen, saved, _ := scanNetworks(false); !saved {
					order = nearFirst(nets, seen)
				}
			}
			for _, n := range order {
				timeout, role := 20, "secondary"
				if n.slot == 1 {
					role = "primary"
					if isBoot {
						timeout = 25
					}
				}
				setWifi("connecting", fmt.Sprintf("Conectando à rede Wi-Fi %d, %s (tentativa %d/%d)...", n.slot, n.SSID, round, rounds), nil)
				if ip, err := connectProfile(n.WifiProfile, st.Country, timeout); err == nil {
					kickMDNS()
					setWifi("connected", "Conectado a "+n.SSID+" (IP "+ip+"). Acesse http://"+mdnsHost(), map[string]any{"ssid": n.SSID, "ip": ip, "role": role, "slot": n.slot})
					return
				}
			}
			if round < rounds {
				time.Sleep(5 * time.Second)
			}
		}
		if ownNetworkOff() {
			_, _ = run(20*time.Second, "/usr/local/sbin/pu2pny-ap", "stop")
			setWifi("cable", "Hotspot na rede pelo cabo. A rede própria PU2PNY-V2 fica desligada.", nil)
			return
		}
		if !procAlive("hostapd") {
			_, _ = run(45*time.Second, "/usr/local/sbin/pu2pny-ap", "start")
		}
		setWifi("recovery_ap", "AP de recuperação PU2PNY-V2 ativo em http://10.43.0.1 (ou http://pu2pny-v2.local).", nil)
	}

	netLog("ligado, versão %s", currentVersion())
	trySavedOrAP(true)

	var gw gatewayWatch
	// Watchdog: ALWAYS guarantee either STA+IP or recovery AP hostapd is running!
	lostCount := 0
	noRouteCount := 0
	for {
		time.Sleep(15 * time.Second)
		wifiMu.Lock()
		busy := wifiConnecting
		wifiMu.Unlock()
		if busy {
			lostCount = 0
			noRouteCount = 0
			continue
		}
		st := loadWifiProfiles()
		hasSaved := len(st.saved()) > 0
		_, _, _, staUp := wifiLinkMetrics()
		apActive := procAlive("hostapd")
		if ownNetworkOff() {
			if apActive {
				if time.Now().Unix()-lastAPUse.Load() > 60 { // nobody is setting it up over there
					_, _ = run(20*time.Second, "/usr/local/sbin/pu2pny-ap", "stop")
					setWifi("cable", "Hotspot na rede pelo cabo. A rede própria PU2PNY-V2 fica desligada.", nil)
				}
				continue
			}
			if !hasSaved {
				continue
			}
			if !staUp { // the cable already does the job: try the saved Wi-Fi without hurry
				if lostCount++; lostCount >= 20 {
					lostCount = 0
					trySavedOrAP(false)
				}
				continue
			}
		}
		if !hasSaved {
			if !apActive {
				_, _ = run(45*time.Second, "/usr/local/sbin/pu2pny-ap", "start")
			}
			continue
		}
		if staUp && len(ipv4Of(apIface)) > 0 {
			lostCount = 0
			if gatewayOf(readFile("/proc/net/route"), apIface) == "" && len(ipv4Of("eth0")) == 0 {
				noRouteCount++
				if noRouteCount >= 3 {
					noRouteCount = 0
					netLog("Wi-Fi com IP, mas sem rota padrão: reconectando")
					trySavedOrAP(false)
				}
				continue
			}
			noRouteCount = 0
			if gw.dead() {
				netLog("Wi-Fi associado, mas sem tráfego com o roteador: reconectando")
				trySavedOrAP(false)
			}
			continue
		}
		noRouteCount = 0
		if apActive {
			// Recovery AP is active; retry saved Wi-Fi every ~90s when nobody is actively using the panel
			if time.Now().Unix()-lastPanelUse.Load() <= 60 {
				lostCount = 0
				continue
			}
			lostCount++
			if lostCount >= 6 {
				lostCount = 0
				trySavedOrAP(false)
			}
			continue
		}
		// Neither STA+IP nor AP is up -> recover immediately after 2 checks (30s)
		lostCount++
		if lostCount >= 2 {
			lostCount = 0
			trySavedOrAP(false)
		}
	}
}

var lastAPUse atomic.Int64

// ownNetworkOff: with the cable working, the open network PU2PNY-V2 is only an extra door.
// It stays on until the first setup ends, and returns when the cable stops working.
func ownNetworkOff() bool {
	return setupIsComplete() && cableWorks(readTrim("/sys/class/net/eth0/carrier"), ipv4Of("eth0"), gatewayOf(readFile("/proc/net/route"), "eth0"))
}

func cableWorks(carrier string, ips []string, gateway string) bool {
	return carrier == "1" && gateway != "" && len(ips) > 0
}

// ---- Wi-Fi scan parsing (returns rich signal/channel/BSSID + state:"ready") ----

var (
	bssHeaderRe = regexp.MustCompile(`^BSS ([0-9a-fA-F:]{17})`)
	freqRe      = regexp.MustCompile(`freq:\s*(\d+)`)
	sigRe       = regexp.MustCompile(`signal:\s*(-?\d+(?:\.\d+)?)`)
	ssidRe      = regexp.MustCompile(`SSID:\s*(.+)$`)
)

func freqToChannel(mhz int) int {
	if mhz == 2484 {
		return 14
	}
	if mhz >= 2412 && mhz <= 2472 {
		return (mhz - 2407) / 5
	}
	if mhz >= 5180 && mhz <= 5825 {
		return (mhz - 5000) / 5
	}
	return 0
}

type ScannedNet struct {
	SSID    string `json:"ssid"`
	BSSID   string `json:"bssid,omitempty"`
	Signal  int    `json:"signal"`
	RSSIdBm int    `json:"rssi_dbm"`
	Channel int    `json:"channel,omitempty"`
}

func parseIWScan(out string) []ScannedNet {
	bySSID := map[string]ScannedNet{}
	var cur ScannedNet
	flush := func() {
		if cur.SSID == "" {
			return
		}
		if prev, ok := bySSID[cur.SSID]; !ok || cur.Signal > prev.Signal {
			bySSID[cur.SSID] = cur
		}
	}
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		if m := bssHeaderRe.FindStringSubmatch(line); m != nil {
			flush()
			cur = ScannedNet{BSSID: strings.ToUpper(m[1]), RSSIdBm: -80, Signal: 30}
			continue
		}
		if m := freqRe.FindStringSubmatch(line); m != nil {
			if f, err := strconv.Atoi(m[1]); err == nil {
				cur.Channel = freqToChannel(f)
			}
		}
		if m := sigRe.FindStringSubmatch(line); m != nil {
			if v, err := strconv.ParseFloat(m[1], 64); err == nil {
				cur.RSSIdBm = int(roundTo(v, 0))
				cur.Signal = rssiToPercent(cur.RSSIdBm)
			}
		}
		if m := ssidRe.FindStringSubmatch(line); m != nil {
			s := strings.TrimSpace(m[1])
			if s != "" && !strings.HasPrefix(s, "\\x00") {
				cur.SSID = s
			}
		}
	}
	flush()
	nets := make([]ScannedNet, 0, len(bySSID))
	for _, n := range bySSID {
		nets = append(nets, n)
	}
	sort.Slice(nets, func(i, j int) bool {
		if nets[i].Signal != nets[j].Signal {
			return nets[i].Signal > nets[j].Signal
		}
		return nets[i].SSID < nets[j].SSID
	})
	return nets
}

// wifiScanFile keeps the last list seen. pu2pny-ap fills it before opening the own network,
// because the Wi-Fi chips of the Orange Pi cannot search while they are an access point.
var (
	wifiScanFile = "/run/pu2pny/wifi-scan.txt"
	boardEnvFile = "/run/pu2pny/board.env"
	sysNetDir    = "/sys/class/net"
	iwScan       = func(args ...string) (string, error) {
		return run(14*time.Second, "iw", append([]string{"dev", apIface, "scan"}, args...)...)
	}
	wpaScanResults = func() string {
		out, _ := run(3*time.Second, "wpa_cli", "-i", apIface, "scan_results")
		return out
	}
)

// scansAsAP: the Broadcom chip (Raspberry, NanoPi) searches with the own network open.
func scansAsAP() bool {
	for _, line := range strings.Split(readFile(boardEnvFile), "\n") {
		if strings.HasPrefix(line, "PU2PNY_WIFI_MODS=") {
			return strings.Contains(line, "brcmfmac")
		}
	}
	return true
}

// parseWPAScan reads "bssid / frequency / signal level / flags / ssid" from wpa_cli.
func parseWPAScan(out string) []ScannedNet {
	best := map[string]ScannedNet{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.SplitN(line, "\t", 5)
		if len(f) != 5 || strings.TrimSpace(f[4]) == "" {
			continue
		}
		mhz, err1 := strconv.Atoi(f[1])
		dbm, err2 := strconv.Atoi(f[2])
		if err1 != nil || err2 != nil {
			continue
		}
		n := ScannedNet{SSID: strings.TrimSpace(f[4]), BSSID: f[0], RSSIdBm: dbm, Signal: max(0, min(100, 2*(dbm+100))), Channel: freqToChannel(mhz)}
		if old, ok := best[n.SSID]; !ok || n.Signal > old.Signal {
			best[n.SSID] = n
		}
	}
	nets := make([]ScannedNet, 0, len(best))
	for _, n := range best {
		nets = append(nets, n)
	}
	sort.Slice(nets, func(i, j int) bool {
		return nets[i].Signal > nets[j].Signal || nets[i].Signal == nets[j].Signal && nets[i].SSID < nets[j].SSID
	})
	return nets
}

// scanNetworks searches now and, when the chip cannot, returns the last list (saved=true).
func scanNetworks(ap bool) (nets []ScannedNet, saved bool, err error) {
	keep := func(out string, e error) bool {
		if e != nil {
			err = e
			return false
		}
		if nets = parseIWScan(out); len(nets) == 0 {
			return false
		}
		_ = os.WriteFile(wifiScanFile, []byte(out), 0o600)
		return true
	}
	tries := [][]string{nil, {"ap-force"}} // ap-force works on brcmfmac while hostapd is running
	if !scansAsAP() {
		if tries = [][]string{nil, nil}; ap { // the first search after power-on may come empty
			tries = [][]string{{"ap-force"}}
		}
	}
	for i, args := range tries {
		if i > 0 && !scansAsAP() {
			time.Sleep(time.Second)
		}
		if keep(iwScan(args...)) {
			return nets, false, nil
		}
	}
	if !ap { // connected or connecting: wpa_supplicant may be using the radio, and has its own list
		if nets = parseWPAScan(wpaScanResults()); len(nets) > 0 {
			return nets, false, nil
		}
	}
	if nets = parseIWScan(readFile(wifiScanFile)); len(nets) > 0 {
		return nets, true, nil
	}
	return nets, false, err
}

func wifiScanHandler(w http.ResponseWriter, r *http.Request) {
	fail := func(msg string) {
		writeJSON(w, 200, map[string]any{"ok": false, "state": "ready", "manual": true, "message": msg, "error": msg, "networks": []any{}})
	}
	if _, err := os.Stat(filepath.Join(sysNetDir, apIface)); err != nil {
		netLog("busca de Wi-Fi: a placa não mostrou nenhum Wi-Fi (%s)", apIface)
		fail("O Wi-Fi desta placa não ligou. Use o cabo de rede e envie o relatório do Expert.")
		return
	}
	ap := procAlive("hostapd")
	if !ap {
		_, _ = run(3*time.Second, "ip", "link", "set", apIface, "up") // off while on the cable
	}
	nets, saved, err := scanNetworks(ap)
	if len(nets) == 0 && err != nil {
		netLog("busca de Wi-Fi falhou: %v", err)
		fail("Não consegui buscar as redes agora. Digite o nome da rede.")
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "state": "ready", "networks": nets, "saved": saved})
}

func wifiConnectHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	if !requireOrigin(w, r) {
		return
	}
	var in struct {
		SSID     string `json:"ssid"`
		Password string `json:"password"`
		BSSID    string `json:"bssid"`
		Country  string `json:"country"`
		Label    string `json:"label"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil || strings.TrimSpace(in.SSID) == "" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "informe o nome da rede (SSID)"})
		return
	}
	wifiMu.Lock()
	if wifiConnecting {
		wifiMu.Unlock()
		writeJSON(w, 409, map[string]any{"ok": false, "error": "já existe uma troca de rede Wi-Fi em andamento"})
		return
	}
	wifiConnecting = true
	wifiMu.Unlock()

	ssid := strings.TrimSpace(in.SSID)
	prof := WifiProfile{SSID: ssid, Password: in.Password, BSSID: strings.TrimSpace(in.BSSID), Country: strings.TrimSpace(in.Country), Label: cleanWifiLabel(in.Label)}
	if old := loadWifiProfiles().Primary; prof.Label == "" && old != nil && old.SSID == ssid {
		prof.Label = old.Label
	}
	setWifi("connecting", "Conectando a "+ssid+"... Se falhar, o AP PU2PNY-V2 retorna automaticamente.", nil)
	go joinNetworkTransactional(prof)

	writeJSON(w, 202, map[string]any{
		"ok":          true,
		"state":       "connecting",
		"eta_seconds": 30,
		"resume_urls": resumeNames(),
		"message":     "O hotspot vai desconectar do AP PU2PNY-V2 e conectar na rede " + ssid + ". Reconecte seu dispositivo à sua rede Wi-Fi e aguarde o retorno automático em http://pu2pny-v2.local (se falhar, o AP PU2PNY-V2 volta automaticamente).",
	})
}

func joinNetworkTransactional(newProf WifiProfile) {
	defer func() {
		wifiMu.Lock()
		wifiConnecting = false
		wifiMu.Unlock()
	}()
	wifiConnectMu.Lock()
	defer wifiConnectMu.Unlock()

	// Allow HTTP 202 response to reach the client before dropping the AP
	time.Sleep(1500 * time.Millisecond)

	st := loadWifiProfiles()
	prevPrimary := st.Primary
	country := newProf.Country
	if country == "" {
		country = st.Country
	}

	if ip, err := connectProfile(newProf, country, 24); err == nil {
		kickMDNS()
		st.Primary = &newProf
		st.Country = country
		_ = saveWifiProfiles(st)
		cleanIP := strings.Split(ip, "/")[0]
		resumeURLs := resumeNames()
		if cleanIP != "" {
			resumeURLs = append(resumeURLs, "http://"+cleanIP)
		}
		setWifi("connected", "Conectado a "+newProf.SSID+" (IP "+cleanIP+"). Abrindo configuração de protocolos...", map[string]any{
			"ssid":        newProf.SSID,
			"ip":          cleanIP,
			"resume_urls": resumeURLs,
		})
		// Auto-download fresh public hostfiles in the background as soon as Wi-Fi connects
		go func() {
			if _, statErr := os.Stat(filepath.Join(hostsDataDir(), ".updated")); statErr != nil {
				time.Sleep(2 * time.Second)
				syncHostsOnce(false)
			}
		}()
		return
	} else {
		// Transactional rollback: try previous primary, then backup, then recovery AP
		if prevPrimary != nil && prevPrimary.SSID != "" && prevPrimary.SSID != newProf.SSID {
			if ip, rerr := connectProfile(*prevPrimary, country, 18); rerr == nil {
				cleanIP := strings.Split(ip, "/")[0]
				setWifi("error", "Falha em "+newProf.SSID+" ("+err.Error()+"). Rede anterior "+prevPrimary.SSID+" restaurada (IP "+cleanIP+").", map[string]any{
					"ssid": prevPrimary.SSID, "ip": cleanIP, "failed_reason": err.Error(),
				})
				return
			}
		}
		for _, n := range st.saved() {
			if n.slot == 1 || n.SSID == newProf.SSID {
				continue
			}
			if ip, rerr := connectProfile(n.WifiProfile, country, 18); rerr == nil {
				cleanIP := strings.Split(ip, "/")[0]
				setWifi("error", "Falha em "+newProf.SSID+" ("+err.Error()+"). Rede backup "+n.SSID+" ativada (IP "+cleanIP+").", map[string]any{
					"ssid": n.SSID, "ip": cleanIP, "failed_reason": err.Error(),
				})
				return
			}
		}
		_, _ = run(45*time.Second, "/usr/local/sbin/pu2pny-ap", "start")
		setWifi("recovery_ap", "Não foi possível conectar a "+newProf.SSID+" ("+err.Error()+"). O AP PU2PNY-V2 foi restaurado.", map[string]any{
			"failed_reason": err.Error(),
		})
	}
}

func wifiStatusHandler(w http.ResponseWriter, r *http.Request) {
	st := getWifi()
	if st["state"] == "connected" {
		if _, ok := st["resume_urls"]; !ok {
			urls := resumeNames()
			if ip, ok := st["ip"].(string); ok && ip != "" {
				urls = append(urls, "http://"+strings.Split(ip, "/")[0])
			}
			st["resume_urls"] = urls
		}
	}
	writeJSON(w, 200, st)
}

func wifiProfilesHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		st := loadWifiProfiles()
		activeSSID, _, _, _ := wifiLinkMetrics()
		resp := map[string]any{
			"active_ssid": activeSSID,
			"country":     st.Country,
			"ap_active":   procAlive("hostapd"),
			"slots":       wifiSlots,
		}
		nets := []any{}
		for _, n := range st.saved() {
			nets = append(nets, map[string]any{"slot": n.slot, "ssid": n.SSID, "label": n.Label})
		}
		resp["networks"] = nets
		if st.Primary != nil && st.Primary.SSID != "" {
			resp["primary"] = map[string]any{"ssid": st.Primary.SSID, "label": st.Primary.Label, "bssid": st.Primary.BSSID, "saved": true}
		}
		if st.Secondary != nil && st.Secondary.SSID != "" {
			resp["secondary"] = map[string]any{"ssid": st.Secondary.SSID, "label": st.Secondary.Label, "bssid": st.Secondary.BSSID, "saved": true}
		}
		writeJSON(w, 200, resp)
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
		SSID     string `json:"ssid"`
		Password string `json:"password"`
		BSSID    string `json:"bssid"`
		Label    string `json:"label"`
		Slot     int    `json:"slot"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "pedido inválido"})
		return
	}
	st := loadWifiProfiles()
	if in.Slot == 0 && in.Action != "set-label" {
		in.Slot = 2 // pages of older versions only know the network 2
	}
	switch in.Action {
	case "save-secondary", "remove-secondary", "switch", "save-backup", "remove-backup":
		if in.Slot < 2 || in.Slot > wifiSlots {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "pedido inválido"})
			return
		}
	}
	switch in.Action {
	case "set-label":
		var p *WifiProfile
		if at := st.slot(in.Slot); at != nil {
			p = *at
		}
		if p == nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "configure a rede antes de dar um nome"})
			return
		}
		p.Label = cleanWifiLabel(in.Label)
		if err := saveWifiProfiles(st); err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": "falha ao salvar o nome da rede"})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "label": p.Label, "message": "Nome da rede salvo."})

	case "save-secondary", "save-backup":
		ssid := strings.TrimSpace(in.SSID)
		if ssid == "" {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "informe o nome da rede (SSID)"})
			return
		}
		*st.slot(in.Slot) = &WifiProfile{SSID: ssid, Password: in.Password, BSSID: strings.TrimSpace(in.BSSID), Label: cleanWifiLabel(in.Label)}
		if err := saveWifiProfiles(st); err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": "falha ao salvar a rede Wi-Fi"})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "message": fmt.Sprintf("Rede Wi-Fi %d salva: %s.", in.Slot, ssid)})

	case "remove-secondary", "remove-backup":
		*st.slot(in.Slot) = nil
		if err := saveWifiProfiles(st); err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": "falha ao remover a rede Wi-Fi"})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "message": fmt.Sprintf("Rede Wi-Fi %d removida.", in.Slot)})

	case "switch":
		at := st.slot(in.Slot)
		if *at == nil || strings.TrimSpace((*at).SSID) == "" {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "esta rede Wi-Fi não está configurada"})
			return
		}
		newPrimary := **at
		*at, st.Primary = st.Primary, &newPrimary
		if err := saveWifiProfiles(st); err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": "falha ao salvar troca de redes"})
			return
		}
		go joinNetworkTransactional(newPrimary)
		writeJSON(w, 202, map[string]any{"ok": true, "message": "Conectando em " + newPrimary.SSID + "..."})

	case "auto-select":
		// Verify current link or failover to backup if primary is offline
		_, _, _, staUp := wifiLinkMetrics()
		if staUp && len(ipv4Of(apIface)) > 0 {
			writeJSON(w, 200, map[string]any{"ok": true, "message": "Rede Wi-Fi já conectada."})
			return
		}
		if nets := st.saved(); len(nets) > 0 {
			go joinNetworkTransactional(nets[0].WifiProfile)
		}
		writeJSON(w, 202, map[string]any{"ok": true, "message": "Seleção automática de Wi-Fi iniciada."})

	default:
		writeJSON(w, 400, map[string]any{"ok": false, "error": "ação Wi-Fi inválida"})
	}
}

// resumeNames are the names under which the panel may be found after a change of network.
func resumeNames() []string {
	out := []string{}
	for _, h := range append([]string{mdnsHost()}, mdnsHosts...) {
		if u := "http://" + h; len(out) == 0 || out[0] != u {
			out = append(out, u)
		}
	}
	return out
}
