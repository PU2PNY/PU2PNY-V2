package main

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestR21ParseCommands(t *testing.T) {
	for _, x := range []struct {
		mode, dst, dgid string
		group           bool
		want            string
	}{
		{"DSTAR", "DMR", "", false, "DMR 0"}, {"DSTAR", "C4FM", "", false, "YSF 0"}, {"DSTAR", "MEM3", "", false, " 3"},
		{"DSTAR", "CQCQCQ", "", false, ""}, {"DSTAR", "XLX026DL", "", false, ""}, {"DSTAR", "MEM0", "", false, ""}, {"DSTAR", "MEM12", "", false, ""}, {"DSTAR", "MEM-", "", false, ""},
		{"DMR", "9002", "", false, "DSTAR 0"}, {"DMR", "9002", "", true, ""}, {"DMR", "9011", "", false, " 1"}, {"DMR", "9019", "", false, " 9"},
		{"DMR", "9000", "", false, ""}, {"DMR", "9006", "", false, ""}, {"DMR", "9010", "", false, ""}, {"DMR", "9020", "", false, ""}, {"DMR", "9990", "", false, ""}, {"DMR", "64003", "", false, ""},
		{"YSF", "", "91", false, "DMR 0"}, {"YSF", "", "85", false, " 5"}, {"YSF", "", "99", false, ""}, {"YSF", "", "12", false, ""}, {"YSF", "", "0", false, ""}, {"YSF", "", "90", false, ""},
		{"P25", "9001", "", true, "DMR 0"}, {"NXDN", "9014", "", true, " 4"}, {"P25", "10200", "", true, ""},
	} {
		c, ok := parseRFCommand(x.mode, x.dst, x.dgid, x.group)
		got := ""
		if ok {
			got = fmt.Sprintf("%s %d", c.Mode, c.Memory)
		}
		if got != x.want {
			t.Errorf("%s %q dg=%s: %q, esperado %q", x.mode, x.dst, x.dgid, got, x.want)
		}
	}
}

func r21Setup(t *testing.T) (*atomic.Int32, func(string, string, string) (int, map[string]any)) {
	cl := authEnv(t)("192.168.0.10")
	r20Reset()
	var n atomic.Int32
	oa, ot := rfCmdApply, rfCmdTail
	rfCmdApply, rfCmdTail = func() { n.Add(1) }, 60*time.Millisecond
	t.Cleanup(func() { rfCmdApply, rfCmdTail = oa, ot; r20Reset() })
	c := loadConfig()
	c.Callsign, c.DMRID = "PU2PNY", "7241465"
	c.Profiles["DMR"] = ProtocolProfile{Protocol: "DMR", RXHz: 433500000, TXHz: 433500000, ServerName: "BM_7242", ServerAddress: "a.b", ServerPort: 62031, ServerPassword: "segredoBM", NetworkKind: "BrandMeister", DMRSlot: "2"}
	ds := ProtocolProfile{Protocol: "DSTAR", RXHz: 433600000, TXHz: 433600000, ServerName: "XLX026", ServerAddress: "x", NetworkKind: "D-Star", Module: "D"}
	c.Profiles["DSTAR"] = ds
	applyProfileToConfig(&c, ds)
	if err := saveConfig(c); err != nil {
		t.Fatal(err)
	}
	return &n, func(m, p, b string) (int, map[string]any) { return cl.do(m, p, b) }
}

func r21Wait(t *testing.T, n *atomic.Int32, want int32) {
	for i := 0; i < 60 && (n.Load() != want || rfCmdBusy.Load()); i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if n.Load() != want {
		t.Fatalf("trocas: %d, esperado %d", n.Load(), want)
	}
}

func TestR21ModeChangesOnlyAfterPTTAndOnlyForOwner(t *testing.T) {
	n, _ := r21Setup(t)
	start := `{"D-Star":{"source":"%s","action":"start","src_callsign":"%s","src_ext":"","dst_callsign":"DMR","reflector":""}}`
	end := []byte(`{"D-Star":{"action":"end","duration":1,"ber":0}}`)
	for _, x := range [][2]string{{"rf", "PY2XXX"}, {"network", "PU2PNY"}} {
		recordMQTTMessage("host/json", []byte(fmt.Sprintf(start, x[0], x[1])))
		recordMQTTMessage("host/json", end)
	}
	time.Sleep(150 * time.Millisecond)
	if n.Load() != 0 {
		t.Fatal("obedeceu a quem não é o dono")
	}
	recordMQTTMessage("host/json", []byte(fmt.Sprintf(start, "rf", "PU2PNY")))
	time.Sleep(150 * time.Millisecond)
	if n.Load() != 0 {
		t.Fatal("trocou com o PTT apertado")
	}
	recordMQTTMessage("host/json", end)
	r21Wait(t, n, 1)
	c := loadConfig()
	if c.Protocol != "DMR" || c.ServerName != "BM_7242" || c.ServerPassword != "segredoBM" || c.RXHz != 433500000 {
		t.Fatalf("%s %s", c.Protocol, c.ServerName)
	}
	// and back, by DMR private call
	recordMQTTMessage("host/json", []byte(`{"DMR":{"source":"rf","action":"start","slot":2,"src_id":7241465,"dst_id":9002,"group":"no","src_info":"PU2PNY"}}`))
	recordMQTTMessage("host/json", []byte(`{"DMR":{"action":"end","slot":2,"duration":1}}`))
	r21Wait(t, n, 2)
	if c := loadConfig(); c.Protocol != "DSTAR" || c.Module != "D" {
		t.Fatalf("%s %s", c.Protocol, c.Module)
	}
	lastRFMu.Lock()
	defer lastRFMu.Unlock()
	if lastRFDest["DMR"] == "9002" {
		t.Fatal("o comando virou o TG mostrado")
	}
}

func TestR21MemoriesAndSwitch(t *testing.T) {
	n, do := r21Setup(t)
	if code, b := do("POST", "/api/rf/commands", `{"action":"store","n":1,"name":"Meu XLX"}`); code != 200 || len(b["slots"].([]any)) != 1 {
		t.Fatalf("%d %v", code, b)
	}
	c := loadConfig()
	p := c.Profiles["DMR"]
	applyProfileToConfig(&c, p)
	_ = saveConfig(c)
	if code, _ := do("POST", "/api/rf/commands", `{"action":"store","n":2}`); code != 200 {
		t.Fatal(code)
	}
	if _, b := do("GET", "/api/rf/commands", ""); strings.Contains(fmt.Sprint(b), "segredo") {
		t.Fatal("senha apareceu na resposta")
	}
	if msg, ok := runRFCommand(rfCommand{Memory: 1}); !ok || loadConfig().Module != "D" {
		t.Fatal(msg)
	}
	if loadConfig().ServerPassword != "" {
		t.Fatal("a senha de um servidor foi para outro")
	}
	if msg, ok := runRFCommand(rfCommand{Memory: 2}); !ok || loadConfig().ServerPassword != "segredoBM" {
		t.Fatal(msg)
	}
	for _, x := range []rfCommand{{Memory: 7}, {Mode: "P25"}, {Mode: "DMR"}} {
		if msg, ok := runRFCommand(x); ok {
			t.Errorf("%+v: %s", x, msg)
		}
	}
	if n.Load() != 2 {
		t.Fatal(n.Load())
	}
	_, _ = do("POST", "/api/rf/commands", `{"action":"toggle","enabled":false}`)
	if noteRFCommand(loadConfig(), "DMR", "PU2PNY", "7241465", "9011", "", false) {
		t.Fatal("obedeceu com os comandos desligados")
	}
	for _, b := range []string{`{"action":"store","n":0}`, `{"action":"store","n":10}`, `{"action":"x","n":1}`} {
		if code, _ := do("POST", "/api/rf/commands", b); code != 400 {
			t.Errorf("%s: %d", b, code)
		}
	}
	if code, b := do("POST", "/api/rf/commands", `{"action":"delete","n":1}`); code != 200 || len(b["slots"].([]any)) != 1 {
		t.Fatalf("%d %v", code, b)
	}
}

func TestR21NeverCutsAnotherCall(t *testing.T) {
	n, _ := r21Setup(t)
	ol := rfCmdLimit
	rfCmdTail, rfCmdLimit = 200*time.Millisecond, 900*time.Millisecond
	defer func() { rfCmdLimit = ol }()
	start := []byte(`{"D-Star":{"source":"rf","action":"start","src_callsign":"PU2PNY","src_ext":"","dst_callsign":"DMR","reflector":""}}`)
	other := []byte(`{"D-Star":{"source":"network","action":"start","src_callsign":"PY2XXX","src_ext":"","dst_callsign":"CQCQCQ","reflector":"XLX026"}}`)
	end := []byte(`{"D-Star":{"action":"end","duration":1}}`)
	recordMQTTMessage("host/json", start)
	recordMQTTMessage("host/json", end)
	time.Sleep(80 * time.Millisecond)
	recordMQTTMessage("host/json", other) // someone answers before the change
	time.Sleep(400 * time.Millisecond)
	if n.Load() != 0 {
		t.Fatal("cortou a conversa de outra estação")
	}
	recordMQTTMessage("host/json", end)
	r21Wait(t, n, 1)
	// PTT never released: gives up
	recordMQTTMessage("host/json", []byte(`{"DMR":{"source":"rf","action":"start","slot":2,"src_id":7241465,"dst_id":9002,"group":"no","src_info":"PU2PNY"}}`))
	for i := 0; i < 500 && rfCmdBusy.Load(); i++ { // a slow machine takes longer to give up
		time.Sleep(20 * time.Millisecond)
	}
	if n.Load() != 1 || rfCmdBusy.Load() {
		t.Fatal("trocou com o PTT apertado")
	}
}

func TestR21MemoryInUseIsNotRestarted(t *testing.T) {
	n, do := r21Setup(t)
	_, _ = do("POST", "/api/rf/commands", `{"action":"store","n":1}`)
	old := dstarLogP
	dstarLogP = t.TempDir() + "/d.log"
	defer func() { dstarLogP = old }()
	_ = os.WriteFile(dstarLogP, []byte("DCS link to XLX026 D established\n"), 0o644)
	if msg, ok := runRFCommand(rfCommand{Memory: 1}); ok || n.Load() != 0 {
		t.Fatal(msg)
	}
	_ = os.WriteFile(dstarLogP, []byte("DCS link to XLX300 A established\n"), 0o644)
	if msg, ok := runRFCommand(rfCommand{Memory: 1}); !ok {
		t.Fatal(msg)
	}
}

func TestR21ScreenTime(t *testing.T) {
	cl := authEnv(t)("192.168.0.10")
	r20Reset()
	defer r20Reset()
	var mu sync.Mutex
	var sent []bool
	os1 := screenSend
	screenSend = func(_ DisplayConfig, on bool) { mu.Lock(); sent = append(sent, on); mu.Unlock() }
	defer func() { screenSend = os1; screenWake() }()
	got := func() string { mu.Lock(); defer mu.Unlock(); s := fmt.Sprint(sent); sent = nil; return s }

	d := defaultDisplayConfig()
	d.Type, d.ScreenType = "nextion", "nextion"
	if err := saveDisplayConfig(d); err != nil {
		t.Fatal(err)
	}
	screenWake()
	if screenStep(time.Now().Add(9 * time.Hour)); got() != "[]" {
		t.Fatal("apagou sem ninguém pedir")
	}
	for _, bad := range []string{`{"minutes":-1}`, `{"minutes":1441}`, `{"minutes":1.5}`, `{"minutes":"5"}`} {
		if code, _ := cl.do("POST", "/api/display/screen-on", bad); code != 400 {
			t.Fatal(bad, code)
		}
	}
	for m, want := range map[int]string{1: "1 minuto ", 7: "7 minutos ", 60: "1 hora ", 90: "90 minutos ", 180: "3 horas ", 1440: "24 horas "} {
		code, b := cl.do("POST", "/api/display/screen-on", fmt.Sprintf(`{"minutes":%d}`, m))
		if code != 200 || loadDisplayConfig().ScreenOnMin != m || !strings.Contains(fmt.Sprint(b["message"]), want) {
			t.Fatal(m, code, b)
		}
	}
	if code, b := cl.do("POST", "/api/display/screen-on", `{"minutes":10}`); code != 200 || b["screen_on_min"] != 10.0 {
		t.Fatalf("%d %v", code, b)
	}
	now := time.Now()
	if screenStep(now.Add(9 * time.Minute)); got() != "[]" {
		t.Fatal("apagou cedo")
	}
	if screenStep(now.Add(11 * time.Minute)); got() != "[false]" || !screenIsDark() {
		t.Fatal("não apagou")
	}
	if screenStep(now.Add(11*time.Minute + 5*time.Second)); got() != "[]" {
		t.Fatal("repete sem parar")
	}
	recordMQTTMessage("host/json", []byte(`{"DMR":{"source":"network","action":"start","slot":2,"src_id":7241465,"dst_id":6,"group":"yes","src_info":"PY2XXX"}}`))
	if screenIsDark() {
		t.Fatal("a chamada não acendeu a tela")
	}
	time.Sleep(50 * time.Millisecond) // the wake runs on its own while the call is on
	if screenStep(now.Add(5 * time.Hour)); screenIsDark() {
		t.Fatal("apagou durante a conversa")
	}
	recordMQTTMessage("host/json", []byte(`{"DMR":{"action":"end","slot":2,"duration":1}}`))
	screenMu.Lock()
	screenLast = time.Now().Add(-11 * time.Minute)
	screenMu.Unlock()
	if screenStep(time.Now()); !screenIsDark() {
		t.Fatal("não apagou depois da conversa")
	}
	got()
	if _, _ = cl.do("POST", "/api/display/screen-on", `{"minutes":0}`); screenIsDark() || loadDisplayConfig().ScreenOnMin != 0 {
		t.Fatal("sempre ligada não acendeu")
	}
	time.Sleep(50 * time.Millisecond)
	if s := got(); s != "[true]" {
		t.Fatal(s)
	}
}
