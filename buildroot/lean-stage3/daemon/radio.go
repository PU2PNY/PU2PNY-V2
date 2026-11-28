package main

import (
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// Lean Stage-3: service status (BusyBox, no systemd -> pidof), hardware probe,
// Ethernet (eth0, priority over WiFi), and the radio (MMDVMHost) lifecycle.

func procAlive(name string) bool {
	_, err := run(2*time.Second, "pidof", name)
	return err == nil
}

func restartRadio() {
	// Only start the radio once an identity exists; otherwise MMDVMHost would
	// run with N0CALL. The helper starts mosquitto + MMDVMHost from the ini.
	_, _ = run(20*time.Second, "/usr/local/sbin/pu2pny-radio", "restart")
}

func raspberryModel() string {
	for _, p := range []string{"/proc/device-tree/model", "/sys/firmware/devicetree/base/model"} {
		if b, err := os.ReadFile(p); err == nil {
			return strings.TrimRight(string(b), "\x00\n ")
		}
	}
	return ""
}

func hardware() map[string]any {
	_, serr := os.Stat(modemPort)
	detected := serr == nil
	model := ""
	if detected {
		model = "MMDVM_HS (serial)"
	}
	return map[string]any{
		"raspberry_model": raspberryModel(),
		"model":           raspberryModel(),
		"mmdvm": map[string]any{
			"detected": detected, "port": modemPort, "model": model,
		},
	}
}

// ---- Ethernet --------------------------------------------------------------

func readTrim(p string) string { b, _ := os.ReadFile(p); return strings.TrimSpace(string(b)) }

func ethernet() map[string]any {
	const ifc = "eth0"
	base := "/sys/class/net/" + ifc
	if _, err := os.Stat(base); err != nil {
		return map[string]any{"interface": ifc, "present": false, "carrier": false}
	}
	carrier := readTrim(base+"/carrier") == "1"
	spd, _ := strconv.Atoi(readTrim(base + "/speed"))
	m := map[string]any{"interface": ifc, "present": true, "carrier": carrier,
		"operstate": readTrim(base + "/operstate"), "duplex": readTrim(base + "/duplex")}
	if spd > 0 {
		m["speed_mbps"] = spd
	}
	return m
}

func ipv4Of(ifc string) []string {
	out, _ := run(2*time.Second, "sh", "-c", "ip -4 -o addr show dev "+ifc+" 2>/dev/null | awk '{print $4}'")
	var ips []string
	for _, l := range strings.Fields(out) {
		ips = append(ips, strings.SplitN(l, "/", 2)[0])
	}
	return ips
}

// manageEthernet: when a cable is plugged (carrier up) and eth0 has no IP, bring
// it up via DHCP. Ethernet takes priority over WiFi for internet.
func manageEthernet() {
	for {
		e := ethernet()
		if present, _ := e["present"].(bool); present {
			if carrier, _ := e["carrier"].(bool); carrier {
				if len(ipv4Of("eth0")) == 0 {
					_, _ = run(5*time.Second, "ip", "link", "set", "eth0", "up")
					_, _ = run(25*time.Second, "udhcpc", "-i", "eth0", "-n", "-q", "-t", "6")
				}
			}
		}
		time.Sleep(15 * time.Second)
	}
}

// ---- enriched connectivity (wifi + ethernet, eth priority) -----------------

func connectivityV3() map[string]any {
	di := defaultIface()
	eth := ethernet()
	ethIPs := ipv4Of("eth0")
	ethUp := false
	if c, _ := eth["carrier"].(bool); c && len(ethIPs) > 0 {
		ethUp = true
	}
	// client interface preference: eth0 (if up) over wlan0 client
	client := ""
	if ethUp {
		client = "eth0"
	} else if strings.Contains(firstLine(runOut("iw dev wlan0 link")), "Connected to") {
		client = "wlan0"
	}
	online := false
	if di != "" && di != apIface {
		if _, err := run(2*time.Second, "sh", "-c", "ping -c1 -W1 1.1.1.1 >/dev/null 2>&1"); err == nil {
			online = true
		}
	}
	c := map[string]any{
		"default_interface":  di,
		"client_interface":   client,
		"internet":           online,
		"internet_quality":   qual(online),
		"ethernet":           ethUp,
		"ethernet_interface": "eth0",
		"wifi":               client == "wlan0",
	}
	// ipv4 of the active client iface
	if client != "" {
		c["ipv4"] = ipv4Of(client)
	}
	if client == "wlan0" {
		link := runOut("iw dev wlan0 link")
		for _, l := range strings.Split(link, "\n") {
			l = strings.TrimSpace(l)
			if strings.HasPrefix(l, "SSID:") {
				c["wifi_ssid"] = strings.TrimSpace(strings.TrimPrefix(l, "SSID:"))
			}
		}
	}
	return c
}

func qual(online bool) string {
	if online {
		return "Conectada"
	}
	return "Offline"
}
func runOut(cmdline string) string { out, _ := run(3*time.Second, "sh", "-c", cmdline); return out }
func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// ---- handlers --------------------------------------------------------------

func netdiagHandler(w http.ResponseWriter, r *http.Request) {
	gw := ""
	f := strings.Fields(runOut("ip route show default"))
	for i, t := range f {
		if t == "via" && i+1 < len(f) {
			gw = f[i+1]
		}
	}
	lat := ""
	out := runOut("ping -c2 -W1 1.1.1.1 2>/dev/null | awk -F'/' 'END{print $5}'")
	lat = strings.TrimSpace(out)
	metrics := map[string]any{}
	health := "terrible"
	if lat != "" {
		if v, err := strconv.ParseFloat(lat, 64); err == nil {
			metrics["latency_ms"] = int(v + 0.5)
			switch {
			case v < 40:
				health = "best"
			case v < 120:
				health = "good"
			default:
				health = "poor"
			}
		}
	}
	dns := []string{}
	for _, l := range strings.Split(readFile("/etc/resolv.conf"), "\n") {
		if strings.HasPrefix(l, "nameserver ") {
			dns = append(dns, strings.TrimSpace(strings.TrimPrefix(l, "nameserver ")))
		}
	}
	writeJSON(w, 200, map[string]any{"health": health, "metrics": metrics, "gateway": gw,
		"target": "1.1.1.1", "dns_servers": dns, "updated": time.Now().UTC().Format(time.RFC3339)})
}

func hardwareHandler(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, hardware()) }
