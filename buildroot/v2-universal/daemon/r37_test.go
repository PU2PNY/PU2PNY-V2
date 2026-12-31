package main

import (
	"bytes"
	"encoding/json"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// One more person joins a group call that is going on, called by who did not start it.
func TestR37AddToGroupCall(t *testing.T) {
	for _, relayOnly := range []bool{false, true} {
		srv := directServerForTest(t)
		var h []*fakeHost
		var n []*directNode
		for _, x := range []string{"PU2AAA", "PU2BBB", "PU2CCC", "PU2DDD"} {
			f := &fakeHost{proto: "DMR", policy: "accept"}
			h, n = append(h, f), append(n, station(t, srv, x, f, relayOnly))
		}
		available(t, n...)
		a, b, c, d := n[0], n[1], n[2], n[3]
		if b.Invite("PU2DDD") == nil {
			t.Fatal("adicionou sem chamada")
		}
		if err := a.Call([]string{"PU2BBB", "PU2CCC"}, "Clube", "0123456789abcdef"); err != nil {
			t.Fatal(err)
		}
		both := func(x *directNode, want int) func() bool {
			return func() bool { return strings.Count(members(x), `"connected"`) == want }
		}
		for _, x := range []*directNode{a, b, c} {
			until(t, "grupo ligado", both(x, 2))
		}
		if b.Invite("PU2CCC") == nil || b.Invite("PU2BBB") == nil || b.Invite("../") == nil {
			t.Fatal("adicionou quem já está, ou um indicativo inválido")
		}
		if err := b.Invite("pu2ddd"); err != nil {
			t.Fatal(err)
		}
		for _, x := range n {
			until(t, "os quatro ligados", both(x, 3))
		}
		if g := d.Snapshot(); g["group"] != "Clube" || g["group_id"] != "0123456789abcdef" || g["people"] != 4 {
			t.Fatal(g)
		}
		h[3].out(dmrFrame(1, false)) // the new one talks and everybody hears
		for i := 0; i < 3; i++ {
			until(t, "ouvir o novo", func() bool { return h[i].count() == 1 })
		}
		if _, _, _, call := a.fullStatus("PU2DDD"); call != "group" {
			t.Fatal("em conversa", call)
		}
		a.Hangup()
		until(t, "os outros continuam", both(d, 2))
	}
}

// Without the packet that introduces them, two people of the same group would never hear
// each other.
func TestR37GroupMeetsWithLoss(t *testing.T) {
	srv := directServerForTest(t)
	var n []*directNode
	for i, x := range []string{"PU2AAA", "PU2BBB", "PU2CCC"} {
		n = append(n, station(t, srv, x, &fakeHost{proto: "DMR", policy: "accept"}))
		n[i].mu.Lock()
		n[i].lose = func() bool { return rand.IntN(4) == 0 }
		n[i].mu.Unlock()
	}
	available(t, n...)
	_ = n[0].Call([]string{"PU2BBB", "PU2CCC"}, "Clube")
	for _, x := range n {
		t.Cleanup(func() { t.Log(x.name, members(x), x.last) })
		until(t, "todos com todos", func() bool { return strings.Count(members(x), `"connected"`) == 2 })
	}
	// Two of them lose each other for a moment, while both go on with the first one.
	for _, x := range [][2]int{{1, 2}, {2, 1}} {
		a, b := n[x[0]], n[x[1]].name
		a.setMember(a.session, b, "left", "perdeu a conexão")
		a.mu.Lock()
		a.session.Members[b].apart = true
		a.mu.Unlock()
	}
	for _, x := range n[1:] {
		until(t, "os dois se reencontram", func() bool { return strings.Count(members(x), `"connected"`) == 2 })
	}
	n[2].Hangup() // who hangs up is not brought back
	until(t, "saiu", func() bool { return !strings.Contains(members(n[1]), `"PU2CCC","note":"","path"`) })
	time.Sleep(3 * quick.ka)
	if n[2].Snapshot()["state"] != "idle" || strings.Count(members(n[1]), `"connected"`) != 1 {
		t.Fatal("voltou depois de desligar", members(n[1]))
	}
}

func TestR37FileReachesTheWholeGroup(t *testing.T) {
	env := authEnv(t)
	chat = chatBox{}
	defer func() {
		direct.node = nil
		chat.mu.Lock()
		chat.ready = false
		chat.mu.Unlock()
		filesMu.Lock()
		files = map[string]*directFile{}
		filesMu.Unlock()
	}()
	srv := directServerForTest(t)
	ha, hb, hc := &fakeHost{proto: "DMR"}, &fakeHost{proto: "DMR", policy: "accept"}, &fileHost{fakeHost: fakeHost{proto: "DMR", policy: "accept"}}
	a, b, c := station(t, srv, "PU2AAA", ha), station(t, srv, "PU2BBB", hb), stationOf(t, srv, "PU2CCC", hc)
	hc.n = c
	available(t, a, b, c)
	const gid = "0123456789abcdef"
	// Nobody here has the group saved: before, the file was thrown away without a word.
	_ = a.Call([]string{"PU2BBB"}, "Clube", gid)
	until(t, "ligar", func() bool { return a.Snapshot()["state"] == "active" })
	if err := a.Invite("PU2CCC"); err != nil {
		t.Fatal(err)
	}
	until(t, "o convidado entrar", func() bool { _, to := a.recipients("#" + gid); return len(to) == 2 && c.inCall("PU2AAA") != nil })
	data := bytes.Repeat([]byte("73 "), 5000)
	if err := sendFile(a, "#"+gid, "foto.jpg", "image/jpeg", data); err != nil {
		t.Fatal(err)
	}
	until(t, "B recebe a oferta", func() bool {
		hb.mu.Lock()
		defer hb.mu.Unlock()
		return strings.Contains(strings.Join(hb.events, " "), "textF:PU2AAA=")
	})
	until(t, "o convidado recebe o arquivo", func() bool {
		filesMu.Lock()
		defer filesMu.Unlock()
		for k, f := range files {
			if strings.HasPrefix(k, "PU2AAA/") && f.ready && f.conv == "#"+gid && bytes.Equal(f.data, data) {
				return true
			}
		}
		return false
	})
	if err := sendChat(a, "#"+gid, "bom dia a todos"); err != nil {
		t.Fatal(err)
	}
	until(t, "a mensagem terminar", func() bool { chat.mu.Lock(); defer chat.mu.Unlock(); return len(chat.busy) == 0 })
	direct.node = a
	_, m := env("192.168.0.10").do("GET", "/api/direct", "")
	if s := marshalCompact(m); !strings.Contains(s, `"guest":true`) || !strings.Contains(s, `"group_id":"`+gid) {
		t.Fatal(s)
	}
}

// Caller with an older version: it does not send the id of the group in the invitation.
func TestR37OldCallerGroup(t *testing.T) {
	_ = authEnv(t)
	n := station(t, "", "PU2AAA", &fakeHost{proto: "DMR"})
	n.mu.Lock()
	n.session = &directSession{ID: "x", Group: "Clube", Proto: "DMR", Members: map[string]*directMember{"PU2BBB": {Name: "PU2BBB", State: "connected", live: true, at: time.Now()}}, Began: time.Now()}
	n.mu.Unlock()
	adoptGroup(n, "PU2ZZZ", "0123456789abcdef")
	if callGroup(n).ID != "" {
		t.Fatal("quem não está na chamada escolheu o grupo")
	}
	adoptGroup(n, "PU2BBB", "0123456789abcdef")
	if g := groupOf(n, "0123456789abcdef"); g == nil || !g.has("PU2BBB") {
		t.Fatal("grupo")
	}
}

func TestR37ManualServers(t *testing.T) {
	c := authEnv(t)("192.168.0.10")
	mm := t.TempDir()
	old := mmdvmDir
	mmdvmDir = mm
	defer func() { mmdvmDir = old }()
	_ = os.MkdirAll(hostsDataDir(), 0o755)
	host := func(name, text string) { _ = os.WriteFile(filepath.Join(hostsDataDir(), name), []byte(text), 0o644) }
	host("XLXHosts.txt", "026;82.152.175.30;4003\n")
	host("DCS_Hosts.txt", "XLX777 9.9.9.9\nDCS001 1.1.1.1\n")
	host("P25Hosts.txt", "10200 p25.example 41000\n")
	conf := defaultConfig()
	conf.Callsign, conf.DMRID, conf.RXHz, conf.TXHz, conf.UseMode = "PU2PNY", "7241465", 438800000, 438800000, "hotspot"
	_ = saveConfig(conf)
	for _, x := range []struct {
		body string
		file string
		want []string
	}{
		{`"protocol":"DMR","network_kind":"XLX","server_name":"xlx777","server_address":"meu.xlx.net","server_port":62031,"module":"F"`, "DMRGateway.ini", []string{"Startup=777", "Port=62031", "Module=F", mm + "/XLXHosts.txt"}},
		{`"protocol":"DMR","network_kind":"DMR","server_name":"Clube SP","server_address":"dmr.clube.sp","server_port":55555,"dmr_slot":"2","dmr_slot2_tgs":"7240"`, "DMRGateway.ini", []string{"Address=dmr.clube.sp", "Port=55555"}},
		{`"protocol":"DSTAR","server_name":"XLX777","server_address":"meu.xlx.net","module":"F"`, "dstargateway.cfg", []string{"reflector=XLX777 F"}},
		{`"protocol":"YSF","network_kind":"YSF","server_name":"BR-CLUBE","server_address":"ysf.clube.sp","server_port":42001`, "YSFGateway.ini", []string{"Startup=BR-CLUBE"}},
		{`"protocol":"YSF","network_kind":"FCS","server_name":"FCS00112"`, "YSFGateway.ini", []string{"Startup=FCS00112"}},
		{`"protocol":"YSF","network_kind":"DG-ID","server_name":"BR-CLUBE","server_address":"ysf.clube.sp","server_port":42001,"dgid":32`, "DGIdGateway.ini", []string{"[DGId=32]", "Name=BR-CLUBE", "YSFHosts.json"}},
		{`"protocol":"P25","server_name":"724","server_address":"p25.clube.sp","server_port":41001`, "P25Gateway.ini", []string{"Static=724", "HostsFile1=" + mm + "/P25Hosts.json", "HostsFile2="}},
		{`"protocol":"NXDN","server_name":"725","server_address":"nxdn.clube.sp","server_port":41401`, "NXDNGateway.ini", []string{"Static=725", mm + "/NXDNHosts.json"}},
		{`"protocol":"M17","server_name":"M17-SPO","server_address":"m17.clube.sp","server_port":17001,"module":"B"`, "M17Gateway.ini", []string{"Startup=M17-SPO B", "HostsFile1=" + mm + "/M17Hosts.txt"}},
	} {
		code, b := c.do("POST", "/api/protocol/profiles", `{"action":"save","activate":false,"manual":true,"rx":"438.800",`+x.body+`}`)
		if code != 200 {
			t.Fatal(x.body, code, b)
		}
		var in struct{ Protocol string }
		_ = json.Unmarshal([]byte("{"+x.body+"}"), &in)
		cc := loadConfig()
		applyProfileToConfig(&cc, cc.Profiles[in.Protocol])
		if err := writeAllRadioConfigs(cc); err != nil {
			t.Fatal(err)
		}
		text := readFile(filepath.Join(mm, x.file))
		for _, w := range x.want {
			if !strings.Contains(text, w) {
				t.Errorf("%s: falta %q\n%s", x.body, w, text)
			}
		}
		if in.Protocol == "DSTAR" && !strings.HasPrefix(readFile(filepath.Join(hostsDataDir(), "DCS_Hosts.txt")), manualMark+"\nXLX777 meu.xlx.net L\nXLX777 9.9.9.9\n") {
			t.Error("lista do D-Star")
		}
	}
	if s := readFile(filepath.Join(mm, "XLXHosts.txt")); !strings.HasPrefix(s, "777;meu.xlx.net;4001\n026;") {
		t.Fatal(s)
	}
	if s := readFile(filepath.Join(mm, "P25Hosts.json")); !strings.Contains(s, `"designator":724`) || !strings.Contains(s, "p25.clube.sp") {
		t.Fatal(s)
	}
	cc := loadConfig()
	cc.Manual = false
	applyDStarManual(cc)
	if strings.Contains(readFile(filepath.Join(hostsDataDir(), "DCS_Hosts.txt")), "meu.xlx.net") {
		t.Fatal("o refletor digitado ficou na lista pública")
	}
	for _, b := range []string{
		`"protocol":"DMR","network_kind":"XLX","server_name":"meu","server_address":"a.b","server_port":62030`,
		`"protocol":"DMR","server_name":"x","server_address":"a.b\nPassword=1","server_port":62031`,
		`"protocol":"DMR","server_name":"x","server_address":"http://a.b","server_port":62031`,
		`"protocol":"DMR","server_name":"x","server_address":"a.b"`,
		`"protocol":"P25","server_name":"abc","server_address":"a.b","server_port":41000`,
		`"protocol":"YSF","network_kind":"DG-ID","server_name":"BR-X","server_address":"a.b","server_port":42000,"dgid":120`,
	} {
		if code, _ := c.do("POST", "/api/protocol/profiles", `{"action":"save","activate":false,"manual":true,"rx":"438.800",`+b+`}`); code != 400 {
			t.Error(b, code)
		}
	}
}

// The three profiles of the example of Dario: XLX, BrandMeister and TGIF, all in DMR.
func TestR37ProfilesInsideDMR(t *testing.T) {
	n, do := r21Setup(t)
	before := loadConfig()
	save := func(slot int, body string) {
		t.Helper()
		if code, b := do("POST", "/api/protocol/profiles", `{"action":"slot","protocol":"DMR","rx":"438.800","dmr_slot":"2","color_code":1,"slot":`+string(rune('0'+slot))+`,`+body+`}`); code != 200 {
			t.Fatal(code, b)
		}
	}
	save(1, `"network_kind":"XLX","server_name":"XLX026","server_address":"82.152.175.30","server_port":62030,"module":"C"`)
	save(2, `"slot_name":"BM Brasil","network_kind":"BrandMeister","server_name":"BM_7242","server_address":"7242.master.brandmeister.network","server_port":62031,"server_password":"senhaBM"`)
	save(3, `"network_kind":"TGIF","server_name":"TGIF_Network","server_address":"tgif.network","server_port":62031,"server_password":"senhaTGIF"`)
	if n.Load() != 0 || loadConfig().ServerName != before.ServerName {
		t.Fatal("salvar um perfil mexeu no que está no ar")
	}
	save(2, `"slot_name":"BM Brasil","network_kind":"BrandMeister","server_name":"BM_7242","server_address":"7242.master.brandmeister.network","server_port":62031,"dmr_slot2_tgs":"724"`)
	for i, want := range []string{"", "senhaBM", "senhaTGIF"} {
		cmd, ok := parseRFCommand("DMR", []string{"9011", "9012", "9013"}[i], "", false)
		if msg, done := runRFCommand(cmd); !ok || !done || loadConfig().ServerPassword != want {
			t.Fatal(i, msg, loadConfig().ServerPassword)
		}
	}
	_, b := do("GET", "/api/rf/commands", "")
	s := marshalCompact(b)
	if strings.Contains(s, "senha") || strings.Count(s, `"active":true`) != 1 || !strings.Contains(s, `"BM Brasil"`) {
		t.Fatal(s)
	}
	for _, x := range []string{`"slot":0,"protocol":"DMR"`, `"slot":10,"protocol":"DMR"`, `"slot":1,"protocol":"FM"`} {
		if code, _ := do("POST", "/api/protocol/profiles", `{"action":"slot","rx":"438.800","server_name":"X","server_address":"a.b","server_port":1,`+x+`}`); code == 200 {
			t.Error(x)
		}
	}
}

// Saving the configuration while the lists are downloaded must not stop the hotspot, and
// the typed server stays in the list of the gateway.
func TestR37ListsWhileSaving(t *testing.T) {
	_ = authEnv(t)
	old, src := mmdvmDir, upstreamHostSources
	mmdvmDir, upstreamHostSources = t.TempDir(), nil
	defer func() { mmdvmDir, upstreamHostSources = old, src }()
	_ = os.MkdirAll(hostsDataDir(), 0o755)
	c := defaultConfig()
	c.Callsign, c.DMRID, c.RXHz, c.TXHz, c.UseMode = "PU2PNY", "7241465", 438800000, 438800000, "hotspot"
	c.Protocol, c.NetworkKind, c.ServerName, c.ServerAddress, c.ServerPort, c.Manual = "YSF", "DG-ID", "BR-CLUBE", "ysf.clube.sp", 42001, true
	_ = saveConfig(c)
	done := make(chan bool, 2)
	for _, f := range []func(){func() { _, _ = refreshHostfiles() }, func() { _ = saveConfig(c) }} {
		go func() {
			for i := 0; i < 60; i++ {
				f()
			}
			done <- true
		}()
	}
	for i := 0; i < 2; i++ {
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			t.Fatal("o hotspot travou")
		}
	}
	_, _ = refreshHostfiles()
	if !strings.Contains(readFile(filepath.Join(hostsDataDir(), "YSFHosts.json")), "ysf.clube.sp") {
		t.Fatal("o servidor digitado sumiu da lista")
	}
}
