package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestR40BrandMeisterAPI(t *testing.T) {
	_, do := r21Setup(t)
	key := strings.Repeat("aB3.", 60)
	var calls []string
	static := `[{"talkgroup":"724","slot":"0","repeaterid":724146501}]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		public := strings.HasSuffix(r.URL.Path, "/profile")
		if public && r.Header.Get("Authorization") != "" {
			t.Error("a chave foi enviada sem precisar")
		}
		if !public {
			calls = append(calls, r.Method+" "+r.URL.Path+" "+string(b))
			if r.Header.Get("Authorization") != "Bearer "+key {
				w.WriteHeader(401)
				return
			}
			static = `[]`
		}
		fmt.Fprintf(w, `{"staticSubscriptions":%s,"dynamicSubscriptions":{"0":{"talkgroup":91,"slot":0}}}`, static)
	}))
	defer srv.Close()
	old := bmAPI
	bmAPI = srv.URL
	defer func() { bmAPI = old }()

	const u = "/api/brandmeister"
	if _, b := do("GET", u, ""); b["device"] != "" || b["key_set"] != false {
		t.Fatal("em D-Star não há BrandMeister", b)
	}
	if need, _ := panelProtected(httptest.NewRequest("POST", u, strings.NewReader(`{"action":"key","key":"x"}`))); !need {
		t.Fatal("a chave pode ser trocada sem a senha do painel")
	}
	if need, _ := panelProtected(httptest.NewRequest("POST", u, strings.NewReader(`{"action":"add","tg":1}`))); need {
		t.Fatal("escolher TG pediu a senha")
	}
	if code, _ := do("POST", u, `{"action":"key","key":"curta"}`); code != 401 {
		t.Fatal("a chave foi trocada sem entrar", code)
	}
	_ = setPanelMode(panelOff)
	if code, _ := do("POST", u, `{"action":"key","key":"curta"}`); code != 400 {
		t.Fatal("aceitou qualquer texto", code)
	}
	if code, b := do("POST", u, `{"action":"key","key":"`+key[:100]+`\n `+key[100:]+`"}`); code != 200 || b["key_set"] != true || strings.Contains(fmt.Sprint(b), key[:30]) {
		t.Fatal("guardar", code, b)
	}
	if code, _ := do("POST", u, `{"action":"add","tg":724}`); code != 409 {
		t.Fatal("pediu TG sem BrandMeister em uso", code)
	}

	c := loadConfig()
	c.Protocol, c.NetworkKind, c.ServerName, c.ServerAddress, c.ServerPort = "DMR", "BrandMeister", "BM_7242_Brazil", "7242.master.brandmeister.network", 62031
	c.ESSID, c.DMRSlot = "01", "2"
	if err := saveConfig(c); err != nil {
		t.Fatal(err)
	}
	_, b := do("GET", u, "")
	if b["device"] != "724146501" || !strings.Contains(fmt.Sprint(b["static"]), "talkgroup:724") || !strings.Contains(fmt.Sprint(b["dynamic"]), "talkgroup:91") {
		t.Fatal(b)
	}
	for _, x := range []string{`{"action":"add","tg":7242,"slot":2}`, `{"action":"remove","tg":724}`, `{"action":"drop-call"}`, `{"action":"drop-dynamic"}`} {
		if code, b := do("POST", u, x); code != 200 {
			t.Fatal(x, code, b)
		}
	}
	const d = "/device/724146501/"
	want := []string{"POST " + d + `talkgroup {"group":7242,"slot":0}`, "DELETE " + d + "talkgroup/0/724 ", "GET " + d + "action/dropCallRoute/0 ", "GET " + d + "action/dropDynamicGroups/0 "}
	if strings.Join(calls, "|") != strings.Join(want, "|") {
		t.Fatal(calls)
	}
	for _, x := range []string{`{"action":"add","tg":0}`, `{"action":"add","tg":99999999}`, `{"action":"outra"}`} {
		if code, _ := do("POST", u, x); code != 400 {
			t.Fatal(x, code)
		}
	}
	_ = writeSetupState(bmKeyFile, []byte(`{"key":"`+strings.Repeat("z", 60)+`"}`))
	if code, b := do("POST", u, `{"action":"add","tg":724}`); code != 502 || !strings.Contains(fmt.Sprint(b), "recusou a chave") {
		t.Fatal(code, b)
	}
	if _, b := do("POST", "/api/system", `{"action":"full-report"}`); strings.Contains(fmt.Sprint(b["report"]), strings.Repeat("z", 60)) {
		t.Fatal("a chave foi para o relatório")
	}
}

func TestR40HotspotDPX(t *testing.T) {
	_, do := r21Setup(t)
	n := 0
	for _, x := range seedCatalog("DMR") {
		if x.Kind == "DPX" {
			n++
			if x.Address != "bra.hotspotdpx.com.br" || x.Port != 62031 || x.DefaultPassword != "DPXBRA" {
				t.Fatal(x)
			}
		}
	}
	if n != 1 {
		t.Fatal(n)
	}
	const dpx = `"activate":false,"protocol":"DMR","rx":"438.800","color_code":1,"network_kind":"DPX","server_name":"HotspotDPX_Brasil","server_address":"bra.hotspotdpx.com.br","server_port":62031,"essid":"02","dmr_slot":"2"`
	if code, b := do("POST", "/api/protocol/profiles", `{"action":"save",`+dpx+`}`); code != 200 {
		t.Fatal(code, b)
	}
	c := loadConfig()
	if c.Profiles["DMR"].ServerPassword != "DPXBRA" {
		t.Fatal("senha do servidor anterior ou vazia:", c.Profiles["DMR"].ServerPassword)
	}
	// A profile kept without a password also connects.
	p := c.Profiles["DMR"]
	p.ServerPassword = ""
	applyProfileToConfig(&c, p)
	c.Protocol = "DMR"
	if err := saveConfig(c); err != nil {
		t.Fatal(err)
	}
	ini := readFile(mmdvmDir + "/DMRGateway.ini")
	for _, w := range []string{"Address=bra.hotspotdpx.com.br\n", "Port=62031\n", "Password=DPXBRA\n", "Id=724146502\n"} {
		if !strings.Contains(ini, w) {
			t.Error("falta", w)
		}
	}
	if dmrFallbackPassword("XLX") != "passw0rd" || dmrFallbackPassword("FreeDMR") != "passw0rd" {
		t.Error("mudou a senha das outras redes")
	}
}
