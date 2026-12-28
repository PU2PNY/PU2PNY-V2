package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// ---- Received signal (RSSI) -------------------------------------------------
//
// MMDVM_HS boards send the signal as a positive number of dBm (65 = -65 dBm, see
// CIO::readRSSI in the firmware). Without a mapping file MMDVM-Host turns every reading
// into zero, and nothing is shown. Values above 140 come from boards that send the raw
// converter reading, which needs a calibration of its own: they stay as "no reading".
const rssiMap = "# PU2PNY-V2: MMDVM_HS, valor da placa -> dBm\n0 0\n1 -1\n140 -140\n141 0\n"

func rssiMapPath() string { return filepath.Join(mmdvmDir, "RSSI.dat") }

// rssiMappingLine enables the readings only together with the corrected MMDVM-Host. The
// original one divides by zero at the end of some D-Star calls when it has readings
// (upstream commit 83bb6b0).
func rssiMappingLine() string {
	if _, err := os.Stat(rssiHostMark); err != nil {
		return ""
	}
	if os.WriteFile(rssiMapPath(), []byte(rssiMap), 0o644) != nil {
		return ""
	}
	return "RSSIMappingFile=" + rssiMapPath() + "\n"
}

var rssiHostMark = "/etc/pu2pny/mmdvm-host-rssi"

// ---- D-Star module letters --------------------------------------------------
//
// The JSON of MMDVM-Host cuts callsigns at the first space, losing the letter in
// "PU2PNY C" and "XLX026 D". Its log line, published just before, has them whole.

type dstarHeader struct {
	call, module, reflector, reflModule string
	at                                  time.Time
}

var (
	dstarHeadRx = regexp.MustCompile(`D-Star, received (?:RF|network) (?:header|late entry) from (.{8})/.{4} to .{8}(?: via (.{8}))?`)
	dstarHeadMu sync.Mutex
	dstarHead   dstarHeader
)

func splitModule(s string) (name, module string) {
	if len(s) == 8 && s[7] >= 'A' && s[7] <= 'Z' {
		return strings.TrimSpace(s[:7]), s[7:]
	}
	return strings.TrimSpace(s), ""
}

func noteHostLog(line string) {
	m := dstarHeadRx.FindStringSubmatch(line)
	if m == nil {
		return
	}
	h := dstarHeader{at: time.Now()}
	h.call, h.module = splitModule(m[1])
	h.reflector, h.reflModule = splitModule(m[2])
	dstarHeadMu.Lock()
	dstarHead = h
	dstarHeadMu.Unlock()
}

// dstarHeaderFor returns the last header if it belongs to the call that is starting.
func dstarHeaderFor(call string) dstarHeader {
	dstarHeadMu.Lock()
	defer dstarHeadMu.Unlock()
	if call == "" || dstarHead.call != call || time.Since(dstarHead.at) > 3*time.Second {
		return dstarHeader{}
	}
	return dstarHead
}

// ---- Packet loss ------------------------------------------------------------
//
// A lost voice packet is never sent again by the digital voice networks. What can be
// recovered is the packet that arrives late: DMR has a buffer for that, and it is raised
// when the calls from the network keep arriving with holes.

const (
	lossBad     = 3.0 // percent
	lossWindow  = 6
	lossNeeded  = 3
	lossMaxBuff = 600
	lossMinCall = 3.0 // seconds
)

var (
	lossMu    sync.Mutex
	lossCalls []bool
	lossQuiet = 60 * time.Second
	lossApply = applyDMRBuffer
	lossBusy  bool
)

func noteNetworkLoss(mode string, loss, dur float64) {
	if mode != "DMR" || dur < lossMinCall {
		return
	}
	lossMu.Lock()
	defer lossMu.Unlock()
	lossCalls = append(lossCalls, loss >= lossBad)
	if len(lossCalls) > lossWindow {
		lossCalls = lossCalls[1:]
	}
	bad := 0
	for _, b := range lossCalls {
		if b {
			bad++
		}
	}
	if bad < lossNeeded || lossBusy || loadConfig().DMRJitter >= lossMaxBuff {
		return
	}
	lossCalls, lossBusy = nil, true
	go func() {
		waitRadioQuiet(lossQuiet)
		lossApply()
		lossMu.Lock()
		lossBusy = false
		lossMu.Unlock()
	}()
}

// waitRadioQuiet returns after nobody has talked for the given time.
func waitRadioQuiet(quiet time.Duration) {
	last := time.Now()
	for time.Since(last) < quiet {
		time.Sleep(quiet / 20)
		liveMu.Lock()
		if liveActive != nil {
			last = time.Now()
		} else if liveLastSignal.After(last) { // a short call between two looks
			last = liveLastSignal
		}
		liveMu.Unlock()
	}
}

func applyDMRBuffer() {
	if !nxHostOn() { // the operator turned the radio off meanwhile: leave it off
		return
	}
	c := loadConfig()
	if !strings.EqualFold(c.Protocol, "DMR") || c.DMRJitter >= lossMaxBuff {
		return
	}
	old := c.DMRJitter
	c.DMRJitter = lossMaxBuff
	if saveConfig(c) != nil {
		return
	}
	netLog("voz do DMR chegando com falhas: proteção aumentada de %d para %d ms", old, c.DMRJitter)
	restartRadio()
}
