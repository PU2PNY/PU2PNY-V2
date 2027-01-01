package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

type panelUser struct {
	h      http.Handler
	remote string
	cookie *http.Cookie
}

func (u *panelUser) do(method, path, body string) (int, string) {
	r := httptest.NewRequest(method, "http://pu2pny-v2.local"+path, strings.NewReader(body))
	r.RemoteAddr = u.remote + ":5000"
	if u.cookie != nil {
		r.AddCookie(u.cookie)
	}
	w := httptest.NewRecorder()
	u.h.ServeHTTP(w, r)
	for _, c := range w.Result().Cookies() {
		if c.Name == panelCookieName() {
			if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
				panic("cookie without protection")
			}
			u.cookie = c
		}
	}
	return w.Code, w.Body.String()
}

func panelTest(t *testing.T) http.Handler {
	setupTestEnv(t)
	panel.mu.Lock()
	panel.sessions, panel.tries = map[[32]byte]time.Time{}, map[string]panelTry{}
	panel.mu.Unlock()
	_ = writeSetupState("setup-complete", []byte("complete\n"))
	return guardPassword(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/auth" {
			panelAuthHandler(w, r)
			return
		}
		w.WriteHeader(299) // reached the real handler
	}))
}

func TestR28OnlyTheRightDoorsAskForThePassword(t *testing.T) {
	h := panelTest(t)
	u := &panelUser{h: h, remote: "192.168.0.10"}
	closed := [][3]string{
		{"POST", "/api/expert/terminal", `{"command":"id"}`}, {"GET", "/api/config/export", ""}, {"POST", "/api/config/import", ""},
		{"POST", "/api/config", `{}`}, {"POST", "/api/expert/qrz", `{}`}, {"POST", "/api/network/connect", `{}`}, {"POST", "/api/network/wifi/profiles", `{}`},
		{"POST", "/api/system", `{"action":"factory-reset"}`}, {"POST", "/api/system", `{"action":"ssh-on"}`}, {"POST", "/api/system", `{"ACTION":"ssh-on"}`},
		{"POST", "/api/system", `{"action":"reboot","action":"factory-reset"}`}, {"POST", "/api/system", `{"action":"factory-reset","timezone":5}`}, {"POST", "/api/system", `x`},
		{"POST", "/api/update", `{"action":"download"}`}, {"POST", "/api/update", `{"action":"install-staged"}`}, {"POST", "/api/update", `{"action":"rollback"}`},
	}
	open := [][3]string{
		{"GET", "/api/dashboard", ""}, {"GET", "/api/config", ""}, {"POST", "/api/protocol/apply", `{}`}, {"POST", "/api/direct/action", `{}`}, {"GET", "/api/update", ""},
		{"POST", "/api/update", `{"action":"check"}`}, {"POST", "/api/system", `{"action":"reboot"}`}, {"POST", "/api/system", `{"action":"operational-on"}`}, {"GET", "/api/network/wifi/profiles", ""},
	}
	for _, c := range closed {
		if code, _ := u.do(c[0], c[1], c[2]); code != 401 {
			t.Errorf("%v open without password: %d", c, code)
		}
	}
	for _, c := range open {
		if code, _ := u.do(c[0], c[1], c[2]); code != 299 {
			t.Errorf("%v closed: %d", c, code)
		}
	}
	if code, _ := u.do("POST", "/api/system", `{"action":"reboot","x":"`+strings.Repeat("a", 9000)+`"}`); code != 413 {
		t.Error("big body accepted")
	}
	// The factory password opens nothing by itself: it only lets the operator choose one.
	if code, b := u.do("POST", "/api/auth", `{"action":"login","password":"pu2pny73"}`); code != 400 || u.cookie != nil {
		t.Fatalf("factory password entered: %d %s", code, b)
	}
	if code, _ := u.do("POST", "/api/auth", `{"action":"login","password":"pu2pny73","new":"PU2PNY73"}`); code != 400 {
		t.Fatal("factory password kept")
	}
	if code, b := u.do("POST", "/api/auth", `{"action":"login","password":"pu2pny73","new":"minha antena"}`); code != 200 {
		t.Fatalf("first password: %d %s", code, b)
	}
	for _, c := range closed {
		if code, _ := u.do(c[0], c[1], c[2]); code != 299 {
			t.Errorf("%v closed after login: %d", c, code)
		}
	}
	if b := readFile(setupStatePath("auth.json")); strings.Contains(b, "minha") {
		t.Fatal("password in clear on the card")
	}
	other := &panelUser{h: h, remote: "192.168.0.11"}
	if code, _ := other.do("POST", "/api/auth", `{"action":"login","password":"pu2pny73","new":"outra senha"}`); code != 403 {
		t.Fatal("factory password still works after the change")
	}
	if _, b := other.do("GET", "/api/auth", ""); strings.Contains(b, "pu2pny73") {
		t.Fatal("factory password shown after the change")
	}
	if code, _ := other.do("POST", "/api/auth", `{"action":"login","password":"minha antena"}`); code != 200 {
		t.Fatal("right password refused")
	}
	// Changing the password closes the other browsers.
	if code, _ := u.do("POST", "/api/auth", `{"action":"change","password":"minha antena","new":"antena nova"}`); code != 200 {
		t.Fatal("change refused")
	}
	if code, _ := other.do("GET", "/api/config/export", ""); code != 401 {
		t.Fatal("old session still open")
	}
	if code, _ := u.do("GET", "/api/config/export", ""); code != 299 {
		t.Fatal("own session closed")
	}
	u.do("POST", "/api/auth", `{"action":"logout"}`)
	if code, _ := u.do("GET", "/api/config/export", ""); code != 401 {
		t.Fatal("logout did nothing")
	}
}

func TestR28GuessingIsSlow(t *testing.T) {
	h := panelTest(t)
	if err := savePanelPassword("minha antena"); err != nil {
		t.Fatal(err)
	}
	bad := &panelUser{h: h, remote: "192.168.0.66"}
	for i := 0; i < 5; i++ {
		if code, _ := bad.do("POST", "/api/auth", `{"action":"login","password":"x"}`); code != 403 {
			t.Fatalf("try %d: %d", i, code)
		}
	}
	if code, _ := bad.do("POST", "/api/auth", `{"action":"login","password":"minha antena"}`); code != 429 {
		t.Fatal("no waiting after five mistakes")
	}
	owner := &panelUser{h: h, remote: "192.168.0.10"}
	if code, _ := owner.do("POST", "/api/auth", `{"action":"login","password":"minha antena"}`); code != 200 {
		t.Fatal("somebody else's mistakes closed the owner's door")
	}
}

func TestR28FirstSetupNeedsNoPassword(t *testing.T) {
	h := panelTest(t)
	_ = os.Remove(setupStatePath("setup-complete"))
	u := &panelUser{h: h, remote: "10.43.0.20"}
	if code, _ := u.do("POST", "/api/network/connect", `{}`); code != 299 {
		t.Fatal("first Wi-Fi asks for a password")
	}
	if code, _ := u.do("POST", "/api/identity/apply", `{}`); code != 299 {
		t.Fatal("first callsign asks for a password")
	}
	if code, _ := u.do("POST", "/api/expert/terminal", `{}`); code != 401 {
		t.Fatal("terminal open on the setup network")
	}
}

func TestR28RecoveryByPower(t *testing.T) {
	panelTest(t)
	_ = savePanelPassword("minha antena")
	for i, id := range []string{"a", "a", "b", "c", "d"} {
		if countPowerOn(id) {
			t.Fatalf("cleared too early (%d)", i)
		}
	}
	clearPowerCount() // stayed on: starts again
	for _, id := range []string{"e", "f", "g", "h"} {
		if countPowerOn(id) {
			t.Fatal("cleared before the fifth start")
		}
	}
	if s, _ := loadPanelSecret(); s == nil {
		t.Fatal("password lost")
	}
	if !countPowerOn("i") {
		t.Fatal("password not recovered")
	}
	if s, err := loadPanelSecret(); s != nil || err != nil {
		t.Fatal("password still there")
	}
}

func TestR28OwnNetworkWithCable(t *testing.T) {
	if !cableWorks("1", []string{"192.168.0.5"}, "192.168.0.1") || cableWorks("0", []string{"192.168.0.5"}, "192.168.0.1") || cableWorks("1", nil, "") || cableWorks("1", []string{"192.168.0.5"}, "") {
		t.Fatal("cable")
	}
}

// RFC 7914, section 11 (first block).
func TestR28PBKDF2(t *testing.T) {
	const want = "\x55\xac\x04\x6e\x56\xe3\x08\x9f\xec\x16\x91\xc2\x25\x44\xb6\x05\xf9\x41\x85\x21\x6d\xde\x04\x65\xe6\x8b\x9d\x57\xc2\x0d\xac\xbc"
	if string(panelHash("passwd", []byte("salt"), 1)) != want {
		t.Fatal("wrong hash")
	}
}
