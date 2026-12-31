package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDirectRead(t *testing.T) {
	authEnv(t)
	chat = chatBox{}
	defer func() { chat = chatBox{}; direct.node = nil }()
	k, _ := newDirectKeys()
	n, err := newDirectNode(&direct, k, "PU2AAA", "", quick, false)
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	direct.node = n
	read := func(from string, ids ...string) { b, _ := json.Marshal(ids); direct.Message(from, dkRead, b) }
	const id, f, late = "0123456789abcdef", "1123456789abcdef", "2123456789abcdef"
	chat.mu.Lock()
	chat.addLocked("PU2BBB", chatMessage{ID: id, From: "PU2AAA", Mine: true, State: map[string]string{"PU2BBB": "ok"}})
	chat.addLocked("PU2BBB", chatMessage{ID: f, From: "PU2AAA", Mine: true, State: map[string]string{"PU2BBB": "wait"}, File: &chatFile{}})
	chat.addLocked("PU2BBB", chatMessage{ID: late, From: "PU2AAA", Mine: true, State: map[string]string{"PU2BBB": "wait"}})
	chat.mu.Unlock()
	read("PU2ZZZ", id)
	if s := chatState("PU2BBB", id, "PU2BBB"); s != "ok" {
		t.Fatal("quem não recebeu disse que leu", s)
	}
	direct.Message("PU2BBB", dkRead, []byte("{"))
	read("PU2BBB", id, f, late)
	if chatState("PU2BBB", id, "PU2BBB") != "read" || chatState("PU2BBB", late, "PU2BBB") != "read" {
		t.Fatal("não marcou visualizada")
	}
	if chatState("PU2BBB", f, "PU2BBB") != "wait" || !chat.convs["PU2BBB"].Messages[1].seen["PU2BBB"] {
		t.Fatal("anexo ainda chegando não pode aparecer como visto")
	}
	direct.Message("PU2BBB", dkTextAck, []byte(id)) // late confirmation
	if chatState("PU2BBB", id, "PU2BBB") != "read" {
		t.Fatal("voltou para entregue")
	}
	// The other hotspot is away: the notice waits for the next time.
	chat.mu.Lock()
	chat.addLocked("PU2CCC", chatMessage{ID: id, From: "PU2CCC", Text: "oi"})
	chat.mu.Unlock()
	markChatRead(n, "PU2CCC")
	if chatUnread("") != 0 {
		t.Fatal("continua não lida")
	}
	until(t, "tentar de novo depois", func() bool {
		chat.mu.Lock()
		defer chat.mu.Unlock()
		return !chat.convs["PU2CCC"].Messages[0].told
	})
}

type readHost struct {
	fakeHost
	got chan string
}

func (h *readHost) Message(from string, kind byte, body []byte) {
	if kind == dkRead {
		h.got <- from + string(body)
	}
}

// The notice crosses the real, encrypted path between two hotspots.
func TestDirectReadCrosses(t *testing.T) {
	authEnv(t)
	chat = chatBox{}
	defer func() { chat = chatBox{} }()
	srv := directServerForTest(t)
	ha := &readHost{fakeHost: fakeHost{proto: "DMR"}, got: make(chan string, 9)}
	k, _ := newDirectKeys()
	a, err := newDirectNode(ha, k, "PU2AAA", srv, quick, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	b := station(t, srv, "PU2BBB", &fakeHost{proto: "DMR", policy: "accept"})
	available(t, a, b)
	chat.mu.Lock()
	chat.addLocked("PU2AAA", chatMessage{ID: "0123456789abcdef", From: "PU2AAA", Text: "oi"})
	chat.mu.Unlock()
	markChatRead(b, "PU2AAA")
	select {
	case s := <-ha.got:
		if s != `PU2BBB["0123456789abcdef"]` {
			t.Fatal(s)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("o aviso não chegou")
	}
}

func TestPanelSavedDevice(t *testing.T) {
	h := panelTest(t)
	forget := func() { // the hotspot restarted
		panel.mu.Lock()
		panel.sessions, panel.kept = map[[32]byte]time.Time{}, nil
		panel.mu.Unlock()
	}
	forget()
	a, b := &panelUser{h: h, remote: "192.168.0.9"}, &panelUser{h: h, remote: "192.168.0.8"}
	in := func(u *panelUser) bool { c, _ := u.do("GET", "/api/config/export", ""); return c == 299 }
	if c, s := a.do("POST", "/api/auth", `{"action":"login","password":"pu2pny73","new":"minhasenha1","keep":true}`); c != 200 || a.cookie.MaxAge != 180*24*3600 {
		t.Fatal(c, s)
	}
	if c, _ := b.do("POST", "/api/auth", `{"action":"login","password":"minhasenha1"}`); c != 200 || b.cookie.MaxAge != 12*3600 || !in(a) || !in(b) {
		t.Fatal("entrada comum")
	}
	raw := readFile(setupStatePath("panel-devices.json"))
	if raw == "" || strings.Contains(raw, a.cookie.Value) || strings.Contains(raw, "minhasenha1") {
		t.Fatal("a chave ou a senha foi escrita no cartão", raw)
	}
	if forget(); !in(a) || in(b) {
		t.Fatal("depois de reiniciar, só o aparelho salvo entra")
	}
	if c, _ := b.do("POST", "/api/auth", `{"action":"login","password":"errada","keep":true}`); c != 403 || in(b) {
		t.Fatal("senha errada")
	}
	// Leaving ends only this device, also after a restart.
	c := &panelUser{h: h, remote: "192.168.0.7"}
	c.do("POST", "/api/auth", `{"action":"login","password":"minhasenha1","keep":true}`)
	old := *c.cookie
	c.do("POST", "/api/auth", `{"action":"logout"}`)
	c.cookie = &old
	if forget(); in(c) || !in(a) {
		t.Fatal("sair não valeu")
	}
	// A new password ends the saved devices.
	b.do("POST", "/api/auth", `{"action":"change","password":"minhasenha1","new":"outrasenha2","keep":true}`)
	if in(a) || !in(b) {
		t.Fatal("a troca da senha não tirou o aparelho antigo")
	}
	if forget(); in(a) || !in(b) {
		t.Fatal("voltou depois de reiniciar")
	}
	for i := 0; i < 30; i++ {
		(&panelUser{h: h, remote: "192.168.0.6"}).do("POST", "/api/auth", `{"action":"login","password":"outrasenha2","keep":true}`)
	}
	if forget(); strings.Count(readFile(setupStatePath("panel-devices.json")), ":")-2 > panelKeepMax {
		t.Fatal("aparelhos demais")
	}
	// Recovery by the power removes the password: nobody saved goes in.
	x := &panelUser{h: h, remote: "192.168.0.5"}
	x.do("POST", "/api/auth", `{"action":"login","password":"outrasenha2","keep":true}`)
	_ = os.Remove(setupStatePath("auth.json"))
	if in(x) {
		t.Fatal("entrou sem senha criada")
	}
}

func TestAprsAreaAndLinks(t *testing.T) {
	os1, ov := aprsStationsPath, aprsViewPath
	aprsStationsPath, aprsViewPath = t.TempDir()+"/s.json", t.TempDir()+"/v.json"
	defer func() { aprsStationsPath, aprsViewPath = os1, ov; aprsView = aprsArea{} }()
	_ = os.WriteFile(aprsStationsPath, []byte(`{"listening":true,"stations":[
	 {"call":"PY2IGT","lat":-10,"lon":-40,"sym":"/&","at":4},{"call":"PY2DIG-3","lat":-23.4,"lon":-46.3,"sym":"/#","at":5},
	 {"call":"PU2AAA-9","lat":-23.3,"lon":-46.2,"sym":"/>","at":9,"via":["PY2DIG-3","PY2IGT","SEM1POS"],"trail":[[-23.2,-46.2],[-23.3,-46.2]]}]}`), 0o600)
	get := func(q string) (int, map[string]any) {
		w := httptest.NewRecorder()
		aprsStationsHandler(w, httptest.NewRequest("GET", "/api/aprs/stations"+q, nil))
		var m map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		return w.Code, m
	}
	_, m := get("")
	if len(m["stations"].([]any)) != 3 || m["total"] != 3.0 || readFile(aprsViewPath) != "" {
		t.Fatal(m)
	}
	_, m = get("?n=-22&s=-24&w=-47&e=-45")
	l := m["stations"].([]any)
	if len(l) != 2 || l[0].(map[string]any)["call"] != "PU2AAA-9" {
		t.Fatal("área ou ordem", l)
	}
	// The link goes to who heard it, even out of the screen; who has no known place is left out.
	if b, _ := json.Marshal(l[0].(map[string]any)["hops"]); string(b) != `[["PY2DIG-3",-23.4,-46.3],["PY2IGT",-10,-40]]` {
		t.Fatal(string(b))
	}
	if v := readFile(aprsViewPath); !strings.Contains(v, `"n":`) || !strings.Contains(v, `"at":`) {
		t.Fatal("o programa do APRS não soube da área", v)
	}
	for _, bad := range []string{"?n=x&s=1&w=1&e=1", "?n=NaN&s=1&w=1&e=2", "?n=1&s=2&w=1&e=2", "?n=99999&s=1&w=5&e=1"} {
		before := readFile(aprsViewPath)
		if _, m = get(bad); len(m["stations"].([]any)) != 3 || readFile(aprsViewPath) != before {
			t.Fatal(bad)
		}
	}
}
