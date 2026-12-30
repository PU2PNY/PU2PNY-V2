package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func section(ini, name string) string {
	_, s, _ := strings.Cut(ini, "["+name+"]\n")
	s, _, _ = strings.Cut(s, "\n[")
	return s
}

func TestR18SemiPublic(t *testing.T) {
	from := authEnv(t)
	home := from("192.168.0.10")
	_ = os.MkdirAll(hostsDataDir(), 0o755)
	_ = os.WriteFile(radioIDPath(), []byte("7241111;PY2AAA;\n7241112;PY2AAA;\n7242222;PY2BBB;\n"), 0o644)
	c := loadConfig()
	c.Callsign, c.DMRID, c.Public = "PU2PNY", "7241465", true
	if err := saveConfig(c); err != nil {
		t.Fatal(err)
	}
	ini := func() string { return readFile(filepath.Join(mmdvmDir, "MMDVM-Host.ini")) }
	home.do("POST", "/api/auth", `{"action":"login","password":"pu2pny73","new":"minha antena"}`)
	public := ini()
	if code, _ := home.do("POST", "/api/config", `{"access":"semi","allowed_calls":""}`); code != 400 {
		t.Errorf("empty list accepted: %d", code)
	}
	if code, _ := home.do("POST", "/api/config", `{"access":"semi","allowed_calls":"py2aaa, X"}`); code != 400 {
		t.Errorf("bad callsign accepted: %d", code)
	}
	code, body := home.do("POST", "/api/config", `{"access":"semi","allowed_calls":"py2aaa PY2BBB, PY2ZZZ 7249999"}`)
	if code != 200 {
		t.Fatalf("semi refused: %d %v", code, body)
	}
	raw, _ := json.Marshal(body)
	if !strings.Contains(string(raw), `"unresolved":["PY2ZZZ"]`) {
		t.Errorf("unknown callsign not reported: %s", raw)
	}
	ds, dmr, ysf := section(ini(), "D-Star"), section(ini(), "DMR"), section(ini(), "System Fusion")
	if !strings.Contains(ds, "SelfOnly=1\nWhiteList=PY2AAA,PY2BBB,PY2ZZZ\n") {
		t.Errorf("D-Star: %s", ds)
	}
	if !strings.Contains(dmr, "SelfOnly=0\nWhiteList=7241465,7249999,7241111,7241112,7242222\n") {
		t.Errorf("DMR: %s", dmr)
	}
	if !strings.Contains(ysf, "SelfOnly=1") {
		t.Errorf("YSF must stay private: %s", ysf)
	}
	if code, _ := home.do("POST", "/api/config", `{"access":"private"}`); code != 200 {
		t.Fatal(code)
	}
	if s := ini(); strings.Contains(s, "\nWhiteList=") || !strings.Contains(section(s, "DMR"), "SelfOnly=1") {
		t.Error("private still carries the list")
	}
	if len(loadConfig().AllowedCalls) != 4 {
		t.Error("list forgotten when switching mode")
	}
	if code, _ := home.do("POST", "/api/config", `{"public":true}`); code != 200 || ini() != public {
		t.Error("public differs from the configuration before the change")
	}
}

func TestR18OwnerIsAlwaysInTheList(t *testing.T) {
	setupTestEnv(t)
	for id, own := range map[string]string{"7241465": "7241465", "72414651": "7241465", "724146501": "7241465"} {
		so, l := dmrAccess(Config{DMRID: id, SemiPublic: true, AllowedCalls: []string{"PY2NOBODY"}})
		if so != 0 || l != "WhiteList="+own+"\n" {
			t.Errorf("%s: %d %q", id, so, l)
		}
	}
	if so, l := dmrAccess(Config{SemiPublic: true}); so != 1 || l != "" {
		t.Errorf("no owner ID must stay closed: %d %q", so, l)
	}
	long := make([]string, 60)
	for i := range long {
		long[i] = "PY2ABCDE"
	}
	for _, l := range strings.Split(whiteListLines(long), "\n") {
		if len(l) > 480 {
			t.Errorf("line too long for MMDVM-Host: %d", len(l))
		}
	}
}

func TestR18GatewayWatch(t *testing.T) {
	op, oi := pingHost, watchInternet
	t.Cleanup(func() { pingHost, watchInternet = op, oi })
	up, ping := false, false
	watchInternet = func() bool { return up }
	pingHost = func(string) bool { return ping }
	var g gatewayWatch
	for i := 0; i < 10; i++ {
		if g.check("192.168.0.1", true) {
			t.Fatal("a router that never answered must not cause reconnections")
		}
	}
	ping = true
	g.check("192.168.0.1", true)
	ping = false
	if g.check("192.168.0.1", true) || g.check("192.168.0.1", true) || g.check("192.168.0.1", false) {
		t.Fatal("reconnected too early or with the panel in use")
	}
	if !g.check("192.168.0.1", true) {
		t.Fatal("dead link not detected")
	}
	table := "Iface\tDestination\tGateway\tFlags\nwlan0\t00000000\t0144A8C0\t0003\n"
	if gw := gatewayOf(table, "wlan0"); gw != "192.168.68.1" {
		t.Errorf("gateway %q", gw)
	}
}

func TestR18ListsDownloadInBackground(t *testing.T) {
	from := authEnv(t)
	code, body := from("192.168.0.10").do("GET", "/api/servers?protocol=YSF", "")
	if code != http.StatusOK || body["hosts_sync"] == nil {
		t.Errorf("list status missing: %d", code)
	}
}

func TestR18NextionProbe(t *testing.T) {
	os1, oh, ow := nxSend, nxHostOn, nxWait
	t.Cleanup(func() { nxSend, nxHostOn, nxWait = os1, oh, ow })
	nxHostOn, nxWait = func() bool { return true }, 60*time.Millisecond
	screen := func(answers map[string]string) {
		nxSend = func(f []byte) {
			if a, ok := answers[strings.TrimRight(string(f), "\xff")]; ok {
				// arrives in pieces and mixed with a touch event, as on the real serial line
				go func() {
					noteNextionReply([]byte("\x65\x00\x01\x01\xff\xff\xff" + a[:1]))
					noteNextionReply([]byte(a[1:] + "\xff\xff\xff"))
				}()
			}
		}
	}
	id := "comok 1,101,NX3224T024_011R,163,61488,E460CB0F0B2A2D36,4194304"
	screen(map[string]string{"connect": id, "page MMDVM": "\x01", "get MMDVM.status.val": "\x71\x11\x00\x00\x00"})
	if n := probeModemNextion(); !n.Found || n.Layout != 3 || !n.HasPage || n.Size != `2,4" 320x240` {
		t.Errorf("L3: %+v", n)
	}
	screen(map[string]string{"connect": id, "page MMDVM": "\x01", "get MMDVM.status.val": "\x1a"})
	if n := probeModemNextion(); !n.Found || n.Layout != 2 || !n.HasPage {
		t.Errorf("simple: %+v", n)
	}
	screen(map[string]string{"connect": id, "page MMDVM": "\x1a", "get MMDVM.status.val": "\x1a"})
	if n := probeModemNextion(); !n.Found || n.HasPage {
		t.Errorf("screen without MMDVM drawing: %+v", n)
	}
	screen(nil)
	if n := probeModemNextion(); n.Found {
		t.Errorf("nothing connected: %+v", n)
	}
}

func TestR18ScreenIsChosenAlone(t *testing.T) {
	l3 := func() nextionInfo { return nextionInfo{Found: true, HasPage: true, Layout: 3} }
	simple := func() nextionInfo { return nextionInfo{Found: true, HasPage: true, Layout: 2} }
	none := func() nextionInfo { return nextionInfo{} }
	blank := func() nextionInfo { return nextionInfo{Found: true, Layout: 2} }
	yes, no := func() bool { return true }, func() bool { return false }
	def := defaultDisplayConfig()
	nx := def
	nx.Type = "nextion"
	off := def
	usb := nx
	usb.Connection, usb.Port = "usb", "/dev/ttyUSB0"
	for _, c := range []struct {
		name      string
		d         DisplayConfig
		untouched bool
		nextion   func() nextionInfo
		oled      func() bool
		change    bool
		typ       string
		layout    int
	}{
		{"new card, L3", def, true, l3, no, true, "nextion", 3},
		{"new card, simple", def, true, simple, yes, true, "nextion", 2},
		{"new card, OLED", def, true, none, yes, true, "oled", 3},
		{"new card, nothing", def, true, none, no, false, "none", 3},
		{"new card, blank Nextion", def, true, blank, yes, false, "none", 3},
		{"saved layout is never changed", nx, false, simple, no, false, "nextion", 3},
		{"right layout kept", nx, false, l3, no, false, "nextion", 3},
		{"no answer keeps the choice", nx, false, none, yes, false, "nextion", 3},
		{"turned off by the owner", off, false, l3, yes, false, "none", 3},
		{"USB left alone", usb, false, simple, no, false, "nextion", 3},
	} {
		d, ch := chooseDisplay(c.d, c.untouched, c.nextion, c.oled)
		if ch != c.change || d.Type != c.typ || d.Layout != c.layout {
			t.Errorf("%s: change=%v type=%s layout=%d", c.name, ch, d.Type, d.Layout)
		}
	}
}
