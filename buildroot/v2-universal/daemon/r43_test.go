package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const r43Board = "MMDVM_HS_Dual_Hat-v1.5.2 20201108 14.7456MHz dual ADF7021 FW by CA6JAU"

func TestR43SatelliteFrequency(t *testing.T) {
	from := authEnv(t)
	home := from("192.168.0.10")
	d := t.TempDir()
	oldFW, oldLog, oldUp := modemFWCacheFile, radioHostLog, radioHostUp
	t.Cleanup(func() { modemFWCacheFile, radioHostLog, radioHostUp = oldFW, oldLog, oldUp })
	modemFWCacheFile, radioHostLog = filepath.Join(d, "fw"), filepath.Join(d, "log")
	up := false
	radioHostUp = func() bool { return up }
	_ = os.WriteFile(modemFWCacheFile, []byte(r43Board), 0o644)
	home.do("POST", "/api/auth", `{"action":"login","password":"pu2pny73","new":"minha antena"}`)
	c := loadConfig()
	c.Callsign, c.DMRID, c.Public, c.RXHz, c.TXHz, c.UseMode = "PU2PNY", "7241465", true, 439125000, 439125000, "hotspot"
	if err := saveConfig(c); err != nil {
		t.Fatal(err)
	}
	save := func(proto, mhz string) (int, string) {
		code, b := home.do("POST", "/api/protocol/profiles", fmt.Sprintf(`{"action":"save","activate":true,"protocol":%q,"rx":%q,"server_name":"XLX026","server_address":"xlx026.net","server_port":62030,"network_kind":"XLX","module":"C","color_code":1,"dmr_slot":"2"}`, proto, mhz))
		return code, fmt.Sprint(b)
	}
	// The choice is free in every protocol: the panel only warns.
	for _, p := range []string{"DSTAR", "DMR", "YSF"} {
		for _, f := range []string{"435.200", "438.000", "145.900", "434.900", "438.800"} {
			if code, b := save(p, f); code != 200 {
				t.Errorf("%s %s: %d %s", p, f, code, b)
			}
		}
	}
	warns := func() any { _, m := home.do("GET", "/api/config", ""); return m["satellite_refused"] }
	if warns() != true {
		t.Error("the panel is not told about the limit")
	}
	// A firmware without the limit, already on the air there, gets no warning.
	c = loadConfig()
	c.RXHz, c.TXHz = 435200000, 435200000
	if up = true; boardRefusesSatellite(c) {
		t.Error("warns a hotspot that works there")
	}
	up = false
	_ = os.WriteFile(modemFWCacheFile, []byte("MMDVM 20240101 (D-Star/DMR) STM32F446"), 0o644)
	if boardRefusesSatellite(c) {
		t.Error("warns another kind of board")
	}
	// The reason is the frequency only when it really is.
	_ = os.WriteFile(radioHostLog, []byte("E: 2027-01-01 18:18:16.046 Received a NAK to the SET_FREQ command from the modem\n"), 0o644)
	if !radioRefusedFreq(c) {
		t.Error("the report of 01/01/2027 was not recognised")
	}
	c.RXHz, c.TXHz = 439125000, 439125000
	if radioRefusedFreq(c) {
		t.Error("blames a good frequency")
	}
}

// With a good frequency, each access mode gives each protocol the rule MMDVM-Host expects.
func TestR43AccessInEveryProtocol(t *testing.T) {
	from := authEnv(t)
	home := from("192.168.0.10")
	home.do("POST", "/api/auth", `{"action":"login","password":"pu2pny73","new":"minha antena"}`)
	sec := map[string]string{"DSTAR": "D-Star", "DMR": "DMR", "YSF": "System Fusion", "P25": "P25", "NXDN": "NXDN"}
	for proto, name := range sec {
		c := loadConfig()
		c.Callsign, c.DMRID, c.Protocol, c.RXHz, c.TXHz = "PU2PNY", "7241465", proto, 439125000, 439125000
		if err := saveConfig(c); err != nil {
			t.Fatal(err)
		}
		for _, mode := range []string{"public", "semi", "private"} {
			if code, b := home.do("POST", "/api/config", `{"access":"`+mode+`","allowed_calls":"PY2AAA"}`); code != 200 {
				t.Fatalf("%s %s: %d %v", proto, mode, code, b)
			}
			s := section(readFile(filepath.Join(mmdvmDir, "MMDVM-Host.ini")), name)
			want := "SelfOnly=1"
			if mode == "public" || mode == "semi" && proto == "DMR" {
				want = "SelfOnly=0"
			}
			list := mode == "semi" && (proto == "DMR" || proto == "DSTAR")
			if !strings.Contains(s, "Enable=1") || !strings.Contains(s, want) || strings.Contains(s, "\nWhiteList=") != list {
				t.Errorf("%s %s:\n%s", proto, mode, s)
			}
		}
	}
}
