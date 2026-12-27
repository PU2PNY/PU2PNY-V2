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
	h := securePanel(buildMux())
	return func(remote string) *client { return &client{t: t, h: h, remote: remote + ":5000"} }
}

func TestR15PanelIsFreeAtHomeAndClosedOutside(t *testing.T) {
	from := authEnv(t)
	home, outside := from("192.168.0.10"), from("203.0.113.9")
	for _, p := range []string{"/api/live", "/api/aprs", "/api/config", "/api/update", "/", "/healthz"} {
		if code, _ := home.do("GET", p, ""); code == 401 || code == 403 {
			t.Errorf("GET %s closed at home: %d", p, code)
		}
		if code, _ := outside.do("GET", p, ""); code != 403 {
			t.Errorf("GET %s open to the Internet: %d", p, code)
		}
	}
	call := func(remote, host, origin, method, path string) int {
		req := httptest.NewRequest(method, "http://"+host+path, strings.NewReader(`{"command":"true"}`))
		req.RemoteAddr = remote + ":5000"
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		rec := httptest.NewRecorder()
		home.h.ServeHTTP(rec, req)
		return rec.Code
	}
	for _, host := range []string{"192.168.0.40", "pu2pny.local", "pu2pny", "pu2pny.lan"} {
		if code := call("192.168.0.10", host, "", "GET", "/api/config"); code != 200 {
			t.Errorf("host %s refused: %d", host, code)
		}
	}
	if code := call("192.168.0.10", "evil.example.com", "http://evil.example.com", "GET", "/api/config"); code != 403 {
		t.Errorf("public name accepted: %d", code)
	}
	if code := call("192.168.0.10", "192.168.0.40", "http://evil.example.com", "POST", "/api/expert/terminal"); code != 403 {
		t.Errorf("terminal open to a foreign page: %d", code)
	}
	if code := call("10.43.0.22", "connectivitycheck.gstatic.com", "", "GET", "/api/language"); code != 200 {
		t.Errorf("wizard blocked on the setup network: %d", code)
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

func TestR16EveryPageHearsTheRestart(t *testing.T) {
	setupTestEnv(t)
	old := restartNotice
	restartNotice = 0
	t.Cleanup(func() { restartNotice = old; restartReason.Store("") })
	cl := &sseClient{live: make(chan []byte, 1), meter: make(chan []byte, 1), restart: make(chan []byte, 1)}
	sseMu.Lock()
	sseClients[cl] = struct{}{}
	sseMu.Unlock()
	t.Cleanup(func() { sseMu.Lock(); delete(sseClients, cl); sseMu.Unlock() })
	announceRestart("update")
	var m map[string]string
	if json.Unmarshal(<-cl.restart, &m) != nil || m["reason"] != "update" || m["run_id"] != runID {
		t.Fatalf("notice: %v", m)
	}
	if pendingRestart() != "update" {
		t.Error("dashboard does not show the pending restart")
	}
}
