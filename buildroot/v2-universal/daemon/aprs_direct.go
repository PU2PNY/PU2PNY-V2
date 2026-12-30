package main

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// APRS/DPRS (backed by 2pny-aprs helper) and Direct/P2P call/group management.

var aprsDestRx = regexp.MustCompile(`^[A-Z0-9]{1,6}(?:-[0-9]{1,2})?$`)

func aprsSettingsPath() string { return setupStatePath("aprs-settings.json") }
func aprsOutboxDir() string    { return filepath.Join(setupDataDir, "aprs-outbox") }

// normalizeAPRS validates what the panel sent. The panel names the fields comment/symbol,
// but the 2pny-aprs helper reads aprs_comment/aprs_symbol, so both are kept in step.
func normalizeAPRS(m map[string]any) error {
	for k, limit := range map[string]float64{"latitude": 90, "longitude": 180} {
		v, ok := m[k]
		if !ok {
			continue
		}
		txt := strings.ReplaceAll(strings.TrimSpace(fmt.Sprint(v)), ",", ".")
		if v == nil || txt == "" {
			delete(m, k)
			continue
		}
		f, err := strconv.ParseFloat(txt, 64)
		if err != nil || f < -limit || f > limit {
			return fmt.Errorf("%s inválida; use o formato -23.5505", k)
		}
		m[k] = f
	}
	if on, _ := m["position_enabled"].(bool); on && (m["latitude"] == nil || m["longitude"] == nil) {
		return fmt.Errorf("informe latitude e longitude para enviar a posição")
	}
	intField := func(k string, def, lo, hi int) error {
		txt := strings.TrimSpace(fmt.Sprint(m[k]))
		if m[k] == nil || txt == "" {
			m[k] = def
			return nil
		}
		n, err := strconv.Atoi(txt)
		if err != nil || n < lo || n > hi {
			return fmt.Errorf("%s deve ser um número de %d a %d", k, lo, hi)
		}
		m[k] = n
		return nil
	}
	if err := intField("ssid", 10, 0, 99); err != nil {
		return err
	}
	if err := intField("port", 14580, 1, 65535); err != nil {
		return err
	}
	if err := intField("beacon_interval_min", 30, 10, 240); err != nil {
		return err
	}
	if err := intField("map_range_km", 50, 10, 300); err != nil {
		return err
	}
	delete(m, "passcode") // the helper computes it from the callsign
	for _, k := range []string{"comment", "symbol"} {
		if v, ok := m[k]; ok && v != nil {
			m["aprs_"+k] = v
		}
	}
	return nil
}

func aprsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		settings := map[string]any{
			"enabled":             false,
			"ssid":                "10",
			"server":              "rotate.aprs2.net",
			"port":                14580,
			"position_enabled":    false,
			"beacon_interval_min": 30,
			"symbol":              "/-",
			"map_range_km":        50,
			"comment":             "PU2PNY-V2 Hotspot",
		}
		if b, err := os.ReadFile(aprsSettingsPath()); err == nil {
			_ = json.Unmarshal(b, &settings)
		}
		delete(settings, "passcode")
		status := map[string]any{"connected": false, "state": "idle", "messages": []any{}, "unread": 0}
		if b, err := os.ReadFile("/run/2pny/aprs-status.json"); err == nil {
			_ = json.Unmarshal(b, &status)
		}
		if b, err := os.ReadFile(setupStatePath("aprs-messages.json")); err == nil {
			var store map[string]any
			if json.Unmarshal(b, &store) == nil {
				if msgs, ok := store["messages"]; ok {
					status["messages"] = msgs
				}
				if u, ok := store["unread"]; ok {
					status["unread"] = u
				}
			}
		}
		c := loadConfig()
		mapCall := nonEmpty(fmt.Sprint(settings["callsign"]), c.Callsign)
		if mapCall == "<nil>" || mapCall == "" {
			mapCall = "PU2PNY"
		}
		ssidStr := strings.TrimSpace(fmt.Sprint(settings["ssid"]))
		fullCall := mapCall
		if ssidStr != "" && ssidStr != "0" && ssidStr != "<nil>" && !strings.Contains(mapCall, "-") {
			fullCall = mapCall + "-" + ssidStr
		}
		writeJSON(w, 200, map[string]any{
			"ok":          true,
			"settings":    settings,
			"status":      status,
			"map_call":    fullCall,
			"aprs_fi_url": "https://aprs.fi/#!call=" + fullCall,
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
	var in map[string]any
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&in) != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "configuração APRS inválida"})
		return
	}
	cur := map[string]any{}
	if b, err := os.ReadFile(aprsSettingsPath()); err == nil {
		_ = json.Unmarshal(b, &cur)
	}
	for k, v := range in {
		cur[k] = v
	}
	if c := loadConfig(); c.Callsign != "" {
		cur["callsign"] = c.Callsign
	}
	if err := normalizeAPRS(cur); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	b, _ := json.MarshalIndent(cur, "", "  ")
	if err := writeSetupState("aprs-settings.json", b); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "falha ao salvar configurações APRS"})
		return
	}
	_ = os.MkdirAll(mmdvmDir, 0o755)
	if en, _ := cur["enabled"].(bool); en {
		touchFlag("enable.aprs")
	} else {
		_ = os.Remove(filepath.Join(mmdvmDir, "enable.aprs"))
	}
	// Only the APRS helper restarts; the radio keeps running.
	go func() { _, _ = run(10*time.Second, "/usr/local/sbin/pu2pny-radio", "aprs") }()
	writeJSON(w, 200, map[string]any{"ok": true, "settings": cur, "message": "Configuração APRS salva."})
}

func aprsMessageHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", http.StatusMethodNotAllowed)
		return
	}
	if !requireOrigin(w, r) {
		return
	}
	var in struct {
		To   string `json:"to"`
		Text string `json:"text"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "pedido inválido"})
		return
	}
	to := strings.ToUpper(strings.TrimSpace(in.To))
	text := strings.TrimSpace(in.Text)
	if !aprsDestRx.MatchString(to) {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "destinatário APRS inválido"})
		return
	}
	if text == "" || len(text) > 60 {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "mensagem deve ter entre 1 e 60 caracteres"})
		return
	}
	if err := os.MkdirAll(aprsOutboxDir(), 0o755); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "falha ao criar fila APRS"})
		return
	}
	id := fmt.Sprintf("%05d", time.Now().UnixNano()%100000)
	item := map[string]any{"to": to, "text": text, "id": id, "queued_at": time.Now().UTC().Format(time.RFC3339)}
	b, _ := json.Marshal(item)
	fname := filepath.Join(aprsOutboxDir(), fmt.Sprintf("%d-%s.json", time.Now().UnixNano(), id))
	if err := os.WriteFile(fname, b, 0o600); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "falha ao enfileirar mensagem APRS"})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "id": id, "message": "Mensagem APRS enfileirada para " + to + "."})
}

type aprsStation struct {
	Call    string       `json:"call"`
	Lat     float64      `json:"lat"`
	Lon     float64      `json:"lon"`
	Sym     string       `json:"sym"`
	Comment string       `json:"comment,omitempty"`
	Speed   int          `json:"speed,omitempty"`
	Course  int          `json:"course,omitempty"`
	At      int64        `json:"at"`
	Via     []string     `json:"via,omitempty"`   // who heard it by radio, until the internet
	Trail   [][2]float64 `json:"trail,omitempty"` // where it passed
	Hops    [][3]any     `json:"hops,omitempty"`  // Via with the known places: name, lat, lon
}

type aprsArea struct {
	N  float64 `json:"n"`
	W  float64 `json:"w"`
	S  float64 `json:"s"`
	E  float64 `json:"e"`
	At int64   `json:"at"`
}

const aprsMaxShown = 600 // the most recent ones; more than that only slows the page

var (
	aprsViewPath = envOr("PU2PNY_APRS_VIEW", "/run/2pny/aprs-view.json")
	aprsViewMu   sync.Mutex
	aprsView     aprsArea
)

func parseAprsArea(q url.Values) (aprsArea, bool) {
	var a aprsArea
	for k, p := range map[string]*float64{"n": &a.N, "w": &a.W, "s": &a.S, "e": &a.E} {
		f, err := strconv.ParseFloat(q.Get(k), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return a, false
		}
		*p = f
	}
	a.N, a.S = math.Min(a.N, 85), math.Max(a.S, -85)
	a.E, a.W = math.Min(a.E, 180), math.Max(a.W, -180)
	return a, a.S < a.N && a.W < a.E
}

// noteAprsView tells the 2pny-aprs helper which area is on the screen, so that the network
// sends it. A little more than the screen is asked, to not change at each small move.
func noteAprsView(a aprsArea) {
	aprsViewMu.Lock()
	defer aprsViewMu.Unlock()
	now := time.Now().Unix()
	v := aprsView
	h, w := (a.N-a.S)*.25, (a.E-a.W)*.25
	inside := a.N <= v.N && a.S >= v.S && a.E <= v.E && a.W >= v.W && (v.N-v.S) < 3*(a.N-a.S)
	if inside && now-v.At < 15 && now >= v.At {
		return
	}
	if !inside {
		v = aprsArea{N: math.Min(a.N+h, 85), S: math.Max(a.S-h, -85), E: math.Min(a.E+w, 180), W: math.Max(a.W-w, -180)}
	}
	v.At = now
	b, _ := json.Marshal(v)
	tmp := aprsViewPath + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil && os.Rename(tmp, aprsViewPath) == nil {
		aprsView = v
	}
}

// aprsStationsHandler gives the stations heard, which the 2pny-aprs helper receives from
// the APRS network and keeps only in the memory. With n, w, s and e, only that area.
func aprsStationsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET", http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		Listening bool          `json:"listening"`
		Stations  []aprsStation `json:"stations"`
	}
	if b, err := os.ReadFile(aprsStationsPath); err == nil {
		_ = json.Unmarshal(b, &in)
	}
	area, ok := parseAprsArea(r.URL.Query())
	if ok {
		noteAprsView(area)
	}
	at := make(map[string]int, len(in.Stations))
	for i := range in.Stations {
		at[in.Stations[i].Call] = i
	}
	out := []aprsStation{}
	total := 0
	for i := len(in.Stations) - 1; i >= 0; i-- { // the helper writes the most recent at the end
		s := in.Stations[i]
		if ok && (s.Lat > area.N || s.Lat < area.S || s.Lon > area.E || s.Lon < area.W) {
			continue
		}
		if total++; len(out) >= aprsMaxShown {
			continue
		}
		for _, c := range s.Via {
			if k, known := at[c]; known {
				s.Hops = append(s.Hops, [3]any{c, in.Stations[k].Lat, in.Stations[k].Lon})
			}
		}
		out = append(out, s)
	}
	writeJSON(w, 200, map[string]any{"ok": true, "listening": in.Listening, "stations": out, "total": total, "now": time.Now().Unix()})
}

var aprsStationsPath = envOr("PU2PNY_APRS_STATIONS", "/run/2pny/aprs-stations.json")
