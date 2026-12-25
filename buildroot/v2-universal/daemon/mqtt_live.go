package main

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Pure-Go lightweight MQTT 3.1.1 subscriber to local mosquitto (127.0.0.1:1883).
// Consumes g4klx/MMDVM-Host JSON telemetry on topic "host/#" with near-zero CPU/RAM
// to drive real-time Ao Vivo, Histórico, BER, RSSI, Talker Alias, and Contacts.

type LiveEvent struct {
	Timestamp   string  `json:"timestamp"`
	Mode        string  `json:"mode"`
	Direction   string  `json:"direction"` // RF or Network
	Callsign    string  `json:"callsign"`
	DMRID       string  `json:"dmr_id,omitempty"`
	Name        string  `json:"name,omitempty"`
	City        string  `json:"city,omitempty"`
	StateRegion string  `json:"state_region,omitempty"`
	Country     string  `json:"country,omitempty"`
	CountryCode string  `json:"country_code,omitempty"`
	PhotoURL    string  `json:"photo_url,omitempty"`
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
	liveMu      sync.Mutex
	liveActive  *LiveEvent
	liveHistory []LiveEvent
	liveMaxHist = 200
	sseMu       sync.Mutex
	sseClients  = map[chan []byte]struct{}{}
)

func enrichLiveEvent(ev *LiveEvent) {
	if ev == nil || ev.Callsign == "" {
		return
	}
	if prof := getCachedOperator(ev.Callsign); prof != nil {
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
	}
}

func broadcastLiveSSE() {
	b, err := json.Marshal(liveSnapshot())
	if err != nil {
		return
	}
	sseMu.Lock()
	for ch := range sseClients {
		select {
		case ch <- b:
		default:
		}
	}
	sseMu.Unlock()
}

func recordMQTTMessage(topic string, payload []byte) {
	var m map[string]any
	if json.Unmarshal(payload, &m) != nil {
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)

	// g4klx/MMDVM-Host publishes JSON events under host/json or host/DMR, host/D-Star, host/YSF, etc.
	mode := ""
	parts := strings.Split(topic, "/")
	if len(parts) >= 2 {
		mode = strings.ToUpper(parts[1])
	}
	if v, ok := m["mode"].(string); ok && v != "" {
		mode = strings.ToUpper(v)
	}
	// Flatten nested mode object (e.g. {"DMR": {"action": "start", "source_info": ...}})
	for _, k := range []string{"DMR", "D-Star", "YSF", "P25", "NXDN", "POCSAG", "FM", "M17"} {
		if sub, ok := m[k].(map[string]any); ok {
			mode = strings.ToUpper(strings.ReplaceAll(k, "-", ""))
			m = sub
			break
		}
	}

	action := strings.ToLower(strField(m, "action", "state", "event"))
	call := strings.ToUpper(strField(m, "source_info", "source_cs", "callsign", "src", "source"))
	dmrID := strField(m, "source_id", "dmr_id")
	target := strField(m, "destination_info", "destination_id", "dst", "target", "talkgroup")
	dir := strField(m, "source", "direction")
	if strings.EqualFold(dir, "rf") {
		dir = "RF"
	} else if dir != "" {
		dir = "Network"
	}
	ta := strField(m, "talker_alias", "alias")
	slot := int(numField(m, "slot"))
	ber := numField(m, "ber")
	rssi := int(numField(m, "rssi"))
	loss := numField(m, "loss")
	dur := numField(m, "duration")

	if call == "" && action == "" {
		return
	}

	liveMu.Lock()
	changed := false

	if action == "start" || action == "late_entry" || action == "active" {
		ev := LiveEvent{
			Timestamp: now, Mode: mode, Direction: dir,
			Callsign: call, DMRID: dmrID, Target: target, Slot: slot,
			TalkerAlias: ta, BER: ber, RSSI: rssi, Loss: loss, State: "active",
		}
		enrichLiveEvent(&ev)
		liveActive = &ev
		changed = true
	} else if action == "end" || action == "lost" || action == "watchdog" {
		ev := LiveEvent{
			Timestamp: now, Mode: mode, Direction: dir,
			Callsign: call, DMRID: dmrID, Target: target, Slot: slot,
			TalkerAlias: ta, BER: ber, RSSI: rssi, Loss: loss, Duration: dur, State: "ended",
		}
		if liveActive != nil {
			if ev.Callsign == "" {
				ev.Callsign = liveActive.Callsign
			}
			if ev.DMRID == "" {
				ev.DMRID = liveActive.DMRID
			}
			if ev.Target == "" {
				ev.Target = liveActive.Target
			}
			if ev.TalkerAlias == "" {
				ev.TalkerAlias = liveActive.TalkerAlias
			}
		}
		enrichLiveEvent(&ev)
		liveActive = nil
		if ev.Callsign != "" {
			liveHistory = append([]LiveEvent{ev}, liveHistory...)
			if len(liveHistory) > liveMaxHist {
				liveHistory = liveHistory[:liveMaxHist]
			}
		}
		changed = true
	}
	liveMu.Unlock()
	if changed {
		broadcastLiveSSE()
	}
}

func strField(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			switch t := v.(type) {
			case string:
				if strings.TrimSpace(t) != "" {
					return strings.TrimSpace(t)
				}
			case float64:
				return strings.TrimSuffix(strings.TrimSuffix(jsonNumber(t), ".0"), ".")
			}
		}
	}
	return ""
}

func jsonNumber(f float64) string {
	b, _ := json.Marshal(f)
	return string(b)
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
		enrichLiveEvent(&cp)
		activeCopy = cp
	}
	hist := make([]LiveEvent, len(liveHistory))
	for i := range liveHistory {
		cp := liveHistory[i]
		enrichLiveEvent(&cp)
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
	ch := make(chan []byte, 8)
	sseMu.Lock()
	sseClients[ch] = struct{}{}
	sseMu.Unlock()
	defer func() {
		sseMu.Lock()
		delete(sseClients, ch)
		sseMu.Unlock()
	}()

	if initData, err := json.Marshal(liveSnapshot()); err == nil {
		_, _ = w.Write([]byte("event: live\ndata: "))
		_, _ = w.Write(initData)
		_, _ = w.Write([]byte("\n\n"))
		flusher.Flush()
	}
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case msg := <-ch:
			_, _ = w.Write([]byte("event: live\ndata: "))
			_, _ = w.Write(msg)
			_, _ = w.Write([]byte("\n\n"))
			flusher.Flush()
		case <-ticker.C:
			_, _ = w.Write([]byte(": ping\n\n"))
			flusher.Flush()
		}
	}
}

func historySummaryHandler(w http.ResponseWriter, r *http.Request) {
	liveMu.Lock()
	defer liveMu.Unlock()
	byMode := map[string]int{}
	uniqueCalls := map[string]bool{}
	for _, ev := range liveHistory {
		if ev.Mode != "" {
			byMode[ev.Mode]++
		}
		if ev.Callsign != "" {
			uniqueCalls[ev.Callsign] = true
		}
	}
	writeJSON(w, 200, map[string]any{
		"total":            len(liveHistory),
		"unique_callsigns": len(uniqueCalls),
		"by_mode":          byMode,
		"history":          liveHistory,
	})
}

func contactsHandler(w http.ResponseWriter, r *http.Request) {
	liveMu.Lock()
	defer liveMu.Unlock()
	seen := map[string]bool{}
	out := []map[string]any{}
	for _, ev := range liveHistory {
		if ev.Callsign == "" || seen[ev.Callsign] {
			continue
		}
		seen[ev.Callsign] = true
		out = append(out, map[string]any{
			"callsign":     ev.Callsign,
			"talker_alias": ev.TalkerAlias,
			"last_mode":    ev.Mode,
			"last_target":  ev.Target,
			"last_seen":    ev.Timestamp,
		})
	}
	writeJSON(w, 200, out)
}

// ---- Minimal MQTT 3.1.1 client (CONNECT + SUBSCRIBE host/# + PINGREQ) ------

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
		_ = conn.Close()
		time.Sleep(3 * time.Second)
	}
}

func runMQTTSession(conn net.Conn) error {
	// CONNECT packet (MQTT 3.1.1, clean session, keepalive 45s)
	var vh []byte
	vh = append(vh, mqttEncodeString("MQTT")...)
	vh = append(vh, 0x04, 0x02, 0x00, 0x2D)
	pl := mqttEncodeString("pu2pnyd-live")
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

	// SUBSCRIBE to "#" (local broker has only MMDVM-Host/gateways)
	subBody := []byte{0x00, 0x01} // Packet ID = 1
	subBody = append(subBody, mqttEncodeString("#")...)
	subBody = append(subBody, 0x00) // QoS 0
	subPkt := append([]byte{0x82}, mqttEncodeRemLen(len(subBody))...)
	subPkt = append(subPkt, subBody...)
	if _, err := conn.Write(subPkt); err != nil {
		return err
	}

	done := make(chan struct{})
	defer close(done)
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				_, _ = conn.Write([]byte{0xC0, 0x00}) // PINGREQ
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
				recordMQTTMessage(topic, buf[off:])
			}
		}
	}
}
