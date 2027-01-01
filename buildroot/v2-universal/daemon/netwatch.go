package main

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Network diary kept across restarts and included in the full report, so a hotspot that
// disappeared from the network can tell afterwards what happened.

const netLogMax = 24 * 1024

var (
	netLogMu     sync.Mutex
	netLogLast   string
	lastPanelUse atomic.Int64 // unix time of the last request answered by the panel
)

func netLogPath() string { return setupStatePath("net-log.txt") }

func netLog(format string, a ...any) {
	msg := strings.TrimSpace(fmt.Sprintf(format, a...))
	netLogMu.Lock()
	defer netLogMu.Unlock()
	if msg == "" || msg == netLogLast {
		return // same situation again: do not wear the card
	}
	netLogLast = msg
	note("AVISO", "%s", msg)
	old := readFile(netLogPath())
	if len(old) > netLogMax {
		old = old[len(old)-netLogMax/2:]
		if i := strings.IndexByte(old, '\n'); i >= 0 {
			old = old[i+1:]
		}
	}
	_ = writeSetupState("net-log.txt", []byte(old+time.Now().Format("2006-01-02 15:04:05")+"  "+msg+"\n"))
}

// gatewayOf reads the default route of an interface from /proc/net/route.
func gatewayOf(table, ifc string) string {
	for _, l := range strings.Split(table, "\n") {
		f := strings.Fields(l)
		if len(f) < 4 || f[0] != ifc || f[1] != "00000000" {
			continue
		}
		b, err := hex.DecodeString(f[2])
		if err != nil || len(b) != 4 {
			continue
		}
		ip := make(net.IP, 4)
		binary.BigEndian.PutUint32(ip, binary.LittleEndian.Uint32(b))
		return ip.String()
	}
	return ""
}

// gatewayWatch finds the case where the Wi-Fi chip still says "connected" but nothing
// goes through. It is careful not to disturb a working link: the router must have
// answered before, and Internet, panel use or a single ping reply clear the suspicion.
type gatewayWatch struct {
	seen  bool
	fails int
}

var (
	pingHost = func(ip string) bool {
		_, err := run(4*time.Second, "ping", "-c", "1", "-W", "2", ip)
		return err == nil
	}
	watchInternet = internetUp
)

func (g *gatewayWatch) check(gw string, panelIdle bool) bool {
	if gw == "" {
		return false
	}
	if watchInternet() || pingHost(gw) {
		g.seen, g.fails = true, 0
		return false
	}
	if !g.seen || !panelIdle {
		return false
	}
	if g.fails++; g.fails < 3 {
		return false
	}
	*g = gatewayWatch{}
	return true
}

func (g *gatewayWatch) dead() bool {
	idle := time.Now().Unix()-lastPanelUse.Load() > 20
	return g.check(gatewayOf(readFile("/proc/net/route"), apIface), idle)
}
