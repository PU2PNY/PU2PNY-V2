package main

import (
	"encoding/json"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Real link state of the hotspot with its server, taken from what each gateway reports:
//   - DMRGateway/YSFGateway/P25Gateway/NXDNGateway publish {"link":{...}} on MQTT;
//   - dstargateway only writes it to its log.
// Gateways that report nothing (M17, DG-ID, DAPNET, FM) are shown as "running", never
// as "connected".

const (
	linkConnected    = "connected"
	linkConnecting   = "connecting"
	linkDisconnected = "disconnected"
	linkRunning      = "running"
)

type gatewayLink struct {
	State  string
	Module string
	Reason string
	Failed bool // the server stopped answering (not a disconnect asked by the operator)
	Since  time.Time
}

var (
	gwLinkMu    sync.Mutex
	gwLinks     = map[string]map[string]gatewayLink{} // gateway -> network/reflector -> state
	lastRFMu    sync.Mutex
	lastRFDest  = map[string]string{} // mode -> last TG / DG-ID keyed on the operator's radio
	dstarLogP   = "/var/log/dstargateway.log"
	radioBusy   atomic.Int32
	dstarLinkRx = regexp.MustCompile(`(?:link to|Unlinking from .*?reflector(?: or dongle)?|Removing(?: outgoing)? \S+ link [^,]+,) ?([A-Z0-9]{3,7} *[A-Z]?)`)
)

// linkKick asks for an immediate comparison of the state shown in the open pages.
var linkKick = make(chan struct{}, 1)

func linkChanged() {
	select {
	case linkKick <- struct{}{}:
	default:
	}
}

// watchLink tells the open pages about every change of the connection when it happens,
// so that nobody reads "connected" up to 8 seconds after the server is gone.
func watchLink() {
	last := ""
	var looked, logAt time.Time
	for {
		kick := false
		select {
		case <-linkKick:
			kick = true
		case <-time.After(500 * time.Millisecond):
		}
		sseMu.Lock()
		seen := len(sseClients) > 0
		sseMu.Unlock()
		if !seen {
			last = ""
			continue
		}
		// Two cheap looks every half second: the cable or Wi-Fi, and the D-Star log.
		if st, err := os.Stat(dstarLogP); err == nil && !st.ModTime().Equal(logAt) {
			logAt, kick = st.ModTime(), true
		}
		online := internetHint()
		if online && noCarrier("/sys/class/net") {
			online, kick = false, true
			netHint.Store(false)
		}
		if !kick && time.Since(looked) < 2*time.Second {
			continue
		}
		looked = time.Now()
		link := linkSnapshot(loadConfig(), online)
		if now := marshalCompact(link) + strconv.FormatBool(online); now != last {
			last = now
			broadcastEvent(map[string]any{"reason": "link", "link": link, "internet": online})
		}
	}
}

func forgetRFDestinations() {
	lastRFMu.Lock()
	lastRFDest = map[string]string{}
	lastRFMu.Unlock()
}

// staleGatewayLinks takes back what was confirmed before a long time without internet:
// the server has already dropped the session, and the gateway must confirm again.
func staleGatewayLinks() {
	gwLinkMu.Lock()
	defer gwLinkMu.Unlock()
	for _, nets := range gwLinks {
		for name, l := range nets {
			if l.State == linkConnected {
				l.State, l.Reason = linkConnecting, ""
				nets[name] = l
			}
		}
	}
}

func resetGatewayLinks() {
	dstarLogMu.Lock()
	dstarLogOff, dstarLogLink, dstarLogName = 0, gatewayLink{State: linkConnecting}, ""
	dstarLogMu.Unlock()
	defer linkChanged()
	gwLinkMu.Lock()
	gwLinks = map[string]map[string]gatewayLink{}
	gwLinkMu.Unlock()
}

func recordGatewayMQTT(topic string, payload []byte) {
	var m struct {
		Link map[string]any `json:"link"`
	}
	if json.Unmarshal(payload, &m) != nil || m.Link == nil {
		return
	}
	gw := strings.SplitN(topic, "/", 2)[0]
	reason := strings.ToLower(strField(m.Link, "reason"))
	name := strings.ToUpper(strings.TrimSpace(strField(m.Link, "network", "reflector", "tg", "id")))
	l := gatewayLink{Module: strings.ToUpper(strField(m.Link, "module")), Reason: reason, Since: time.Now()}
	switch strings.ToLower(strField(m.Link, "action")) {
	case "linking":
		// DMRGateway only says "linking" once the master accepted the login. The others
		// say it when they ask, and repeat it with reason=established on the answer.
		if gw == "dmr-gateway" || reason == "established" {
			l.State = linkConnected
		} else {
			l.State = linkConnecting
		}
	case "relinking":
		l.State = linkConnecting
	case "unlinked", "failed":
		l.State = linkDisconnected
		l.Failed = strings.EqualFold(strField(m.Link, "action"), "failed")
	default:
		return
	}
	if gw == "dmr-gateway" {
		refusals.record(l)
	}
	defer linkChanged()
	gwLinkMu.Lock()
	defer gwLinkMu.Unlock()
	if gw != "dmr-gateway" || gwLinks[gw] == nil {
		// One reflector at a time, except on DMRGateway (several networks at once).
		gwLinks[gw] = map[string]gatewayLink{}
	}
	gwLinks[gw][name] = l
}

func gatewayTopic(proto, kind string) string {
	switch strings.ToUpper(proto) {
	case "DMR":
		return "dmr-gateway"
	case "YSF":
		if strings.EqualFold(kind, "DG-ID") {
			return ""
		}
		return "ysf-gateway"
	case "P25":
		return "p25-gateway"
	case "NXDN":
		return "nxdn-gateway"
	}
	return ""
}

var (
	dstarLogMu   sync.Mutex
	dstarLogFile string
	dstarLogOff  int64
	dstarLogAt   time.Time
	dstarLogLink = gatewayLink{State: linkConnecting}
	dstarLogName string
)

// dstarLink follows the log from where it stopped. Reading only the end of the file lost
// the state after some conversation: the line that says "established" is written once.
func dstarLink() (gatewayLink, string) {
	dstarLogMu.Lock()
	defer dstarLogMu.Unlock()
	f, err := os.Open(dstarLogP)
	if err != nil {
		return gatewayLink{State: linkConnecting}, ""
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return dstarLogLink, dstarLogName
	}
	again := st.Size() == dstarLogOff && !st.ModTime().Equal(dstarLogAt) // written from the start
	dstarLogAt = st.ModTime()
	if st.Size() < dstarLogOff || again || dstarLogFile != dstarLogP {
		dstarLogFile, dstarLogOff, dstarLogLink, dstarLogName = dstarLogP, 0, gatewayLink{State: linkConnecting}, ""
	}
	if st.Size()-dstarLogOff > 2<<20 {
		dstarLogOff = st.Size() - 2<<20
	}
	b, _ := io.ReadAll(io.NewSectionReader(f, dstarLogOff, st.Size()-dstarLogOff))
	end := strings.LastIndexByte(string(b), '\n') + 1 // the last line may still be being written
	dstarLogOff += int64(end)
	dstarLogLink, dstarLogName = dstarLinkAfter(dstarLogLink, dstarLogName, string(b[:end]))
	return dstarLogLink, dstarLogName
}

func dstarLinkFromLog(text string) (gatewayLink, string) {
	return dstarLinkAfter(gatewayLink{State: linkConnecting}, "", text)
}

func dstarLinkAfter(st gatewayLink, name, text string) (gatewayLink, string) {
	for _, line := range strings.Split(text, "\n") {
		m := dstarLinkRx.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		switch {
		case strings.Contains(line, "established"):
			st.State, st.Reason = linkConnected, ""
		case strings.Contains(line, "was refused"): // the reflector does not accept this callsign
			st.State, st.Reason = linkDisconnected, "refused"
		case strings.Contains(line, "has failed"), strings.Contains(line, "Unlinking"), strings.Contains(line, "Removing"):
			st.State, st.Reason = linkDisconnected, ""
		default:
			continue
		}
		f := strings.Fields(m[1])
		name, st.Module = f[0], ""
		if len(f) > 1 {
			st.Module = f[1]
		} else if len(f[0]) == 7 {
			name, st.Module = f[0][:6], f[0][6:]
		}
	}
	return st, name
}

func tailBytes(path string, max int64) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() > max {
		_, _ = f.Seek(-max, io.SeekEnd)
	}
	b, _ := io.ReadAll(io.LimitReader(f, max))
	return string(b)
}

func gatewayLinkFor(c Config) (gatewayLink, string) {
	if strings.EqualFold(c.Protocol, "DSTAR") {
		return dstarLink()
	}
	gw := gatewayTopic(c.Protocol, c.NetworkKind)
	if gw == "" {
		return gatewayLink{State: linkRunning}, ""
	}
	gwLinkMu.Lock()
	defer gwLinkMu.Unlock()
	best, bestName := gatewayLink{State: linkConnecting}, ""
	found := false
	for name, l := range gwLinks[gw] {
		if strings.EqualFold(name, strings.TrimSpace(c.ServerName)) {
			return l, name
		}
		if !found || l.State == linkConnected {
			best, bestName, found = l, name, true
		}
	}
	return best, bestName
}

// gatewayLinkState keeps the older two-value contract used by the live parser.
func gatewayLinkState() (bool, string) {
	l, name := gatewayLinkFor(loadConfig())
	return l.State == linkConnected, name
}

// linkedModule is the module really in use, which the operator can change by radio. The
// configured one is only used while the gateway has not reported any.
func linkedModule(c Config) string {
	l, _ := gatewayLinkFor(c)
	return strings.ToUpper(nonEmpty(l.Module, c.Module))
}

func noteRFDestination(mode, dest string) {
	mode = strings.ToUpper(strings.ReplaceAll(mode, "-", ""))
	if dest = strings.TrimSpace(dest); mode == "" || dest == "" {
		return
	}
	lastRFMu.Lock()
	lastRFDest[mode] = dest
	lastRFMu.Unlock()
}

// linkSnapshot is what the panel shows as "server connected / disconnected".
func linkSnapshot(c Config, online bool) map[string]any {
	proto := strings.ToUpper(c.Protocol)
	out := map[string]any{"protocol": proto, "server": c.ServerName, "state": linkDisconnected, "reason": ""}
	if proto == "" || c.RXHz == 0 {
		out["reason"] = "not_configured"
		return out
	}
	lastRFMu.Lock()
	dest := lastRFDest[proto]
	lastRFMu.Unlock()
	source := map[bool]string{true: "radio", false: "config"}[dest != ""]
	l, name := gatewayLinkFor(c)
	if name != "" {
		out["server"] = name
	}
	isXLX := strings.EqualFold(c.NetworkKind, "XLX") || strings.HasPrefix(strings.ToUpper(c.ServerName), "XLX")
	switch {
	case proto == "DSTAR", proto == "M17", proto == "DMR" && isXLX:
		out["dest_kind"], out["dest"] = "module", nonEmpty(l.Module, c.Module)
		source = map[bool]string{true: "gateway", false: "config"}[l.Module != ""]
	case proto == "YSF":
		if dest == "" && strings.EqualFold(c.NetworkKind, "DG-ID") {
			dest = dgidLabel(c.DGID)
		}
		out["dest_kind"], out["dest"] = "dgid", dest
	case proto == "DMR", proto == "P25", proto == "NXDN":
		if dest == "" && proto == "DMR" {
			dest = nonEmpty(c.DMRSlot2TGs, c.DMRSlot1TGs)
		}
		out["dest_kind"], out["dest"] = "tg", dest
	}
	// Who says it: the gateway confirmed it, the operator keyed it, or it is only saved.
	out["dest_source"] = source
	gwProc := gatewayProcessForProtocol(proto, c.NetworkKind)
	switch {
	case radioBusy.Load() > 0:
		out["state"], out["reason"] = linkConnecting, "restarting"
	case !procAlive("MMDVM-Host"):
		out["reason"] = "radio_off"
		out["bad_freq"] = radioRefusedFreq(c)
	case !online:
		out["reason"] = "no_internet"
	case directHeld.Load():
		out["state"], out["reason"] = linkConnecting, "direct"
		if directLive() {
			out["state"] = linkConnected
		}
		out["server"], out["dest_kind"], out["dest"] = "Direta: "+nonEmpty(directLabel(), "chamando"), "", ""
	case refusals.waiting(): // stopped on purpose, see server_refused.go
		out["state"], out["reason"], out["retry_in"] = linkDisconnected, refusals.why(), refusals.left()
	case gwProc != "" && !procAlive(gwProc):
		out["reason"] = gatewayDeath(gwProc)
	default:
		out["state"], out["reason"] = l.State, l.Reason
	}
	return out
}

func dgidLabel(n int) string {
	s := "00"
	if n > 0 {
		s = string(rune('0'+n/10%10)) + string(rune('0'+n%10))
	}
	return s
}

// superviseGateways starts again a gateway that ended by itself. YSFGateway, for one,
// exits when DNS is not ready yet, which is the normal case right after power-on.
func superviseGateways() {
	fails := 0
	next := time.Time{}
	wasOnline := false
	netBackAt := time.Time{}
	relinkedAfterNet := false
	lostAt := time.Now()
	for {
		time.Sleep(10 * time.Second)
		online := internetUp()
		if !online {
			if wasOnline {
				lostAt = time.Now()
			}
			wasOnline = false
			relinkedAfterNet = false
			netBackAt = time.Time{}
			continue
		}
		if !wasOnline {
			wasOnline = true
			netBackAt = time.Now()
			relinkedAfterNet = false
			if time.Since(lostAt) > time.Minute {
				staleGatewayLinks()
				linkChanged()
			}
		}
		c := loadConfig()
		gw := gatewayProcessForProtocol(c.Protocol, c.NetworkKind)
		if gw == "" || directHeld.Load() || radioBusy.Load() > 0 || !procAlive("MMDVM-Host") || time.Now().Before(next) {
			continue
		}
		if refusals.pause(c, gw) {
			continue
		}
		alive := procAlive(gw)
		// After losing the server YSFGateway waits 10 minutes before trying again.
		l, _ := gatewayLinkFor(c)
		stuck := alive && gw == "YSFGateway" && l.Failed && time.Since(l.Since) > 20*time.Second
		// A reflector that refused the callsign is asked again by dstargateway itself, every 30
		// minutes: starting it again at each short loss of internet only repeated the refusal.
		needRelink := alive && l.Reason != "refused" && !relinkedAfterNet && !netBackAt.IsZero() && time.Since(netBackAt) >= 15*time.Second && l.State != linkConnected && l.State != linkRunning && !callActive()
		if alive && !stuck && !needRelink {
			if l.State == linkConnected || l.State == linkRunning {
				relinkedAfterNet = true
			}
			fails = 0
			continue
		}
		if stuck || needRelink {
			if needRelink {
				relinkedAfterNet = true
				netLog("internet voltou: religando apenas o gateway %s", gw)
			}
			_, _ = run(5*time.Second, "killall", gw)
			resetGatewayLinks()
			time.Sleep(2 * time.Second)
		} else {
			resetGatewayLinks() // it died: what it had confirmed is over
		}
		_, _ = run(20*time.Second, "/usr/local/sbin/pu2pny-radio", "gateways")
		fails = minInt(fails+1, 6)
		next = time.Now().Add(time.Duration(fails) * 20 * time.Second)
	}
}
