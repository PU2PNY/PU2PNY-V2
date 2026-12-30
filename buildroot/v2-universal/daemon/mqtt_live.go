package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// Pure-Go lightweight MQTT 3.1.1 client to local mosquitto (127.0.0.1:1883).
// 1. Consumes g4klx/MMDVM-Host JSON telemetry on "host/#" (exact upstream schema:
//    source="rf"|"network", src_id, src_info, dst_id, group, slot, ber, loss, duration,
//    rssi={"min","max","ave"} or int, plus standalone RSSI/BER frames) to drive Ao Vivo,
//    Histórico, Operator Photo lookup, and Auto-BER calibration.
// 2. Acts as built-in SysInfo responder on "info/command" -> "info/json" so MMDVM-Display
//    (Nextion via modem/USB and OLED I2C) receives Callsign, DMR ID, RX/TX Frequency,
//    IPv4 addresses, and CPU temperature/frequency/load without any extra daemon!

type LiveEvent struct {
	Timestamp   string  `json:"timestamp"`
	Mode        string  `json:"mode"`
	Direction   string  `json:"direction"` // RF or Network
	Callsign    string  `json:"callsign"`
	CallModule  string  `json:"call_module,omitempty"` // D-Star: the letter after the callsign
	Suffix      string  `json:"suffix,omitempty"`
	Gateway     string  `json:"gateway,omitempty"`
	Module      string  `json:"module,omitempty"`
	DMRID       string  `json:"dmr_id,omitempty"`
	Name        string  `json:"name,omitempty"`
	City        string  `json:"city,omitempty"`
	StateRegion string  `json:"state_region,omitempty"`
	Country     string  `json:"country,omitempty"`
	CountryCode string  `json:"country_code,omitempty"`
	PhotoURL    string  `json:"photo_url,omitempty"`
	PhotoState  string  `json:"photo_state,omitempty"` // loading, ok or none
	Target      string  `json:"target"`
	Slot        int     `json:"slot,omitempty"`
	TalkerAlias string  `json:"talker_alias,omitempty"`
	BER         float64 `json:"ber,omitempty"`
	RSSI        int     `json:"rssi,omitempty"`
	Loss        float64 `json:"loss,omitempty"`
	Duration    float64 `json:"duration,omitempty"`
	State       string  `json:"state"` // active or ended
}

var (
	liveMu         sync.Mutex
	liveActive     *LiveEvent
	liveHistory    []LiveEvent
	liveMaxHist    = 200
	liveSince      time.Time // when the active call started
	liveLastSignal time.Time // last frame that proved the call is still going
	sseMu          sync.Mutex
	sseClients     = map[*sseClient]struct{}{}
	meterMu        sync.Mutex
	meterLast      time.Time

	mqttWriteMu sync.Mutex
	mqttActive  net.Conn
)

// enrichLiveEvent adds what is known about the station. fetch=true also starts the
// background lookup when something is missing.
func enrichLiveEvent(ev *LiveEvent, fetch bool) {
	if ev == nil {
		return
	}
	key := strings.TrimSpace(ev.Callsign)
	if key == "" || strings.EqualFold(key, "RF") || strings.EqualFold(key, "NETWORK") {
		key = strings.TrimSpace(ev.DMRID)
	}
	if key == "" {
		return
	}
	get := peekOperator
	if fetch {
		get = getCachedOperator
	}
	prof := get(key)
	if prof == nil {
		return
	}
	if prof.Callsign != "" && (ev.Callsign == "" || opIDRx.MatchString(ev.Callsign)) {
		ev.Callsign = prof.Callsign
	}
	if prof.Name != "" {
		ev.Name = prof.Name
	}
	if prof.ID != "" && ev.DMRID == "" {
		ev.DMRID = prof.ID
	}
	ev.City = prof.City
	ev.StateRegion = prof.State
	ev.Country = prof.Country
	ev.CountryCode = prof.CountryCode
	ev.PhotoURL = prof.PhotoURL
	ev.PhotoState = prof.PhotoState
}

// Each browser has one slot per kind of message, always holding the newest one: a slow
// client may skip intermediate states but always ends on the current one.
type sseClient struct{ live, meter, restart chan []byte }

func pushLatest(ch chan []byte, b []byte) {
	select {
	case <-ch:
	default:
	}
	select {
	case ch <- b:
	default:
	}
}

func broadcastLiveSSE() {
	sseMu.Lock()
	defer sseMu.Unlock()
	if len(sseClients) == 0 {
		return
	}
	b, err := json.Marshal(liveSnapshot())
	if err != nil {
		return
	}
	for c := range sseClients {
		pushLatest(c.live, b)
	}
}

// broadcastMeter sends only signal and BER, at most twice a second.
// A value of zero for rssi, or a negative ber, means "no reading" and is left out.
func broadcastMeter(ber float64, rssi int) {
	meterMu.Lock()
	skip := time.Since(meterLast) < 500*time.Millisecond
	if !skip {
		meterLast = time.Now()
	}
	meterMu.Unlock()
	if skip {
		return
	}
	vals := map[string]any{}
	if ber >= 0 {
		vals["ber"] = ber
	}
	if rssi != 0 {
		vals["rssi"] = rssi
	}
	b, _ := json.Marshal(vals)
	sseMu.Lock()
	defer sseMu.Unlock()
	for c := range sseClients {
		pushLatest(c.meter, b)
	}
}

// endActiveCall closes a call whose "end" never arrived (radio restarted, host stopped,
// mode changed), so the panel goes back to waiting.
func endActiveCall(why string) {
	liveMu.Lock()
	if liveActive == nil {
		liveMu.Unlock()
		return
	}
	ev := *liveActive
	liveActive = nil
	ev.State = "ended"
	if ev.Duration == 0 {
		ev.Duration = roundTo(liveLastSignal.Sub(liveSince).Seconds(), 1)
	}
	pushHistoryLocked(ev)
	liveMu.Unlock()
	fmt.Printf("live: call from %s closed without end event (%s)\n", ev.Callsign, why)
	broadcastLiveSSE()
}

func pushHistoryLocked(ev LiveEvent) {
	hist.add(ev)
	liveHistory = append([]LiveEvent{ev}, liveHistory...)
	if len(liveHistory) > liveMaxHist {
		liveHistory = liveHistory[:liveMaxHist]
	}
}

// MMDVM-Host cuts any call at 180 s, so nothing real lasts longer than this.
const liveMaxCall = 190 * time.Second

func superviseLive() {
	for {
		time.Sleep(5 * time.Second)
		liveMu.Lock()
		on, age := liveActive != nil, time.Since(liveSince)
		liveMu.Unlock()
		if !on {
			continue
		}
		if age > liveMaxCall {
			endActiveCall("too long")
		} else if age > 5*time.Second && !procAlive("MMDVM-Host") {
			endActiveCall("host stopped")
		}
	}
}

func parseRSSIField(m map[string]any) int {
	v, ok := m["rssi"]
	if !ok || v == nil {
		return 0
	}
	switch t := v.(type) {
	case float64:
		return int(t)
	case map[string]any:
		if ave := numField(t, "ave", "avg", "max", "min"); ave != 0 {
			return int(ave)
		}
	}
	return 0
}

func formatTarget(m map[string]any) string {
	refl := strings.TrimSpace(strField(m, "reflector"))
	dst := strField(m, "dst_callsign", "dst_info", "destination_info", "dst_id", "destination_id", "dst", "target", "talkgroup")
	dgid := strField(m, "dg-id", "dgid")
	if dst == "" && refl != "" {
		return refl
	}
	if dst == "" && dgid != "" {
		return "DG-ID " + dgid
	}
	if dst == "" {
		return ""
	}
	grp := strings.ToLower(strField(m, "group"))
	if (grp == "yes" || grp == "true" || grp == "1") && !strings.HasPrefix(strings.ToUpper(dst), "TG") {
		if _, err := strconv.Atoi(dst); err == nil {
			return "TG " + dst
		}
	}
	if refl != "" && !strings.EqualFold(refl, dst) {
		return dst + " · " + refl
	}
	return dst
}

// isAuthorizedRFPoweroff checks whether an RF transmission from the hotspot owner
// explicitly requested a complete hotspot poweroff via radio:
//   - D-Star: UR call = POWEROFF, SHUTDOWN, or "<CALLSIGN> P"
//   - DMR:    Target  = 9999999 / TG 9999999 / 99999 / TG 99999
//   - YSF/P25/NXDN/M17: Target = POWEROFF / SHUTDOWN / DG-ID 99 / 9999999
func isAuthorizedRFPoweroff(c Config, dir, call, dmrID, target, dstRaw, dgid string) bool {
	if !strings.EqualFold(dir, "RF") {
		return false
	}
	ownerCall := strings.ToUpper(strings.TrimSpace(c.Callsign))
	ownerID := strings.TrimSpace(c.DMRID)
	callUp := strings.ToUpper(strings.TrimSpace(call))
	if ownerCall == "" && ownerID == "" {
		return false
	}
	isOwner := (ownerCall != "" && callUp == ownerCall) || (ownerID != "" && dmrID != "" && strings.HasPrefix(dmrID, ownerID))
	if !isOwner {
		return false
	}
	tUp := strings.ToUpper(strings.TrimSpace(target))
	dUp := strings.ToUpper(strings.TrimSpace(dstRaw))
	for _, cand := range []string{tUp, dUp} {
		if cand == "" {
			continue
		}
		if cand == "POWEROFF" || cand == "SHUTDOWN" || cand == "9999999" || cand == "TG 9999999" || cand == "99999" || cand == "TG 99999" {
			return true
		}
		if ownerCall != "" && (cand == ownerCall+"P" || cand == ownerCall+" P" || cand == "PU2PNYP") {
			return true
		}
	}
	if dgid == "99" {
		return true
	}
	return false
}

func recordMQTTMessage(topic string, payload []byte) {
	// Answer MMDVM-Display SysInfo queries on info/command -> info/json
	if topic == "info/command" {
		handleDisplayInfoCommand(strings.TrimSpace(string(payload)))
		return
	}
	// Ignore our own info/json and display-in/out binary frames
	if strings.HasPrefix(topic, "info/") || strings.HasSuffix(topic, "/display-in") || strings.HasSuffix(topic, "/display-out") {
		return
	}
	if strings.Contains(topic, "-gateway/") {
		recordGatewayMQTT(topic, payload)
		linkChanged()
		return
	}

	if strings.HasSuffix(topic, "/log") {
		noteHostLog(string(payload))
		return
	}

	var m map[string]any
	if json.Unmarshal(payload, &m) != nil {
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)

	// Handle standalone live RSSI / BER telemetry frames emitted mid-transmission by MMDVM-Host
	if rssiObj, ok := m["RSSI"].(map[string]any); ok {
		val := int(numField(rssiObj, "value", "ave", "rssi"))
		if val != 0 {
			liveMu.Lock()
			if liveActive != nil {
				liveActive.RSSI = val
				liveLastSignal = time.Now()
				liveMu.Unlock()
				broadcastMeter(-1, val)
				return
			}
			liveMu.Unlock()
		}
		return
	}
	if berObj, ok := m["BER"].(map[string]any); ok {
		val := numField(berObj, "value", "ber")
		liveMu.Lock()
		if liveActive != nil {
			liveActive.BER = val
			liveLastSignal = time.Now()
			rssi := liveActive.RSSI
			liveMu.Unlock()
			broadcastMeter(val, rssi)
			return
		}
		liveMu.Unlock()
		return
	}

	// Talker Alias: the name that the radio sends inside its own DMR voice, from RF or network.
	if txt, ok := m["Text"].(map[string]any); ok {
		if strings.EqualFold(strField(txt, "mode"), "DMR") {
			noteTalkerAlias(int(numField(txt, "slot")), strField(txt, "value"))
		}
		return
	}

	// MMDVM-Host back to idle, or starting/stopping: no call can still be active.
	if st, ok := m["MMDVM"].(map[string]any); ok {
		mode, msg := strings.ToLower(strField(st, "mode")), strings.ToLower(strField(st, "message"))
		if mode == "idle" || strings.Contains(msg, "starting") || strings.Contains(msg, "stop") {
			endActiveCall(nonEmpty(mode, msg))
		}
		return
	}

	// g4klx/MMDVM-Host publishes JSON events under host/json or host/DMR, host/D-Star, host/YSF, etc.
	mode := ""
	parts := strings.Split(topic, "/")
	if len(parts) >= 2 && !strings.EqualFold(parts[1], "json") {
		mode = strings.ToUpper(parts[1])
	}
	if v, ok := m["mode"].(string); ok && v != "" {
		mode = strings.ToUpper(v)
	}
	// Unwrap nested mode object (e.g. {"DMR": {...}}, {"D-Star": {...}}, {"YSF": {...}})
	for _, k := range []string{"DMR", "D-Star", "YSF", "P25", "NXDN", "POCSAG", "FM", "M17"} {
		if sub, ok := m[k].(map[string]any); ok {
			mode = strings.ToUpper(strings.ReplaceAll(k, "-", ""))
			m = sub
			break
		}
	}

	action := strings.ToLower(strField(m, "action", "state", "event"))
	// Upstream MMDVM-Host uses "source" for direction ("rf" | "network"), NEVER for callsign!
	dirRaw := strings.ToLower(strField(m, "source", "direction"))
	dir := ""
	switch dirRaw {
	case "rf":
		dir = "RF"
	case "network", "net":
		dir = "Network"
	}

	dmrID := strField(m, "src_id", "source_id", "dmr_id")
	// Upstream MMDVM-Host uses "src_callsign" for D-Star/YSF/M17 and "src_info" for DMR/P25/NXDN!
	call := strings.ToUpper(strField(m, "src_callsign", "src_info", "source_info", "source_cs", "source_call", "callsign", "src"))
	// Guard against accidental direction words as callsign
	if call == "RF" || call == "NETWORK" || call == "NET" {
		call = ""
	}
	// Clean trailing info after space in src_info if present (e.g. "PU2PNY   " or "PU2PNY Dario")
	callModule := ""
	if call != "" {
		f := strings.Fields(call)
		call = f[0]
		if mode == "DSTAR" && len(f) == 2 && len(f[1]) == 1 {
			callModule = f[1]
		}
	}
	head := dstarHeader{}
	if mode == "DSTAR" && (action == "start" || action == "late_entry") {
		if head = dstarHeaderFor(call); head.module != "" {
			callModule = head.module
		}
	}
	// If callsign is empty but we have numeric DMR ID, resolve via local DMRIds.dat / RadioID cache
	if call == "" && dmrID != "" {
		if cLocal := lookupLocalDMRCall(dmrID); cLocal != "" {
			call = cLocal
		} else {
			call = dmrID
		}
	}

	dstRaw := strField(m, "dst_callsign", "dst_info", "dst_id", "target")
	dgidStr := strField(m, "dg-id", "dgid")
	target := formatTarget(m)
	ta := strField(m, "talker_alias", "alias", "text")
	suffix := strings.ToUpper(strings.TrimSpace(strField(m, "src_ext", "suffix")))
	if suffix == "" {
		suffix = mode
	}
	cfgNow := loadConfig()
	gateway := strings.ToUpper(strings.TrimSpace(strField(m, "rpt1", "gateway", "repeater", "reflector")))
	if gateway == "" {
		if dir == "RF" && cfgNow.Callsign != "" {
			localMod := nonEmpty(cfgNow.DStarLocalMod, "B")
			gateway = strings.ToUpper(cfgNow.Callsign) + " " + localMod
		} else if dir == "Network" {
			_, linked := gatewayLinkState()
			gateway = nonEmpty(linked, cfgNow.ServerName)
		}
	}
	modVal := strings.ToUpper(strings.TrimSpace(strField(m, "module")))
	if modVal == "" {
		if dgidStr != "" {
			if n, err := strconv.Atoi(dgidStr); err == nil && n >= 10 && n <= 35 {
				modVal = string(rune('A'+(n-10))) + " (DG-" + dgidStr + ")"
			} else {
				modVal = "DG-" + dgidStr
			}
		} else if mode == "DSTAR" && dir == "Network" && head.reflModule != "" {
			modVal = head.reflModule
		} else if mod := linkedModule(cfgNow); mod != "" && (mode == "DSTAR" || mode == "M17" || strings.EqualFold(cfgNow.NetworkKind, "XLX")) {
			modVal = mod
		} else if target != "" {
			modVal = target
		}
	}
	slot := int(numField(m, "slot"))
	ber := numField(m, "ber")
	rssi := parseRSSIField(m)
	loss := numField(m, "loss")
	dur := numField(m, "duration")

	// Check owner-authorized RF poweroff command (only on RF start from hotspot owner)
	if (action == "start" || action == "active") && isAuthorizedRFPoweroff(cfgNow, dir, call, dmrID, target, dstRaw, dgidStr) {
		go triggerRFPoweroff(call, nonEmpty(target, dstRaw))
	}

	if call == "" && dmrID == "" && action == "" {
		return
	}
	if mode == "DSTAR" && dir == "Network" && action == "start" && ownTimeCall(call, suffix) {
		return // the hotspot itself telling the time
	}
	group := strings.EqualFold(strField(m, "group"), "yes")
	if dir == "RF" && (action == "start" || action == "late_entry") && !noteRFCommand(cfgNow, mode, call, dmrID, dstRaw, dgidStr, group) {
		if n, err := strconv.Atoi(dgidStr); err == nil {
			noteRFDestination(mode, dgidLabel(n))
		} else {
			noteRFDestination(mode, strings.TrimPrefix(target, "TG "))
		}
	}

	liveMu.Lock()
	changed := false
	var rfEndedBER float64
	var rfEndedCall string
	var isRFEnded bool

	if action == "start" || action == "late_entry" || action == "active" {
		if dir == "" {
			dir = "RF"
		}
		ev := LiveEvent{
			Timestamp: now, Mode: mode, Direction: dir,
			Callsign: call, CallModule: callModule, Suffix: suffix, Gateway: gateway, Module: modVal,
			DMRID: dmrID, Target: target, Slot: slot,
			TalkerAlias: ta, BER: ber, RSSI: rssi, Loss: loss, State: "active",
		}
		enrichLiveEvent(&ev, true)
		liveActive = &ev
		liveSince = time.Now()
		liveLastSignal = liveSince
		changed = true
	} else if (action == "end" || action == "lost" || action == "watchdog" || action == "timeout") &&
		!(liveActive != nil && slot != 0 && liveActive.Slot != 0 && slot != liveActive.Slot) {
		ev := LiveEvent{
			Timestamp: now, Mode: mode, Direction: dir,
			Callsign: call, CallModule: callModule, Suffix: suffix, Gateway: gateway, Module: modVal,
			DMRID: dmrID, Target: target, Slot: slot,
			TalkerAlias: ta, BER: ber, RSSI: rssi, Loss: loss, Duration: dur, State: "ended",
		}
		if liveActive != nil {
			if ev.Mode == "" {
				ev.Mode = liveActive.Mode
			}
			if ev.Direction == "" {
				ev.Direction = liveActive.Direction
			}
			if ev.Callsign == "" {
				ev.Callsign = liveActive.Callsign
			}
			if ev.CallModule == "" {
				ev.CallModule = liveActive.CallModule
			}
			if ev.Suffix == "" {
				ev.Suffix = liveActive.Suffix
			}
			if ev.Gateway == "" {
				ev.Gateway = liveActive.Gateway
			}
			if ev.Module == "" {
				ev.Module = liveActive.Module
			}
			if ev.DMRID == "" {
				ev.DMRID = liveActive.DMRID
			}
			if ev.Target == "" {
				ev.Target = liveActive.Target
			}
			if ev.Slot == 0 {
				ev.Slot = liveActive.Slot
			}
			if ev.TalkerAlias == "" {
				ev.TalkerAlias = liveActive.TalkerAlias
			}
			if ev.RSSI == 0 {
				ev.RSSI = liveActive.RSSI
			}
		}
		if ev.Direction == "" {
			// RF transmissions report BER with 0 loss when source is omitted on end
			if ev.Loss > 0 {
				ev.Direction = "Network"
			} else {
				ev.Direction = "RF"
			}
		}
		if ev.Duration == 0 && liveActive != nil {
			ev.Duration = roundTo(time.Since(liveSince).Seconds(), 1)
		}
		enrichLiveEvent(&ev, false)
		liveActive = nil
		if ev.Callsign != "" || ev.DMRID != "" {
			pushHistoryLocked(ev)
		}
		if ev.Direction == "Network" {
			go noteNetworkLoss(ev.Mode, ev.Loss, ev.Duration)
		}
		if ev.Direction == "RF" && ev.BER > 0 && ev.Duration >= 0.8 {
			isRFEnded = true
			rfEndedBER = ev.BER
			rfEndedCall = ev.Callsign
		}
		changed = true
	} else if liveActive != nil && ta != "" {
		// Talker Alias update mid-transmission
		liveActive.TalkerAlias = ta
		changed = true
	}
	liveMu.Unlock()
	if changed {
		screenWake()
		broadcastLiveSSE()
	}
	if isRFEnded {
		recordRFBERSample(rfEndedCall, rfEndedBER)
	}
}

// noteTalkerAlias shows the alias in the call that is on the air.
func noteTalkerAlias(slot int, text string) {
	text = strings.TrimSpace(strings.TrimSuffix(strings.TrimRight(text, "\x00 "), " ?")) // " ?" marks extra bytes after the end
	text = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r == utf8.RuneError || !unicode.IsPrint(r) {
			return ' '
		}
		return r
	}, text)), " ")
	if text == "" || text == "(could not decode)" {
		return
	}
	liveMu.Lock()
	ok := liveActive != nil && histModeKey(liveActive.Mode) == "DMR" && (slot == 0 || liveActive.Slot == 0 || slot == liveActive.Slot) && liveActive.TalkerAlias != text
	if ok {
		liveActive.TalkerAlias = text
	}
	liveMu.Unlock()
	if ok {
		broadcastLiveSSE()
	}
}

func strField(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch t := v.(type) {
			case string:
				if strings.TrimSpace(t) != "" {
					return strings.TrimSpace(t)
				}
			case float64:
				if t == float64(int64(t)) {
					return strconv.FormatInt(int64(t), 10)
				}
				return strconv.FormatFloat(t, 'f', -1, 64)
			}
		}
	}
	return ""
}

func numField(m map[string]any, keys ...string) float64 {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if f, ok := v.(float64); ok {
				return f
			}
		}
	}
	return 0
}

func liveSnapshot() map[string]any {
	liveMu.Lock()
	defer liveMu.Unlock()
	var activeCopy any
	if liveActive != nil {
		cp := *liveActive
		enrichLiveEvent(&cp, true)
		activeCopy = cp
	}
	hist := make([]LiveEvent, len(liveHistory))
	for i := range liveHistory {
		cp := liveHistory[i]
		enrichLiveEvent(&cp, i < 12)
		hist[i] = cp
	}
	return map[string]any{
		"active":  activeCopy,
		"history": hist,
	}
}

func liveHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, liveSnapshot())
}

func liveEventsHandler(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		liveHandler(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "keep-alive")
	cl := &sseClient{live: make(chan []byte, 1), meter: make(chan []byte, 1), restart: make(chan []byte, 16)}
	sseMu.Lock()
	sseClients[cl] = struct{}{}
	sseMu.Unlock()
	defer func() {
		sseMu.Lock()
		delete(sseClients, cl)
		sseMu.Unlock()
	}()

	if initData, err := json.Marshal(liveSnapshot()); err == nil {
		_, _ = w.Write([]byte("event: live\ndata: "))
		_, _ = w.Write(initData)
		_, _ = w.Write([]byte("\n\n"))
		flusher.Flush()
	}
	// The beat lets the page notice a lost Wi-Fi within seconds.
	beat := func() {
		_, _ = fmt.Fprintf(w, "event: beat\ndata: {\"internet\":%t}\n\n", internetHint())
		flusher.Flush()
	}
	beat()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case msg := <-cl.meter:
			_, _ = w.Write([]byte("event: meter\ndata: "))
			_, _ = w.Write(msg)
			_, _ = w.Write([]byte("\n\n"))
			flusher.Flush()
		case msg := <-cl.restart:
			_, _ = w.Write([]byte("event: restart\ndata: "))
			_, _ = w.Write(msg)
			_, _ = w.Write([]byte("\n\n"))
			flusher.Flush()
		case msg := <-cl.live:
			_, _ = w.Write([]byte("event: live\ndata: "))
			_, _ = w.Write(msg)
			_, _ = w.Write([]byte("\n\n"))
			flusher.Flush()
		case <-ticker.C:
			beat()
		}
	}
}

func historySummaryHandler(w http.ResponseWriter, r *http.Request) {
	liveMu.Lock()
	defer liveMu.Unlock()
	byMode := map[string]int{}
	uniqueCalls := map[string]bool{}
	hist := make([]LiveEvent, len(liveHistory))
	for i, ev := range liveHistory {
		cp := ev
		enrichLiveEvent(&cp, false)
		hist[i] = cp
		if cp.Mode != "" {
			byMode[cp.Mode]++
		}
		if cp.Callsign != "" {
			uniqueCalls[cp.Callsign] = true
		}
	}
	writeJSON(w, 200, map[string]any{
		"total":            len(hist),
		"unique_callsigns": len(uniqueCalls),
		"by_mode":          byMode,
		"history":          hist,
	})
}

func contactsHandler(w http.ResponseWriter, r *http.Request) {
	liveMu.Lock()
	defer liveMu.Unlock()
	seen := map[string]bool{}
	out := []map[string]any{}
	for _, ev := range liveHistory {
		cp := ev
		enrichLiveEvent(&cp, false)
		if cp.Callsign == "" || seen[cp.Callsign] {
			continue
		}
		seen[cp.Callsign] = true
		out = append(out, map[string]any{
			"callsign":     cp.Callsign,
			"name":         cp.Name,
			"talker_alias": cp.TalkerAlias,
			"last_mode":    cp.Mode,
			"last_target":  cp.Target,
			"last_seen":    cp.Timestamp,
		})
	}
	writeJSON(w, 200, out)
}

// ---- Built-in SysInfo MQTT Responder for MMDVM-Display (Nextion & OLED) ----

func mqttPublish(topic string, payload []byte) {
	mqttWriteMu.Lock()
	conn := mqttActive
	if conn == nil {
		mqttWriteMu.Unlock()
		return
	}
	body := append(mqttEncodeString(topic), payload...)
	pkt := append([]byte{0x30}, mqttEncodeRemLen(len(body))...)
	pkt = append(pkt, body...)
	_ = conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	_, _ = conn.Write(pkt)
	mqttWriteMu.Unlock()
}

func buildHostConfigInfoJSON() []byte {
	return buildHostConfigInfoJSONFrom(loadConfig())
}

func buildHostConfigInfoJSONFrom(c Config) []byte {
	duplex := "0"
	if strings.EqualFold(c.UseMode, "repeater") {
		duplex = "1"
	}
	rx := c.RXHz
	if rx == 0 {
		rx = 433500000
	}
	tx := c.TXHz
	if tx == 0 {
		tx = rx
	}
	b, _ := json.Marshal(map[string]any{
		"MMDVM-Host": map[string]any{
			"General": map[string]string{
				"Callsign": nonEmpty(c.Callsign, "PU2PNY"),
				"Id":       nonEmpty(c.DMRID, "0"),
				"Duplex":   duplex,
			},
			"Modem": map[string]string{
				"RXFrequency": strconv.FormatInt(rx, 10),
				"TXFrequency": strconv.FormatInt(tx, 10),
			},
		},
	})
	return b
}

func buildAddressesInfoJSON() []byte {
	addrs := []map[string]string{}
	for _, ifc := range []string{"eth0", apIface} {
		if ips := ipv4Of(ifc); len(ips) > 0 {
			addrs = append(addrs, map[string]string{
				"name": ifc,
				"ipv4": strings.Split(ips[0], "/")[0],
			})
		}
	}
	if len(addrs) == 0 {
		addrs = append(addrs, map[string]string{"name": "wlan0", "ipv4": "10.43.0.1"})
	}
	b, _ := json.Marshal(map[string]any{"Addresses": addrs})
	return b
}

func buildCPUInfoJSON() []byte {
	cpu := cpuPct.get()
	temp := temperatureC()
	// Upstream MMDVM-Display Nextion.cpp divides frequency by 1000.0F (expects kHz)
	// and multiplies load by 100.0F (expects 0.0-1.0 fraction).
	freqKHz := 1000000
	if raw := strings.TrimSpace(readFile("/sys/devices/system/cpu/cpu0/cpufreq/scaling_cur_freq")); raw != "" {
		if khz, err := strconv.Atoi(raw); err == nil && khz > 0 {
			freqKHz = khz
		}
	}
	b, _ := json.Marshal(map[string]any{
		"CPU": map[string]any{
			"temperature": temp,
			"frequency":   freqKHz,
			"load":        roundTo(cpu/100.0, 3),
		},
	})
	return b
}

func publishDisplayInfoMQTT() {
	if screenIsDark() {
		return
	}
	mqttPublish("info/json", buildHostConfigInfoJSON())
	mqttPublish("info/json", buildAddressesInfoJSON())
	mqttPublish("info/json", buildCPUInfoJSON())
}

func publishDisplayInfoMQTTWithConfig(c Config) {
	if screenIsDark() {
		return
	}
	mqttPublish("info/json", buildHostConfigInfoJSONFrom(c))
	mqttPublish("info/json", buildAddressesInfoJSON())
	mqttPublish("info/json", buildCPUInfoJSON())
}

func handleDisplayInfoCommand(cmd string) {
	if screenIsDark() {
		return
	}
	lc := strings.ToLower(strings.TrimSpace(cmd))
	switch {
	case strings.HasPrefix(lc, "config"):
		mqttPublish("info/json", buildHostConfigInfoJSON())
	case lc == "addresses":
		mqttPublish("info/json", buildAddressesInfoJSON())
	case lc == "cpu":
		mqttPublish("info/json", buildCPUInfoJSON())
	default:
		if strings.Contains(lc, "mmdvm") {
			mqttPublish("info/json", buildHostConfigInfoJSON())
		}
	}
}

// ---- Minimal MQTT 3.1.1 client (CONNECT + SUBSCRIBE # + PUBLISH + PINGREQ) -

func mqttEncodeString(s string) []byte {
	b := make([]byte, 2+len(s))
	binary.BigEndian.PutUint16(b[0:2], uint16(len(s)))
	copy(b[2:], s)
	return b
}

func mqttEncodeRemLen(n int) []byte {
	var out []byte
	for {
		b := byte(n % 128)
		n /= 128
		if n > 0 {
			b |= 0x80
		}
		out = append(out, b)
		if n == 0 {
			break
		}
	}
	return out
}

func mqttReadRemLen(r io.Reader) (int, error) {
	mult := 1
	val := 0
	var b [1]byte
	for i := 0; i < 4; i++ {
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return 0, err
		}
		val += int(b[0]&0x7F) * mult
		if b[0]&0x80 == 0 {
			return val, nil
		}
		mult *= 128
	}
	return 0, io.ErrUnexpectedEOF
}

func startMQTTLiveSubscriber() {
	for {
		conn, err := net.DialTimeout("tcp", "127.0.0.1:1883", 3*time.Second)
		if err != nil {
			time.Sleep(5 * time.Second)
			continue
		}
		_ = runMQTTSession(conn)
		mqttWriteMu.Lock()
		if mqttActive == conn {
			mqttActive = nil
		}
		mqttWriteMu.Unlock()
		_ = conn.Close()
		time.Sleep(3 * time.Second)
	}
}

func runMQTTSession(conn net.Conn) error {
	// CONNECT packet (MQTT 3.1.1, clean session, keepalive 45s)
	var vh []byte
	vh = append(vh, mqttEncodeString("MQTT")...)
	vh = append(vh, 0x04, 0x02, 0x00, 0x2D)
	pl := mqttEncodeString(fmt.Sprintf("pu2pnyd-%d", time.Now().UnixNano()%100000))
	body := append(vh, pl...)
	pkt := append([]byte{0x10}, mqttEncodeRemLen(len(body))...)
	pkt = append(pkt, body...)
	if _, err := conn.Write(pkt); err != nil {
		return err
	}

	// Read CONNACK
	var hdr [4]byte
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.ReadFull(conn, hdr[:]); err != nil || hdr[0] != 0x20 || hdr[3] != 0x00 {
		return io.ErrUnexpectedEOF
	}

	// SUBSCRIBE to "#" (local broker has only MMDVM-Host, gateways, and MMDVM-Display)
	subBody := []byte{0x00, 0x01} // Packet ID = 1
	subBody = append(subBody, mqttEncodeString("#")...)
	subBody = append(subBody, 0x00) // QoS 0
	subPkt := append([]byte{0x82}, mqttEncodeRemLen(len(subBody))...)
	subPkt = append(subPkt, subBody...)
	if _, err := conn.Write(subPkt); err != nil {
		return err
	}

	mqttWriteMu.Lock()
	mqttActive = conn
	mqttWriteMu.Unlock()

	// Publish initial host config, IP, and CPU info for Nextion/OLED displays immediately
	go func() {
		time.Sleep(300 * time.Millisecond)
		publishDisplayInfoMQTT()
	}()

	done := make(chan struct{})
	defer close(done)
	go func() {
		pingT := time.NewTicker(30 * time.Second)
		infoT := time.NewTicker(15 * time.Second)
		defer pingT.Stop()
		defer infoT.Stop()
		for {
			select {
			case <-done:
				return
			case <-pingT.C:
				mqttWriteMu.Lock()
				if mqttActive == conn {
					_ = conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
					_, _ = conn.Write([]byte{0xC0, 0x00}) // PINGREQ
				}
				mqttWriteMu.Unlock()
			case <-infoT.C:
				mqttPublish("info/json", buildHostConfigInfoJSON())
				mqttPublish("info/json", buildCPUInfoJSON())
				mqttPublish("info/json", buildAddressesInfoJSON())
			}
		}
	}()

	var ptype [1]byte
	for {
		_ = conn.SetReadDeadline(time.Now().Add(70 * time.Second))
		if _, err := io.ReadFull(conn, ptype[:]); err != nil {
			return err
		}
		remLen, err := mqttReadRemLen(conn)
		if err != nil || remLen > 256*1024 {
			return io.ErrUnexpectedEOF
		}
		buf := make([]byte, remLen)
		if remLen > 0 {
			if _, err := io.ReadFull(conn, buf); err != nil {
				return err
			}
		}
		if ptype[0]&0xF0 == 0x30 && len(buf) >= 2 { // PUBLISH
			tlen := int(binary.BigEndian.Uint16(buf[0:2]))
			off := 2 + tlen
			if off > len(buf) {
				continue
			}
			topic := string(buf[2:off])
			qos := (ptype[0] >> 1) & 0x03
			if qos > 0 {
				off += 2
			}
			if off <= len(buf) {
				if topic == "host/display-out" {
					noteNextionReply(buf[off:])
					continue
				}
				recordMQTTMessage(topic, buf[off:])
			}
		}
	}
}
