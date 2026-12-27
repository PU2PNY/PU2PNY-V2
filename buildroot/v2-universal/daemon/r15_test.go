package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type client struct {
	t      *testing.T
	h      http.Handler
	remote string
	cookie *http.Cookie
}

func (c *client) do(method, path, body string) (int, map[string]any) {
	c.t.Helper()
	req := httptest.NewRequest(method, "http://pu2pny.local"+path, strings.NewReader(body))
	req.RemoteAddr = c.remote
	if c.cookie != nil {
		req.AddCookie(c.cookie)
	}
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	for _, k := range rec.Result().Cookies() {
		c.cookie = k
	}
	var m map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &m)
	return rec.Code, m
}

func authEnv(t *testing.T) func(remote string) *client {
	setupTestEnv(t)
	forgetAuthCache()
	failMu.Lock()
	failBy = map[string]*loginFails{}
	failMu.Unlock()
	t.Cleanup(forgetAuthCache)
	h := securePanel(buildMux())
	return func(remote string) *client { return &client{t: t, h: h, remote: remote + ":5000"} }
}

func TestR15PanelNeedsPassword(t *testing.T) {
	from := authEnv(t)
	owner, other, outside := from("192.168.0.10"), from("192.168.0.66"), from("203.0.113.9")

	// First setup: the wizard works without a password, the dangerous parts do not.
	if code, _ := other.do("POST", "/api/language", `{"language":"pt"}`); code != 200 {
		t.Errorf("wizard blocked: %d", code)
	}
	for _, p := range []string{"/api/expert/terminal", "/api/system", "/api/config/import", "/api/update"} {
		if code, m := other.do("POST", p, `{"command":"id"}`); code != 401 || m["auth"] != "create" {
			t.Errorf("%s open before password: %d %v", p, code, m)
		}
	}
	_ = writeSetupState("setup-complete", []byte("x"))
	if code, _ := other.do("POST", "/api/network/connect", `{"ssid":"evil"}`); code != 401 {
		t.Errorf("wifi change open after setup: %d", code)
	}
	for _, p := range []string{"/api/config/export", "/api/diagnostics/download", "/api/aprs", "/api/network/wifi/profiles", "/api/config", "/api/direct"} {
		if code, _ := other.do("GET", p, ""); code != 401 {
			t.Errorf("GET %s open: %d", p, code)
		}
	}
	for _, p := range []string{"/api/live", "/api/auth/status", "/", "/healthz"} {
		if code, _ := other.do("GET", p, ""); code == 401 || code == 403 {
			t.Errorf("GET %s closed: %d", p, code)
		}
	}
	if code, _ := outside.do("GET", "/api/live", ""); code != 403 {
		t.Errorf("internet address accepted: %d", code)
	}

	// Creating the password.
	for _, bad := range []string{"curta", "12345678", "aaaaaaaaa", ""} {
		if code, _ := owner.do("POST", "/api/auth/setup", `{"password":"`+bad+`"}`); code != 400 {
			t.Errorf("weak password %q accepted: %d", bad, code)
		}
	}
	if code, m := owner.do("POST", "/api/auth/setup", `{"password":"radio-forte-73"}`); code != 200 {
		t.Fatalf("setup: %d %v", code, m)
	}
	if strings.Contains(readFile(authPath()), "radio-forte") {
		t.Error("password stored in clear text")
	}
	if !owner.cookie.HttpOnly || owner.cookie.SameSite != http.SameSiteStrictMode {
		t.Error("cookie flags")
	}
	if code, _ := other.do("POST", "/api/auth/setup", `{"password":"outra-senha-1"}`); code != 409 {
		t.Errorf("password replaced by a stranger: %d", code)
	}
	if code, _ := owner.do("GET", "/api/aprs", ""); code != 200 {
		t.Errorf("owner blocked: %d", code)
	}
	if code, m := other.do("GET", "/api/aprs", ""); code != 401 || m["auth"] != "login" {
		t.Errorf("stranger: %d %v", code, m)
	}
	forged := *other
	forged.cookie = &http.Cookie{Name: authCookie, Value: "99999999999.AAAA"}
	if code, _ := forged.do("GET", "/api/aprs", ""); code != 401 {
		t.Errorf("forged cookie: %d", code)
	}

	// The session survives a restart of the daemon, but not a password change.
	forgetAuthCache()
	if code, _ := owner.do("GET", "/api/aprs", ""); code != 200 {
		t.Errorf("session lost on restart: %d", code)
	}
	phone := from("192.168.0.11")
	if code, _ := phone.do("POST", "/api/auth/login", `{"password":"radio-forte-73"}`); code != 200 {
		t.Fatalf("login: %d", code)
	}
	if code, _ := owner.do("POST", "/api/auth/change", `{"current":"radio-forte-73","password":"nova-senha-99"}`); code != 200 {
		t.Fatalf("change: %d", code)
	}
	if code, _ := phone.do("GET", "/api/aprs", ""); code != 401 {
		t.Errorf("old session still valid: %d", code)
	}

	// Guessing gets slower, without locking the owner out.
	for i := 0; i < authFreeTry; i++ {
		_, _ = other.do("POST", "/api/auth/login", `{"password":"chute-errado"}`)
	}
	if code, _ := other.do("POST", "/api/auth/login", `{"password":"nova-senha-99"}`); code != 429 {
		t.Errorf("no brake on guessing: %d", code)
	}
	if code, _ := phone.do("POST", "/api/auth/login", `{"password":"nova-senha-99"}`); code != 200 {
		t.Errorf("owner locked out by someone else: %d", code)
	}

	// Outside access is a choice of the owner and still needs the password.
	if code, _ := owner.do("POST", "/api/auth/remote", `{"allow":true}`); code != 200 {
		t.Errorf("remote: %d", code)
	}
	if code, _ := outside.do("GET", "/api/aprs", ""); code != 401 {
		t.Errorf("outside with permission, no password: %d", code)
	}
}

func TestR15DownloadWhenNewerUpdateIsPublished(t *testing.T) {
	setupTestEnv(t)
	oldURL, oldWait := otaManifestURL, otaRetryWait
	otaRetryWait = 0
	t.Cleanup(func() {
		otaManifestURL, otaRetryWait = oldURL, oldWait
		otaMu.Lock()
		otaStaged, otaStagedV, otaCacheM, otaStateS = nil, "", nil, "idle"
		otaMu.Unlock()
	})
	sum := func(b string) string { h := sha256.Sum256([]byte(b)); return hex.EncodeToString(h[:]) }
	var manifests atomic.Int32
	var broken atomic.Bool
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/pkg" {
			_, _ = w.Write([]byte("NEW"))
			return
		}
		// The first answer still describes the previous package.
		v, s := "new1234", sum("NEW")
		if manifests.Add(1) == 1 || broken.Load() {
			v, s = "old1234", sum("OLD")
		}
		_, _ = w.Write([]byte(`{"schema":1,"version":"` + v + `","package":"` + srv.URL + `/pkg","sha256":"` + s + `"}`))
	}))
	defer srv.Close()
	otaManifestURL = srv.URL + "/manifest.json"

	run := func() string {
		// What the page sends is ignored on purpose.
		code, m := postTo(t, "/api/update", `{"action":"download","url":"http://evil/x","sha256":"`+sum("EVIL")+`","version":"x"}`)
		if code != 200 || m["ok"] != true {
			t.Fatalf("%d %v", code, m)
		}
		for i := 0; i < 300; i++ {
			otaMu.Lock()
			st, busy := otaStateS, otaBusy
			otaMu.Unlock()
			if !busy {
				return st
			}
			time.Sleep(10 * time.Millisecond)
		}
		return "timeout"
	}
	if st := run(); st != "downloaded" || otaStagedV != "new1234" {
		t.Fatalf("state=%s staged=%s msg=%s", st, otaStagedV, otaMsgS)
	}
	broken.Store(true)
	if st := run(); st != "error" || strings.Contains(otaMsgS, "SHA") {
		t.Fatalf("state=%s msg=%s", st, otaMsgS)
	}
	if rep := stampedReport(); !strings.Contains(rep, "ERRO na conferência") || !strings.Contains(rep, "BAIXADA e conferida: new1234") {
		t.Error("report does not carry the update log")
	}
}

func TestR15UpdateLogBeforeAndAfter(t *testing.T) {
	setupTestEnv(t)
	_ = os.MkdirAll(strings.TrimSuffix(otaVersionFile, "/version"), 0o755)
	_ = os.WriteFile(otaVersionFile, []byte("bbb2222\n"), 0o644)
	markUpdatePending("v2-universal-aaa1111", "bbb2222")
	finishUpdateLog(0)
	log := readFile(updateLogPath())
	if !strings.Contains(log, "REINICIOU na versão nova bbb2222") || !strings.Contains(log, "DEPOIS  versão=bbb2222") {
		t.Fatalf("log:\n%s", log)
	}
	finishUpdateLog(0)
	if readFile(updateLogPath()) != log {
		t.Error("must run only once per update")
	}
	for i := 0; i < 900; i++ {
		otaLog("linha %d %s", i, strings.Repeat("x", 80))
	}
	if n := len(readFile(updateLogPath())); n > updateLogMax {
		t.Errorf("log grew to %d", n)
	}
}
