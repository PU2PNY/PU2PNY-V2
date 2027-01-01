package main

import (
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestR39PasswordChoices(t *testing.T) {
	h := panelTest(t)
	u := &panelUser{h: h, remote: "192.168.0.20"}
	terminal := func(u *panelUser) int { c, _ := u.do("POST", "/api/expert/terminal", `{"command":"id"}`); return c }
	post := func(u *panelUser, body string) int { c, _ := u.do("POST", "/api/auth", body); return c }

	if c := post(u, `{"action":"mode","mode":"factory","password":"errada","accept":true}`); c != 403 {
		t.Fatal("aceitou sem a senha", c)
	}
	if c := post(u, `{"action":"mode","mode":"off","password":"pu2pny73"}`); c != 400 || panelMode() != panelFirst {
		t.Fatal("aceitou sem a pessoa assumir", c)
	}
	// Factory password kept, and saved on this device.
	if c := post(u, `{"action":"mode","mode":"factory","password":"pu2pny73","accept":true,"keep":true}`); c != 200 || terminal(u) != 299 {
		t.Fatal("senha padrão", c)
	}
	other := &panelUser{h: h, remote: "192.168.0.21"}
	if terminal(other) != 401 || post(other, `{"action":"login","password":"x"}`) != 403 || post(other, `{"action":"login","password":"pu2pny73"}`) != 200 || terminal(other) != 299 {
		t.Fatal("entrar com a senha padrão")
	}
	panel.mu.Lock() // the hotspot restarted
	panel.sessions, panel.kept = map[[32]byte]time.Time{}, nil
	panel.mu.Unlock()
	if terminal(u) != 299 || terminal(other) != 401 {
		t.Fatal("aparelho salvo")
	}
	// From the factory one to an own password: the saved device continues, the others leave.
	if c := post(u, `{"action":"change","password":"pu2pny73","new":"minha antena","keep":true}`); c != 200 || panelMode() != panelOwn || terminal(u) != 299 {
		t.Fatal("senha própria", c)
	}
	if post(other, `{"action":"login","password":"pu2pny73"}`) != 403 {
		t.Fatal("a padrão continuou valendo")
	}
	// Without password.
	if c := post(u, `{"action":"mode","mode":"off","password":"minha antena","accept":true}`); c != 200 || terminal(other) != 299 {
		t.Fatal("sem senha", c)
	}
	r := httptest.NewRequest("POST", "http://pu2pny-v2.local/api/expert/terminal", strings.NewReader(`{}`))
	r.Header.Set("Origin", "http://site-de-fora.com")
	w := httptest.NewRecorder()
	if h.ServeHTTP(w, r); w.Code != 403 {
		t.Fatal("uma página da internet alcançou o painel sem senha", w.Code)
	}
	if c := post(other, `{"action":"change","new":"senha de volta"}`); c != 200 || panelMode() != panelOwn || terminal(&panelUser{h: h, remote: "192.168.0.22"}) != 401 {
		t.Fatal("voltar a ter senha", c)
	}
	// A card that cannot be read does not open.
	_ = writeSetupState("panel-mode", []byte("off\n"))
	if panelMode() != panelOwn {
		t.Fatal("a senha própria perdeu para o arquivo")
	}
	// The recovery by the power also undoes the choice.
	_ = setPanelMode(panelOff)
	for i := range recoverBoots {
		countPowerOn("boot" + string(rune('a'+i)))
	}
	if panelMode() != panelFirst {
		t.Fatal("a recuperação não voltou ao começo")
	}
}

func TestR39SavingTheProtocolInUseRestartsTheRadio(t *testing.T) {
	_, do := r21Setup(t)
	c := loadConfig()
	c.Protocol, c.Profiles = "DMR", map[string]ProtocolProfile{}
	if err := saveConfig(c); err != nil {
		t.Fatal(err)
	}
	save := func(proto, body string) any {
		code, b := do("POST", "/api/protocol/profiles", `{"action":"save","activate":false,"protocol":"`+proto+`","rx":"438.800","dmr_slot":"2","color_code":1,`+body+`}`)
		if code != 200 {
			t.Fatal(code, b)
		}
		return b["active"]
	}
	const xlx = `"network_kind":"XLX","server_name":"XLX026","server_address":"82.152.175.30","server_port":62030,"module":"C"`
	if save("DMR", xlx) != true {
		t.Fatal("o rádio ficou no servidor antigo")
	}
	if save("DMR", xlx) != false {
		t.Fatal("reiniciou sem nada ter mudado")
	}
	if save("DSTAR", `"network_kind":"XLX","server_name":"XLX026","server_address":"82.152.175.30","module":"D"`) != false || loadConfig().Protocol != "DMR" {
		t.Fatal("salvar outro protocolo mexeu no rádio")
	}
}

func TestR39RefusedServer(t *testing.T) {
	var s serverRefusals
	c := Config{NetworkKind: "TGIF", ServerAddress: "tgif.network", ServerName: "TGIF_Network"}
	for range refusedLimit - 1 {
		s.record(gatewayLink{State: linkDisconnected, Failed: true, Reason: "login"})
		s.record(gatewayLink{State: linkConnecting})
	}
	s.record(gatewayLink{State: linkDisconnected, Failed: true, Reason: "timeout"}) // not a refusal
	if s.pause(c, "DMRGateway") {
		t.Fatal("parou cedo")
	}
	s.record(gatewayLink{State: linkDisconnected, Failed: true, Reason: "login"})
	xlx := Config{NetworkKind: "XLX", ServerAddress: "82.152.175.30"}
	two := c
	two.DMRNet2Enabled, two.DMRSlot = true, "both"
	if s.pause(xlx, "DMRGateway") || s.pause(two, "DMRGateway") || s.pause(c, "YSFGateway") {
		t.Fatal("parou o que não devia")
	}
	authEnv(t)
	if !s.pause(c, "DMRGateway") || !s.waiting() || s.why() != "login" || s.left() > 121 {
		t.Fatal("não parou", s.left())
	}
	s.mu.Lock()
	s.until = time.Now()
	s.mu.Unlock()
	if s.pause(c, "DMRGateway") {
		t.Fatal("não tentou de novo")
	}
	s.record(gatewayLink{State: linkConnected})
	if s.n != 0 || s.round != 0 {
		t.Fatal("não esqueceu depois de conectar")
	}
}

func TestR39ScreenBrand(t *testing.T) {
	if len(oledLogoOld) != 256 || len(oledLogoNew) != 256 || len(nxIdleOld) != len(nxIdleNew) {
		t.Fatal(len(oledLogoOld), len(oledLogoNew))
	}
	prog := "code" + oledLogoOld + "more\x00" + nxIdleOld + "\x00end"
	b, ok := brandBytes([]byte(prog))
	if !ok || len(b) != len(prog) || !strings.Contains(string(b), oledLogoNew) || !strings.Contains(string(b), nxIdleNew) || !strings.HasPrefix(string(b), "code") || !strings.HasSuffix(string(b), "\x00end") {
		t.Fatal("troca")
	}
	if _, ok := brandBytes(b); ok {
		t.Fatal("trocou duas vezes")
	}
	if _, ok := brandBytes([]byte(oledLogoOld + oledLogoOld)); ok {
		t.Fatal("mexeu em um programa diferente")
	}
	// The real program of the image, when given.
	if p := os.Getenv("PU2PNY_DISPLAY_ARM"); p != "" {
		old, _ := os.ReadFile(p)
		b, ok := brandBytes(old)
		diff := 0
		for i := range old {
			if old[i] != b[i] {
				diff++
			}
		}
		if !ok || len(b) != len(old) || diff == 0 || diff > 266 {
			t.Fatal("programa da imagem", ok, diff)
		}
		t.Log("bytes trocados:", diff)
	}
}

func TestR39OLEDMovement(t *testing.T) {
	authEnv(t)
	ini := func() string { return readFile(filepath.Join(mmdvmDir, "MMDVM-Display.ini")) }
	d := defaultDisplayConfig()
	d.Type, d.ScreenType, d.Enabled = "oled", "oled", true
	_ = saveDisplayConfig(d)
	if !strings.Contains(ini(), "\nScroll=0\n") {
		t.Fatal("a OLED se mexe sem ninguém pedir")
	}
	d.Motion = true
	_ = saveDisplayConfig(d)
	if !strings.Contains(ini(), "\nScroll=1\n") || !loadDisplayConfig().Motion {
		t.Fatal("com movimento")
	}
	d.Motion = false
	_ = saveDisplayConfig(d)
	if !strings.Contains(ini(), "\nScroll=0\n") {
		t.Fatal("voltar a ficar parada")
	}
}

func TestR39DiaryHasNoSecrets(t *testing.T) {
	cl := authEnv(t)("192.168.0.10")
	actMu.Lock()
	actBuf = nil
	actMu.Unlock()
	h := recordPanel(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if askedFor(r) == "" {
			t.Error("o pedido chegou vazio ao destino")
		}
		writeJSON(w, 400, map[string]any{"ok": false, "error": "porta inválida"})
	}))
	r := httptest.NewRequest("POST", "http://pu2pny-v2.local/api/protocol/apply", strings.NewReader(`{"action":"save","protocol":"DMR","server_name":"TGIF_Network","server_password":"chaveSecreta","password":"outraSecreta"}`))
	r.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(httptest.NewRecorder(), r)
	all := strings.Join(activityLines(), "\n")
	if strings.Contains(all, "ecreta") || !strings.Contains(all, "action=save protocol=DMR server_name=TGIF_Network") || !strings.Contains(all, "400 porta inválida") {
		t.Fatal(all)
	}
	flushActivity()
	if actBuf != nil || !strings.Contains(readFile(activityPath()), "porta inválida") {
		t.Fatal("não gravou")
	}
	_, b := cl.do("POST", "/api/system", `{"action":"full-report"}`)
	rep, _ := b["report"].(string)
	for _, w := range []string{"[resumo: o que foi encontrado]", "[erros, avisos e demoras]", "[diário: tudo o que aconteceu]", "porta inválida"} {
		if !strings.Contains(rep, w) {
			t.Error("falta no relatório:", w)
		}
	}
}

func TestR39LinkDiaryDoesNotRepeat(t *testing.T) {
	var d linkDiary
	at, n := time.Now(), 0
	for i := range 60 { // ten minutes of refusals, one each 10 s
		for _, s := range []string{linkConnecting, linkDisconnected} {
			if k, _ := d.step(at.Add(time.Duration(i)*10*time.Second), "DMR", "TGIF", s, "login"); k != "" {
				n++
			}
		}
	}
	if n != 2 {
		t.Fatal(n)
	}
	if k, text := d.step(at.Add(time.Hour), "DMR", "TGIF", linkConnected, ""); k != "OK" || !strings.Contains(text, "conectado") {
		t.Fatal(k, text)
	}
}

func TestR39BoardName(t *testing.T) {
	for in, want := range map[string]string{
		"Raspberry Pi 4 Model B Rev 1.2": "Raspberry Pi 4 B", "Raspberry Pi Zero W Rev 1.1": "Raspberry Pi Zero W",
		"Raspberry Pi Zero 2 W Rev 1.0": "Raspberry Pi Zero 2 W", "Raspberry Pi 3 Model B Plus Rev 1.3": "Raspberry Pi 3 B Plus",
		"Xunlong Orange Pi Zero": "Orange Pi Zero", "OrangePi Zero3": "Orange Pi Zero 3", "OrangePi Zero2W": "Orange Pi Zero 2W",
		"FriendlyARM NanoPi NEO": "NanoPi NEO", "FriendlyElec NanoPi NEO Plus2": "NanoPi NEO Plus2", "": "",
	} {
		if g := boardName(in); g != want {
			t.Errorf("%q: %q, esperado %q", in, g, want)
		}
	}
}

func TestR39ModemReset(t *testing.T) {
	r := gpioRequest(modemBootGPIO, modemResetGPIO)
	le := binary.LittleEndian
	if len(r) != 592 || le.Uint32(r[0:]) != 20 || le.Uint32(r[4:]) != 21 || le.Uint64(r[288:]) != 8 || le.Uint32(r[560:]) != 2 {
		t.Fatal("pedido dos pinos")
	}
	authEnv(t)
	oldLog, oldReset := radioHostLog, resetModem
	defer func() { radioHostLog, resetModem = oldLog, oldReset }()
	radioHostLog = filepath.Join(t.TempDir(), "host.log")
	n := 0
	resetModem = func() bool { n++; return true }
	_ = os.WriteFile(radioHostLog, []byte("E: 2027-01-01 09:16:02.939 The MMDVM is not responding to the SET_FREQ command\n"), 0o644)
	if reviveModem() || n != 0 {
		t.Fatal("reiniciou a placa por outro erro")
	}
	_ = os.WriteFile(radioHostLog, []byte("E: 2027-01-01 09:16:02.939 Unable to read the firmware version after six attempts\n"), 0o644)
	if !reviveModem() || n != 1 {
		t.Fatal("não reiniciou a placa travada")
	}
}
