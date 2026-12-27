package main

import (
	"encoding/json"
	"fmt"
	"net/http"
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
			"enabled":            false,
			"ssid":               "10",
			"server":             "rotate.aprs2.net",
			"port":               14580,
			"position_enabled":   false,
			"beacon_interval_min": 30,
			"symbol":             "/-",
			"comment":            "PU2PNY-V2 Hotspot",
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

// ---- Direct / P2P state & group manager (saves & restores previous link) ---

type DirectGroup struct {
	Name    string   `json:"name"`
	Secret  string   `json:"secret,omitempty"`
	Members []string `json:"members"`
}

type DirectStore struct {
	State         string        `json:"state"` // idle, calling, active
	ActivePeer    string        `json:"active_peer,omitempty"`
	ActiveGroup   string        `json:"active_group,omitempty"`
	SavedProtocol string        `json:"saved_protocol,omitempty"`
	SavedServer   string        `json:"saved_server,omitempty"`
	AutoAccept    bool          `json:"auto_accept"`
	Peers         []string      `json:"peers"`
	Groups        []DirectGroup `json:"groups"`
	Updated       string        `json:"updated,omitempty"`
}

var directMu sync.Mutex

func loadDirectStore() DirectStore {
	d := DirectStore{State: "idle", Peers: []string{}, Groups: []DirectGroup{}}
	if b, err := os.ReadFile(setupStatePath("direct.json")); err == nil {
		_ = json.Unmarshal(b, &d)
	}
	if d.State == "" {
		d.State = "idle"
	}
	if d.Peers == nil {
		d.Peers = []string{}
	}
	if d.Groups == nil {
		d.Groups = []DirectGroup{}
	}
	return d
}

func saveDirectStore(d DirectStore) error {
	d.Updated = time.Now().UTC().Format(time.RFC3339)
	b, _ := json.MarshalIndent(d, "", "  ")
	return writeSetupState("direct.json", b)
}

func directHandler(w http.ResponseWriter, r *http.Request) {
	directMu.Lock()
	d := loadDirectStore()
	directMu.Unlock()
	ip := ""
	if ip4 := activePrimaryIPv4(); ip4 != nil {
		ip = ip4.String()
	}
	c := loadConfig()

	// Build real-time active speaker + connected peers list from live MQTT & Direct session state
	var activeSpeaker map[string]any
	snap := liveSnapshot()
	if act, ok := snap["active"].(LiveEvent); ok && act.Callsign != "" {
		activeSpeaker = map[string]any{
			"callsign":   act.Callsign,
			"name":       act.Name,
			"photo_url":  act.PhotoURL,
			"direction":  act.Direction,
			"mode":       act.Mode,
			"target":     act.Target,
			"started_at": act.Timestamp,
		}
	}
	connected := []map[string]any{}
	seenPeer := map[string]bool{}
	addPeer := func(cs, role, status string) {
		cs = strings.ToUpper(strings.TrimSpace(cs))
		if cs == "" || seenPeer[cs] {
			return
		}
		seenPeer[cs] = true
		talking := activeSpeaker != nil && strings.EqualFold(fmt.Sprint(activeSpeaker["callsign"]), cs)
		if talking {
			status = "talking"
		}
		row := map[string]any{"callsign": cs, "role": role, "status": status, "talking": talking}
		if prof := getCachedOperator(cs); prof != nil {
			row["name"] = prof.Name
			row["photo_url"] = prof.PhotoURL
			row["city"] = prof.City
			row["country_code"] = prof.CountryCode
		}
		connected = append(connected, row)
	}
	if c.Callsign != "" {
		addPeer(c.Callsign, "local", "online")
	}
	if d.ActivePeer != "" {
		st := "connected"
		if d.State == "calling" {
			st = "calling"
		}
		addPeer(d.ActivePeer, "peer", st)
	}
	if d.ActiveGroup != "" {
		for _, g := range d.Groups {
			if strings.EqualFold(g.Name, d.ActiveGroup) {
				for _, m := range g.Members {
					addPeer(m, "group", "connected")
				}
			}
		}
	}
	for _, p := range d.Peers {
		addPeer(p, "peer", "ready")
	}

	writeJSON(w, 200, map[string]any{
		"ok":              true,
		"state":           d.State,
		"active_peer":     d.ActivePeer,
		"active_group":    d.ActiveGroup,
		"active_speaker":  activeSpeaker,
		"connected_peers": connected,
		"auto_accept":     d.AutoAccept,
		"peers":           d.Peers,
		"groups":          d.Groups,
		"local_ip":        ip,
		"cgnat_note":      "Conexão direta funciona em LAN, IPv6 ou porta UDP acessível; atrás de CGNAT sem encaminhamento, o caminho direto pode ser bloqueado.",
	})
}

func directCallHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", http.StatusMethodNotAllowed)
		return
	}
	if !requireOrigin(w, r) {
		return
	}
	var in struct {
		Peer  string `json:"peer"`
		Group string `json:"group"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "pedido Direct inválido"})
		return
	}
	peer := strings.ToUpper(strings.TrimSpace(in.Peer))
	group := strings.TrimSpace(in.Group)
	if peer == "" && group == "" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "informe o indicativo/par ou grupo"})
		return
	}
	directMu.Lock()
	defer directMu.Unlock()
	d := loadDirectStore()
	if d.State == "idle" {
		c := loadConfig()
		d.SavedProtocol = c.Protocol
		d.SavedServer = c.ServerName
	}
	d.State = "calling"
	d.ActivePeer = peer
	d.ActiveGroup = group
	_ = saveDirectStore(d)
	target := peer
	if target == "" {
		target = group
	}
	writeJSON(w, 200, map[string]any{"ok": true, "state": d.State, "message": "Sessão Direct iniciada para " + target + " (vínculo anterior salvo para restauração)."})
}

func directHangupHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", http.StatusMethodNotAllowed)
		return
	}
	if !requireOrigin(w, r) {
		return
	}
	directMu.Lock()
	defer directMu.Unlock()
	d := loadDirectStore()
	prev := d.SavedProtocol
	d.State = "idle"
	d.ActivePeer = ""
	d.ActiveGroup = ""
	_ = saveDirectStore(d)
	if prev != "" {
		go restartRadio()
	}
	writeJSON(w, 200, map[string]any{"ok": true, "state": "idle", "restored_protocol": prev, "message": "Sessão Direct encerrada e vínculo anterior restaurado."})
}

func directGroupHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", http.StatusMethodNotAllowed)
		return
	}
	if !requireOrigin(w, r) {
		return
	}
	var in struct {
		Action  string   `json:"action"`
		Name    string   `json:"name"`
		Secret  string   `json:"secret"`
		Members []string `json:"members"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&in) != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "pedido inválido"})
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "informe o nome do grupo"})
		return
	}
	directMu.Lock()
	defer directMu.Unlock()
	d := loadDirectStore()
	switch in.Action {
	case "create":
		members := []string{}
		for _, m := range in.Members {
			if s := strings.ToUpper(strings.TrimSpace(m)); s != "" {
				members = append(members, s)
			}
		}
		updated := false
		for i := range d.Groups {
			if strings.EqualFold(d.Groups[i].Name, name) {
				d.Groups[i] = DirectGroup{Name: name, Secret: in.Secret, Members: members}
				updated = true
				break
			}
		}
		if !updated {
			d.Groups = append(d.Groups, DirectGroup{Name: name, Secret: in.Secret, Members: members})
		}
		_ = saveDirectStore(d)
		writeJSON(w, 200, map[string]any{"ok": true, "groups": d.Groups})
	case "delete":
		out := []DirectGroup{}
		for _, g := range d.Groups {
			if !strings.EqualFold(g.Name, name) {
				out = append(out, g)
			}
		}
		d.Groups = out
		_ = saveDirectStore(d)
		writeJSON(w, 200, map[string]any{"ok": true, "groups": d.Groups})
	default:
		writeJSON(w, 400, map[string]any{"ok": false, "error": "ação de grupo inválida"})
	}
}
